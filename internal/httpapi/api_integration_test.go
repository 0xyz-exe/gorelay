package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/0xyz-exe/gorelay/internal/store"
)

func TestPostgresAuthenticatedEventFlowAndTenantIsolation(t *testing.T) {
	dsn := os.Getenv("GORELAY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set GORELAY_TEST_DATABASE_URL to run PostgreSQL API integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	keyA := make([]byte, 32)
	keyB := make([]byte, 32)
	_, _ = rand.Read(keyA)
	_, _ = rand.Read(keyB)
	keyA = []byte(hex.EncodeToString(keyA))
	keyB = []byte(hex.EncodeToString(keyB))
	name := fmt.Sprintf("api-integration-%d", time.Now().UnixNano())
	tenantA, err := db.BootstrapTenant(ctx, name+"-a", keyA)
	if err != nil {
		t.Fatal(err)
	}
	tenantB, err := db.BootstrapTenant(ctx, name+"-b", keyB)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.DeleteTenants(context.Background(), tenantA, tenantB) }()
	secret := make([]byte, 32)
	_, _ = rand.Read(secret)
	handler := newAPI(db, secret, func(context.Context, string) ([]net.IP, error) { return []net.IP{net.ParseIP("8.8.8.8")}, nil })
	request := func(method, path string, body []byte, key []byte, idem string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if key != nil {
			r.Header.Set("Authorization", "Bearer "+string(key))
		}
		if idem != "" {
			r.Header.Set("Idempotency-Key", idem)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if got := request(http.MethodPost, "/v1/endpoints", []byte(`{"url":"https://example.com/hook","signing_secret":"integration-secret-012345678901234567890123456789"}`), nil, "").Code; got != http.StatusUnauthorized {
		t.Fatalf("unauthenticated endpoint status=%d", got)
	}
	if got := request(http.MethodPost, "/v1/endpoints", []byte(`{"url":"https://example.com/hook","signing_secret":"integration-secret-012345678901234567890123456789"}`), keyA, "").Code; got != http.StatusCreated {
		t.Fatalf("endpoint status=%d body=%s", got, "endpoint response redacted")
	}
	if got := request(http.MethodPost, "/v1/endpoints", []byte(`{"url":"https://example.com/other","signing_secret":"integration-secret-012345678901234567890123456789"}`), keyB, "").Code; got != http.StatusCreated {
		t.Fatalf("tenant B endpoint status=%d", got)
	}
	if got := request(http.MethodPost, "/v1/events", []byte(`{"type":"test"}`), keyA, "evt-1").Code; got != http.StatusAccepted {
		t.Fatalf("event status=%d", got)
	}
	var event struct {
		ID          string   `json:"id"`
		DeliveryIDs []string `json:"delivery_ids"`
	}
	if err = json.Unmarshal(request(http.MethodPost, "/v1/events", []byte(`{"type":"test"}`), keyA, "evt-1").Body.Bytes(), &event); err != nil {
		t.Fatal(err)
	}
	if event.ID == "" || len(event.DeliveryIDs) != 1 {
		t.Fatalf("event response missing durable delivery identity: %+v", event)
	}
	if got := request(http.MethodPost, "/v1/events", []byte(`{"type":"test"}`), keyB, "evt-b").Code; got != http.StatusAccepted {
		t.Fatalf("tenant B event status=%d", got)
	}
	count, err := db.CountTenantEvents(ctx, tenantA)
	if err != nil || count != 1 {
		t.Fatalf("tenant A event count=%d err=%v", count, err)
	}
	count, err = db.CountTenantEvents(ctx, tenantB)
	if err != nil || count != 1 {
		t.Fatalf("tenant B event count=%d err=%v", count, err)
	}
	if got := request(http.MethodPost, "/v1/events", []byte(`{"type":"test"}`), keyA, "evt-1").Code; got != http.StatusOK {
		t.Fatalf("idempotent retry status=%d", got)
	}
}
