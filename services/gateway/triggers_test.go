package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWebhookAuthentication(t *testing.T) {
	key := []byte("test-secret-long-enough-for-hmac")
	now := time.Unix(2000, 0)
	const body = `{"input":"value"}`
	for _, tc := range []struct {
		name    string
		delta   time.Duration
		payload string
		want    int
	}{
		{"signed", 0, body, 202},
		{"expired", -6 * time.Minute, body, 401},
		{"modified", 0, `{"input":"tampered"}`, 401},
		{"oversize", 0, strings.Repeat("a", (32<<10)+1), 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "http://example.test/v1/webhooks/sample", strings.NewReader(tc.payload))
			req.SetPathValue("id", "sample")
			stamp := strconv.FormatInt(now.Add(tc.delta).Unix(), 10)
			mac := hmac.New(sha256.New, key)
			mac.Write([]byte(stamp + "\n/v1/webhooks/sample\ndelivery\n" + body))
			req.Header.Set("X-AgentDock-Timestamp", stamp)
			req.Header.Set("X-AgentDock-Delivery", "delivery")
			req.Header.Set("X-AgentDock-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			handleWebhook(w, req, key, now, func(w http.ResponseWriter, _ []byte, _, _ string) { w.WriteHeader(202) })
			if w.Code != tc.want {
				t.Fatalf("got %d, want %d", w.Code, tc.want)
			}
		})
	}
}
