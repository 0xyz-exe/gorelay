package httpapi

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/0xyz-exe/gorelay/internal/store"
)

type authStub struct{ err error }

func (s authStub) Authenticate(context.Context, []byte) (store.Identity, error) {
	return store.Identity{TenantID: "t", KeyID: "key-t"}, s.err
}
func (authStub) CreateEndpoint(context.Context, string, string, []byte) (store.Endpoint, error) {
	return store.Endpoint{}, nil
}
func (authStub) ListEndpoints(context.Context, string) ([]store.Endpoint, error) { return nil, nil }
func (authStub) CreateEvent(context.Context, string, string, []byte) (store.Event, error) {
	return store.Event{}, nil
}
func (authStub) ReplayDelivery(context.Context, string, string, string) (string, error) {
	return "replay-1", nil
}
func (authStub) ListDeliveries(context.Context, string, string, int) ([]store.DashboardDelivery, error) {
	return nil, nil
}
func (authStub) ListEvents(context.Context, string, int) ([]map[string]any, error) { return nil, nil }

func TestDashboardIsServedWithoutExposingAPIData(t *testing.T) {
	h := New(authStub{}, make([]byte, 32))
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Delivery overview") || !strings.Contains(w.Body.String(), "Connect your tenant") {
		t.Fatalf("dashboard status=%d", w.Code)
	}
}

func TestBearerAuthenticationGate(t *testing.T) {
	for _, tc := range []struct {
		name, header string
		authErr      error
		want         int
	}{
		{"missing", "", nil, http.StatusUnauthorized},
		{"short", "Bearer short", nil, http.StatusUnauthorized},
		{"unknown", "Bearer 01234567890123456789012345678901", errors.New("no rows"), http.StatusUnauthorized},
		{"valid", "Bearer 01234567890123456789012345678901", nil, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := New(authStub{err: tc.authErr}, make([]byte, 32))
			r := httptest.NewRequest(http.MethodPost, "/v1/events", nil)
			if tc.header != "" {
				r.Header.Set("Authorization", tc.header)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("status=%d want %d", w.Code, tc.want)
			}
		})
	}
}

func TestEndpointURLRejectsUnsafeSchemesAndPrivateDNS(t *testing.T) {
	public := func(context.Context, string) ([]net.IP, error) { return []net.IP{net.ParseIP("8.8.8.8")}, nil }
	for _, raw := range []string{"http://example.com/hook", "https://user:pass@example.com/hook", "file:///etc/passwd", "https://example.com:8443/hook"} {
		if validatePublicURLWithLookup(context.Background(), raw, public) == nil {
			t.Errorf("accepted invalid endpoint %q", raw)
		}
	}
	for _, ip := range []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("10.0.0.1"), net.ParseIP("169.254.169.254"), net.ParseIP("::ffff:127.0.0.1")} {
		err := validatePublicURLWithLookup(context.Background(), "https://hooks.example.com/hook", func(context.Context, string) ([]net.IP, error) { return []net.IP{ip}, nil })
		if err == nil {
			t.Errorf("accepted private/reserved DNS answer %s", ip)
		}
	}
	if err := validatePublicURLWithLookup(context.Background(), "https://hooks.example.com/hook", public); err != nil {
		t.Fatalf("test public IP rejected: %v", err)
	}
}
