package httpapi

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/0xyz-exe/gorelay/internal/store"
)

type flowRepo struct{ tenant string }

func (*flowRepo) Authenticate(context.Context, []byte) (store.Identity, error) {
	return store.Identity{TenantID: "tenant-a", KeyID: "key-t"}, nil
}
func (f *flowRepo) CreateEndpoint(_ context.Context, tenant, url string, _ []byte) (store.Endpoint, error) {
	f.tenant = tenant
	return store.Endpoint{ID: "ep-1", URL: url}, nil
}
func (f *flowRepo) ListEndpoints(_ context.Context, tenant string) ([]store.Endpoint, error) {
	f.tenant = tenant
	return []store.Endpoint{{ID: "ep-1", URL: "https://hooks.example.com"}}, nil
}
func (f *flowRepo) CreateEvent(_ context.Context, tenant, _ string, _ []byte) (store.Event, error) {
	f.tenant = tenant
	return store.Event{ID: "event-1", DeliveryIDs: []string{"delivery-1"}}, nil
}
func (f *flowRepo) ReplayDelivery(_ context.Context, tenant, _, actor string) (string, error) {
	f.tenant = tenant
	if actor != "key-t" {
		return "", context.Canceled
	}
	return "replay-1", nil
}
func (*flowRepo) ListDeliveries(context.Context, string, string, int) ([]store.DashboardDelivery, error) {
	return nil, nil
}
func (*flowRepo) ListEvents(context.Context, string, int) ([]map[string]any, error) { return nil, nil }

func TestReplayFlowIsAuthenticatedAndTenantScoped(t *testing.T) {
	repo := &flowRepo{}
	h := New(repo, make([]byte, 32))
	r := httptest.NewRequest(http.MethodPost, "/v1/deliveries/123e4567-e89b-12d3-a456-426614174000/replay", nil)
	r.Header.Set("Authorization", "Bearer 01234567890123456789012345678901")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusAccepted || repo.tenant != "tenant-a" || !strings.Contains(w.Body.String(), "replay-1") {
		t.Fatalf("status=%d tenant=%s body=%s", w.Code, repo.tenant, w.Body.String())
	}
}

func TestEndpointFlowScopesTenantAndNeverReturnsSecret(t *testing.T) {
	repo := &flowRepo{}
	h := newAPI(repo, make([]byte, 32), func(context.Context, string) ([]net.IP, error) { return []net.IP{net.ParseIP("8.8.8.8")}, nil })
	r := httptest.NewRequest(http.MethodPost, "/v1/endpoints", strings.NewReader(`{"url":"https://hooks.example.com","signing_secret":"01234567890123456789012345678901"}`))
	r.Header.Set("Authorization", "Bearer 01234567890123456789012345678901")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusCreated || repo.tenant != "tenant-a" {
		t.Fatalf("create status=%d tenant=%s", w.Code, repo.tenant)
	}
	if strings.Contains(w.Body.String(), "signing_secret") || strings.Contains(w.Body.String(), "01234567890123456789012345678901") {
		t.Fatal("secret leaked in API response")
	}
	r = httptest.NewRequest(http.MethodGet, "/v1/endpoints", nil)
	r.Header.Set("Authorization", "Bearer 01234567890123456789012345678901")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK || repo.tenant != "tenant-a" || !strings.Contains(w.Body.String(), "ep-1") {
		t.Fatalf("list status=%d tenant=%s response=%s", w.Code, repo.tenant, w.Body.String())
	}
}

func TestEventFlowValidatesBodyAndScopesTenant(t *testing.T) {
	repo := &flowRepo{}
	h := New(repo, make([]byte, 32))
	key := "Bearer 01234567890123456789012345678901"
	for _, body := range []string{"null", "[]", "\"text\"", "{} trailing"} {
		r := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(body))
		r.Header.Set("Authorization", key)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", "evt-1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusBadRequest {
			t.Errorf("body %q status=%d", body, w.Code)
		}
	}
	r := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(`{"type":"invoice.paid"}`))
	r.Header.Set("Authorization", key)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", "evt-1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusAccepted || repo.tenant != "tenant-a" || !strings.Contains(w.Body.String(), "delivery-1") {
		t.Fatalf("status=%d tenant=%s response=%s", w.Code, repo.tenant, w.Body.String())
	}
}
