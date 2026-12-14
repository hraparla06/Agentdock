package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type triggerSpec struct {
	WorkflowID      string `json:"workflow_id"`
	WorkflowVersion int    `json:"workflow_version"`
	DebounceMS      int    `json:"debounce_ms"`
	CooldownMS      int    `json:"cooldown_ms"`
}

func (db database) addTrigger(ctx context.Context, tenant, id, kind string, spec triggerSpec) (bool, error) {
	out, err := db.query(ctx, fmt.Sprintf(`
INSERT INTO agentdock.workflow_triggers (tenant_id,id,kind,workflow_id,workflow_version,debounce_ms,cooldown_ms)
SELECT tenant_id,%s,%s,workflow_id,version,%d,%d FROM agentdock.workflow_versions
WHERE (tenant_id,workflow_id,version) = (%s,%s,%d)
ON CONFLICT DO NOTHING RETURNING 1;
`, sqlText(id), sqlText(kind), spec.DebounceMS, spec.CooldownMS, sqlText(tenant), sqlText(spec.WorkflowID), spec.WorkflowVersion))
	return string(out) == "1", err
}

func (db database) observeTrigger(ctx context.Context, tenant, id, kind, delivery string, signal *bool, input []byte, now time.Time) ([]byte, error) {
	value := "NULL::boolean"
	if signal != nil {
		value = strconv.FormatBool(*signal)
	}
	return db.query(ctx, fmt.Sprintf("SELECT agentdock.observe_trigger(%s,%s,%s,%s,%s,%s::jsonb,%s::timestamptz);",
		sqlText(tenant), sqlText(id), sqlText(kind), sqlText(delivery), value, sqlText(string(input)), sqlTime(now)))
}

func handleWebhook(w http.ResponseWriter, r *http.Request, key []byte, now time.Time,
	deliver func(http.ResponseWriter, []byte, string, string)) {
	id := r.PathValue("id")
	delivery := r.Header.Get("X-AgentDock-Delivery")
	stamp := r.Header.Get("X-AgentDock-Timestamp")
	if len(key) < 32 {
		runError(w, 503, "WEBHOOK_DISABLED")
		return
	}
	if !workflowID.MatchString(id) || !requestKey.MatchString(delivery) {
		runError(w, 400, "INVALID_WEBHOOK")
		return
	}
	seconds, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil || seconds < now.Unix()-300 || seconds > now.Unix()+300 {
		runError(w, 401, "INVALID_SIGNATURE")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			runError(w, 413, "PAYLOAD_TOO_LARGE")
		} else {
			runError(w, 400, "INVALID_WEBHOOK")
		}
		return
	}
	mac := hmac.New(sha256.New, key)
	_, _ = io.WriteString(mac, stamp+"\n/v1/webhooks/"+id+"\n"+delivery+"\n")
	_, _ = mac.Write(body)
	sig, ok := strings.CutPrefix(r.Header.Get("X-AgentDock-Signature"), "sha256=")
	value, err := hex.DecodeString(sig)
	if !ok || err != nil || !hmac.Equal(value, mac.Sum(nil)) {
		runError(w, 401, "INVALID_SIGNATURE")
		return
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" || !json.Valid(body) ||
		!strings.HasPrefix(strings.TrimSpace(string(body)), "{") {
		runError(w, 400, "INVALID_WEBHOOK")
		return
	}
	deliver(w, body, id, delivery)
}

func registerTriggerRoutes(mux *http.ServeMux, db database, key []byte) {
	mux.HandleFunc("PUT /v1/triggers/{kind}/{id}", localRoute(func(w http.ResponseWriter, r *http.Request) {
		id, kind := r.PathValue("id"), r.PathValue("kind")
		var spec triggerSpec
		if !workflowID.MatchString(id) || (kind != "webhook" && kind != "conditional") ||
			!readRequest(w, r, &spec) || !workflowID.MatchString(spec.WorkflowID) ||
			spec.WorkflowVersion < 1 || spec.WorkflowVersion > 2147483647 ||
			spec.DebounceMS < 0 || spec.DebounceMS > 86400000 || spec.CooldownMS < 0 || spec.CooldownMS > 86400000 {
			runError(w, 400, "INVALID_TRIGGER")
			return
		}
		ok, err := db.addTrigger(r.Context(), localTenant, id, kind, spec)
		switch {
		case err != nil:
			runError(w, 503, "STORAGE_UNAVAILABLE")
		case !ok:
			runError(w, 409, "TRIGGER_CONFLICT")
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	mux.HandleFunc("POST /v1/webhooks/{id}", func(w http.ResponseWriter, r *http.Request) {
		handleWebhook(w, r, key, time.Now(), func(w http.ResponseWriter, body []byte, id, delivery string) {
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer cancel()
			result, err := db.observeTrigger(ctx, localTenant, id, "webhook", delivery, nil, body, time.Now())
			writeTriggerResult(w, result, err)
		})
	})
	mux.HandleFunc("POST /v1/conditions/{id}/observations", localRoute(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		var req struct {
			ID     string         `json:"id"`
			Value  *bool          `json:"value"`
			Inputs map[string]any `json:"inputs"`
		}
		if !workflowID.MatchString(id) || !readRequest(w, r, &req) || !requestKey.MatchString(req.ID) || req.Value == nil || req.Inputs == nil {
			runError(w, 400, "INVALID_OBSERVATION")
			return
		}
		input, err := json.Marshal(req.Inputs)
		if err != nil {
			runError(w, 400, "INVALID_OBSERVATION")
			return
		}
		result, err := db.observeTrigger(r.Context(), localTenant, id, "conditional", req.ID, req.Value, input, time.Now())
		writeTriggerResult(w, result, err)
	}))
}

func writeTriggerResult(w http.ResponseWriter, result []byte, err error) {
	var outcome struct{ Status string }
	if err != nil || json.Unmarshal(result, &outcome) != nil {
		runError(w, 503, "STORAGE_UNAVAILABLE")
		return
	}
	switch outcome.Status {
	case "missing":
		runError(w, 404, "TRIGGER_NOT_FOUND")
	case "conflict":
		runError(w, 409, "TRIGGER_REPLAY_CONFLICT")
	case "inputs":
		runError(w, 400, "INVALID_WORKFLOW_INPUTS")
	case "ok", "waiting":
		writeJSON(w, 202, result)
	default:
		runError(w, 503, "STORAGE_UNAVAILABLE")
	}
}
