package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"time"
)

const localTenant = "local"

var workflowID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
var runID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var requestKey = regexp.MustCompile(`^[A-Za-z0-9._~-]{1,128}$`)

type runRequest struct {
	Version int            `json:"workflow_version"`
	Inputs  map[string]any `json:"inputs"`
}

type runStore interface {
	createWorkflow(context.Context, string, string, int, compiledWorkflow) (bool, error)
	submitRun(context.Context, string, string, string, string, runRequest) (string, json.RawMessage, error)
	getRun(context.Context, string, string) (json.RawMessage, error)
	cancelRun(context.Context, string, string) (string, error)
}

func registerRunRoutes(mux *http.ServeMux, store runStore) {
	mux.HandleFunc("POST /v1/workflows", localRoute(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID         string          `json:"id"`
			Version    *int            `json:"version"`
			Definition json.RawMessage `json:"definition"`
		}
		if !readRequest(w, r, &req) || !workflowID.MatchString(req.ID) {
			runError(w, 400, "INVALID_WORKFLOW")
			return
		}
		version := 1
		if req.Version != nil {
			version = *req.Version
		}
		if version < 1 || version > 2147483647 {
			runError(w, 400, "INVALID_WORKFLOW")
			return
		}
		raw := []byte(req.Definition)
		if len(raw) > 0 && raw[0] == '"' {
			var yaml string
			if err := json.Unmarshal(raw, &yaml); err != nil {
				runError(w, 400, "INVALID_WORKFLOW")
				return
			}
			raw = []byte(yaml)
		}
		graph, err := compileWorkflow(raw)
		if err != nil {
			runError(w, 400, "INVALID_WORKFLOW")
			return
		}
		created, err := store.createWorkflow(r.Context(), localTenant, req.ID, version, graph)
		if err != nil {
			runError(w, 503, "STORAGE_UNAVAILABLE")
			return
		}
		if !created {
			runError(w, 409, "WORKFLOW_EXISTS")
			return
		}
		writeJSON(w, 201, []byte(fmt.Sprintf(`{"id":%q,"version":%d,"definition_hash":%q}`, req.ID, version, graph.Hash)))
	}))

	mux.HandleFunc("POST /v1/workflows/{id}/runs", localRoute(func(w http.ResponseWriter, r *http.Request) {
		id, key := r.PathValue("id"), r.Header.Get("Idempotency-Key")
		var req runRequest
		if !workflowID.MatchString(id) || !requestKey.MatchString(key) || !readRequest(w, r, &req) ||
			req.Version < 1 || req.Version > 2147483647 || req.Inputs == nil {
			runError(w, 400, "INVALID_RUN_REQUEST")
			return
		}
		encoded, err := json.Marshal(req)
		if err != nil {
			runError(w, 400, "INVALID_RUN_REQUEST")
			return
		}
		hash := fmt.Sprintf("%x", sha256.Sum256(encoded))
		status, run, err := store.submitRun(r.Context(), localTenant, id, key, hash, req)
		switch {
		case err != nil:
			runError(w, 503, "STORAGE_UNAVAILABLE")
		case status == "missing":
			runError(w, 404, "WORKFLOW_VERSION_NOT_FOUND")
		case status == "inputs":
			runError(w, 400, "INVALID_WORKFLOW_INPUTS")
		case status == "conflict":
			runError(w, 409, "IDEMPOTENCY_CONFLICT")
		default:
			writeJSON(w, 200, run)
		}
	}))

	mux.HandleFunc("POST /v1/runs/{id}/cancel", localRoute(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !runID.MatchString(id) {
			runError(w, 400, "INVALID_RUN_ID")
			return
		}
		status, err := store.cancelRun(r.Context(), localTenant, id)
		switch {
		case err != nil:
			runError(w, 503, "STORAGE_UNAVAILABLE")
		case status == "missing":
			runError(w, 404, "RUN_NOT_FOUND")
		case status == "terminal":
			runError(w, 409, "RUN_ALREADY_TERMINAL")
		default:
			writeJSON(w, 202, []byte(`{"status":"cancel_requested"}`))
		}
	}))

	mux.HandleFunc("GET /v1/runs/{id}", localRoute(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !runID.MatchString(id) {
			runError(w, 400, "INVALID_RUN_ID")
			return
		}
		run, err := store.getRun(r.Context(), localTenant, id)
		switch {
		case err != nil:
			runError(w, 503, "STORAGE_UNAVAILABLE")
		case len(run) == 0:
			runError(w, 404, "RUN_NOT_FOUND")
		default:
			writeJSON(w, 200, run)
		}
	}))
}

func localRoute(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if name, _, err := net.SplitHostPort(host); err == nil {
			host = name
		}
		ip, _ := netip.ParseAddr(strings.Trim(host, "[]"))
		if (host != "localhost" && !ip.IsLoopback()) || r.Header.Get("Origin") != "" {
			runError(w, 403, "LOCAL_ACCESS_ONLY")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		next(w, r.WithContext(ctx))
	}
}

func readRequest(w http.ResponseWriter, r *http.Request, dst any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	d.DisallowUnknownFields()
	d.UseNumber()
	if err := d.Decode(dst); err != nil {
		return false
	}
	return d.Decode(new(any)) == io.EOF
}

func runError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, []byte(fmt.Sprintf(`{"error":{"code":%q}}`, code)))
}

func writeJSON(w http.ResponseWriter, status int, data []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}
