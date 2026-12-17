package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthAndUnready(t *testing.T) {
	server := &Server{
		Log:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		AuthMode:   "hmac",
		CORSOrigin: "http://localhost:5173",
	}
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)

	health, err := http.Get(ts.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer health.Body.Close()
	if health.StatusCode != http.StatusOK {
		t.Fatalf("health status %d", health.StatusCode)
	}
	if health.Header.Get("X-Request-Id") == "" {
		t.Fatal("missing request id")
	}
	if health.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff header")
	}

	ready, err := http.Get(ts.URL + "/ready")
	if err != nil {
		t.Fatal(err)
	}
	defer ready.Body.Close()
	if ready.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("ready status %d, want 503 without a database", ready.StatusCode)
	}
}
