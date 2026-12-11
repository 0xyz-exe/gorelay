package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSignatureValidation(t *testing.T) {
	secret := []byte("receiver-secret")
	body := []byte(`{"type":"invoice.paid"}`)
	now := time.Unix(1_800_000_000, 0)
	ts := "1800000000"
	valid := signature(secret, ts, body)
	if err := verifySignature(secret, ts, body, valid, now, 5*time.Minute); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	if err := verifySignature(secret, ts, body, signature(secret, ts, []byte("tampered")), now, 5*time.Minute); err == nil {
		t.Fatal("tampered body accepted")
	}
	if err := verifySignature(secret, "1799990000", body, valid, now, 5*time.Minute); err == nil {
		t.Fatal("expired timestamp accepted")
	}
	if err := verifySignature(secret, ts, body, "sha256=bad", now, 5*time.Minute); err == nil {
		t.Fatal("bad signature accepted")
	}
}

func TestHealthEndpoint(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	r := httptest.NewRecorder()
	mux.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if r.Code != http.StatusNoContent {
		t.Fatalf("health status = %d, want %d", r.Code, http.StatusNoContent)
	}
}
