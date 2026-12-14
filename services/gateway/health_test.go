package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHealthEndpoints(t *testing.T) {
	databaseError := errors.New("database connection failed: password=secret")
	var calls int
	handler := newHealthHandler(func(context.Context) error {
		calls++
		return databaseError
	}, time.Second)

	assertStatus := func(path string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != status {
			t.Fatalf("%s returned %d, want %d", path, w.Code, status)
		}
		if strings.Contains(w.Body.String(), "secret") {
			t.Fatal("health endpoint exposed database error")
		}
	}

	assertStatus("/healthz", http.StatusOK)
	if calls != 0 {
		t.Fatalf("liveness called the database %d times", calls)
	}
	assertStatus("/readyz", http.StatusServiceUnavailable)
	databaseError = nil
	assertStatus("/readyz", http.StatusOK)
	assertStatus("/unknown", http.StatusNotFound)
	if calls != 2 {
		t.Fatalf("readiness called the database %d times, want 2", calls)
	}
}

func TestReadinessBoundsDatabaseCheck(t *testing.T) {
	handler := newHealthHandler(func(ctx context.Context) error {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 100*time.Millisecond {
			t.Fatal("readiness check had no bounded deadline")
		}
		<-ctx.Done()
		return ctx.Err()
	}, time.Millisecond)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("timeout returned %d, want 503", w.Code)
	}
}

func TestHealthEndpointsRejectPost(t *testing.T) {
	handler := newHealthHandler(func(context.Context) error {
		t.Fatal("POST reached readiness checker")
		return nil
	}, time.Second)
	for _, path := range []string{"/healthz", "/readyz"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		if w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("POST %s returned %d, want 405", path, w.Code)
		}
	}
}
