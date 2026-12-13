package httpapi

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/0xyz-exe/gorelay/internal/outbound"
	"github.com/0xyz-exe/gorelay/internal/store"
)

type repository interface {
	Authenticate(context.Context, []byte) (store.Identity, error)
	CreateEndpoint(context.Context, string, string, []byte) (store.Endpoint, error)
	ListEndpoints(context.Context, string) ([]store.Endpoint, error)
	CreateEvent(context.Context, string, string, []byte) (store.Event, error)
	ReplayDelivery(context.Context, string, string, string) (string, error)
	ListDeliveries(context.Context, string, string, int) ([]store.DashboardDelivery, error)
	ListEvents(context.Context, string, int) ([]map[string]any, error)
}

//go:embed dashboard.html
var dashboardHTML []byte

type API struct {
	db        repository
	secretKey []byte
	lookupIP  func(context.Context, string) ([]net.IP, error)
}

func New(db repository, secretKey []byte) http.Handler {
	return newAPI(db, secretKey, func(ctx context.Context, host string) ([]net.IP, error) {
		return net.DefaultResolver.LookupIP(ctx, "ip", host)
	})
}

func newAPI(db repository, secretKey []byte, lookup func(context.Context, string) ([]net.IP, error)) http.Handler {
	a := &API{db: db, secretKey: append([]byte(nil), secretKey...), lookupIP: lookup}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/endpoints", a.auth(a.createEndpoint))
	mux.HandleFunc("GET /v1/endpoints", a.auth(a.listEndpoints))
	mux.HandleFunc("POST /v1/events", a.auth(a.createEvent))
	mux.HandleFunc("POST /v1/deliveries/{id}/replay", a.auth(a.replayDelivery))
	mux.HandleFunc("GET /v1/events", a.auth(a.listEvents))
	mux.HandleFunc("GET /v1/deliveries", a.auth(a.listDeliveries))
	mux.HandleFunc("GET /", a.dashboard)
	return mux
}

type identityContextKey struct{}

func (a *API) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		key := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		if len(key) < 32 || len(key) > 256 {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		identity, err := a.db.Authenticate(r.Context(), []byte(key))
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), identityContextKey{}, identity)))
	}
}
func identity(r *http.Request) store.Identity {
	return r.Context().Value(identityContextKey{}).(store.Identity)
}
func writeError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return errors.New("content type")
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}
func (a *API) listEndpoints(w http.ResponseWriter, r *http.Request) {
	items, err := a.db.ListEndpoints(r.Context(), identity(r).TenantID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(items)
}

func (a *API) createEndpoint(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL           string `json:"url"`
		SigningSecret string `json:"signing_secret"`
	}
	if decodeJSON(w, r, &in) != nil {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if len(in.URL) > 2048 || validatePublicURLWithLookup(r.Context(), in.URL, a.lookupIP) != nil {
		writeError(w, http.StatusBadRequest, "invalid_endpoint_url")
		return
	}
	if len(in.SigningSecret) < 32 || len(in.SigningSecret) > 256 {
		writeError(w, http.StatusBadRequest, "invalid_signing_secret")
		return
	}
	ciphertext, err := store.EncryptSecret(a.secretKey, []byte(in.SigningSecret))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	ep, err := a.db.CreateEndpoint(r.Context(), identity(r).TenantID, in.URL, ciphertext)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}{ep.ID, ep.URL})
}
func (a *API) createEvent(w http.ResponseWriter, r *http.Request) {
	idem := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(idem) < 1 || len(idem) > 200 {
		writeError(w, http.StatusBadRequest, "invalid_idempotency_key")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large")
		return
	}
	if !json.Valid(body) {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	var compact map[string]json.RawMessage
	if err = json.Unmarshal(body, &compact); err != nil || compact == nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	result, err := a.db.CreateEvent(r.Context(), identity(r).TenantID, idem, body)
	if errors.Is(err, store.ErrNoEndpoints) {
		writeError(w, http.StatusConflict, "no_enabled_endpoints")
		return
	}
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "idempotency_conflict")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if result.Duplicate {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(http.StatusAccepted)
	}
	_ = json.NewEncoder(w).Encode(struct {
		ID          string   `json:"id"`
		DeliveryIDs []string `json:"delivery_ids"`
		Duplicate   bool     `json:"duplicate"`
	}{result.ID, result.DeliveryIDs, result.Duplicate})
}
func (a *API) replayDelivery(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if len(id) != 36 {
		writeError(w, http.StatusBadRequest, "invalid_delivery_id")
		return
	}
	newID, err := a.db.ReplayDelivery(r.Context(), identity(r).TenantID, id, identity(r).KeyID)
	if err != nil {
		writeError(w, http.StatusConflict, "delivery_not_replayable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]string{"delivery_id": newID, "state": "pending"})
}

func (a *API) dashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(dashboardHTML)
}
func (a *API) listEvents(w http.ResponseWriter, r *http.Request) {
	items, err := a.db.ListEvents(r.Context(), identity(r).TenantID, 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(items)
}
func (a *API) listDeliveries(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	if state != "" && state != "pending" && state != "running" && state != "retrying" && state != "succeeded" && state != "dead" {
		writeError(w, http.StatusBadRequest, "invalid_state")
		return
	}
	items, err := a.db.ListDeliveries(r.Context(), identity(r).TenantID, state, 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(items)
}
func validatePublicURL(ctx context.Context, raw string) error {
	return validatePublicURLWithLookup(ctx, raw, func(ctx context.Context, host string) ([]net.IP, error) {
		return net.DefaultResolver.LookupIP(ctx, "ip", host)
	})
}

func validatePublicURLWithLookup(ctx context.Context, raw string, lookup func(context.Context, string) ([]net.IP, error)) error {
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return errors.New("invalid destination")
	}
	if port := u.Port(); port != "" && port != "443" {
		return errors.New("invalid port")
	}
	ips, err := lookup(ctx, u.Hostname())
	if err != nil || len(ips) == 0 {
		return errors.New("destination resolution failed")
	}
	for _, ip := range ips {
		if !outbound.PublicIP(ip) {
			return errors.New("destination must resolve to public addresses")
		}
	}
	return nil
}
