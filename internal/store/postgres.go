package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

var ErrConflict = errors.New("idempotency key already used for a different payload")
var ErrNoEndpoints = errors.New("tenant has no enabled endpoints")

type Store struct{ pool *pgxpool.Pool }
type Identity struct{ TenantID, KeyID string }
type Endpoint struct {
	ID        string    `json:"id"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"created_at"`
}
type Event struct {
	ID          string
	DeliveryIDs []string
	Duplicate   bool
}
type DashboardDelivery struct {
	ID             string    `json:"id"`
	EventID        string    `json:"event_id"`
	EndpointID     string    `json:"endpoint_id"`
	State          string    `json:"state"`
	Attempts       int       `json:"attempts"`
	CreatedAt      time.Time `json:"created_at"`
	AttemptHistory []Attempt `json:"attempts_history"`
}
type Attempt struct {
	Number     int        `json:"number"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	HTTPStatus *int       `json:"http_status,omitempty"`
	DurationMS *int64     `json:"duration_ms,omitempty"`
	Error      string     `json:"error,omitempty"`
}

func Open(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse database config: %w", err)
	}
	cfg.MaxConns = 12
	cfg.MinConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return &Store{pool: pool}, nil
}
func (s *Store) Close()                         { s.pool.Close() }
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return fmt.Errorf("create migration table: %w", err)
	}
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(716294103)`); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("lock migrations: %w", err)
		}
		var exists bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)`, e.Name()).Scan(&exists)
		if err == nil && !exists {
			var sql []byte
			sql, err = migrationFiles.ReadFile("migrations/" + e.Name())
			if err == nil {
				for _, statement := range strings.Split(string(sql), ";") {
					if strings.TrimSpace(statement) == "" {
						continue
					}
					if _, err = tx.Exec(ctx, statement); err != nil {
						break
					}
				}
			}
			if err == nil {
				_, err = tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES($1)`, e.Name())
			}
		}
		if err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("apply migration %s: %w", e.Name(), err)
		}
		if err = tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit migration %s: %w", e.Name(), err)
		}
	}
	return nil
}

func randomID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:], nil
}
func (s *Store) BootstrapTenant(ctx context.Context, name string, key []byte) (string, error) {
	if len(key) < 32 || len(key) > 256 {
		return "", errors.New("bootstrap API key must be 32-256 bytes")
	}
	id, err := randomID()
	if err != nil {
		return "", err
	}
	kid, err := randomID()
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(key)
	var existingTenantID string
	lookupErr := s.pool.QueryRow(ctx, `SELECT tenant_id::text FROM api_keys WHERE key_hash=$1 AND revoked_at IS NULL`, hash[:]).Scan(&existingTenantID)
	if lookupErr == nil {
		return existingTenantID, nil
	}
	if !errors.Is(lookupErr, pgx.ErrNoRows) {
		return "", lookupErr
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `INSERT INTO tenants(id,name) VALUES($1,$2)`, id, name); err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO api_keys(id,tenant_id,key_hash,prefix) VALUES($1,$2,$3,$4)`, kid, id, hash[:], hex.EncodeToString(key[:min(len(key), 4)])); err != nil {
		return "", err
	}
	return id, tx.Commit(ctx)
}
func (s *Store) Authenticate(ctx context.Context, key []byte) (Identity, error) {
	hash := sha256.Sum256(key)
	var i Identity
	err := s.pool.QueryRow(ctx, `SELECT tenant_id::text,id::text FROM api_keys WHERE key_hash=$1 AND revoked_at IS NULL`, hash[:]).Scan(&i.TenantID, &i.KeyID)
	return i, err
}
func (s *Store) ListEndpoints(ctx context.Context, tenantID string) ([]Endpoint, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text,url,created_at FROM endpoints WHERE tenant_id=$1 ORDER BY created_at DESC,id LIMIT 500`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Endpoint, 0)
	for rows.Next() {
		var ep Endpoint
		if err = rows.Scan(&ep.ID, &ep.URL, &ep.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, ep)
	}
	return items, rows.Err()
}

func (s *Store) CreateEndpoint(ctx context.Context, tenantID, url string, secretCiphertext []byte) (Endpoint, error) {
	if len(secretCiphertext) == 0 {
		return Endpoint{}, errors.New("encrypted endpoint secret required")
	}
	id, err := randomID()
	if err != nil {
		return Endpoint{}, err
	}
	var ep Endpoint
	ep.ID = id
	ep.URL = url
	err = s.pool.QueryRow(ctx, `INSERT INTO endpoints(id,tenant_id,url,secret_ciphertext) VALUES($1,$2,$3,$4) RETURNING created_at`, id, tenantID, url, secretCiphertext).Scan(&ep.CreatedAt)
	return ep, err
}
func (s *Store) CreateEvent(ctx context.Context, tenantID, idem string, payload []byte) (Event, error) {
	if len(idem) == 0 || len(idem) > 200 || len(payload) == 0 || !json.Valid(payload) {
		return Event{}, errors.New("invalid event input")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Event{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, tenantID+":"+idem); err != nil {
		return Event{}, err
	}
	var existingID string
	var payloadMatches bool
	err = tx.QueryRow(ctx, `SELECT id::text,payload = $3 FROM events WHERE tenant_id=$1 AND idempotency_key=$2 FOR UPDATE`, tenantID, idem, payload).Scan(&existingID, &payloadMatches)
	if err == nil {
		if !payloadMatches {
			return Event{}, ErrConflict
		}
		rows, e := tx.Query(ctx, `SELECT id::text FROM deliveries WHERE tenant_id=$1 AND event_id=$2 AND source_delivery_id IS NULL ORDER BY id`, tenantID, existingID)
		if e != nil {
			return Event{}, e
		}
		ev := Event{ID: existingID, Duplicate: true}
		for rows.Next() {
			var id string
			if e = rows.Scan(&id); e != nil {
				rows.Close()
				return Event{}, e
			}
			ev.DeliveryIDs = append(ev.DeliveryIDs, id)
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return Event{}, e
		}
		if e = tx.Commit(ctx); e != nil {
			return Event{}, e
		}
		return ev, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Event{}, err
	}
	eventID, err := randomID()
	if err != nil {
		return Event{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO events(id,tenant_id,idempotency_key,payload) VALUES($1,$2,$3,$4)`, eventID, tenantID, idem, payload); err != nil {
		return Event{}, err
	}
	rows, err := tx.Query(ctx, `SELECT id::text FROM endpoints WHERE tenant_id=$1 AND enabled ORDER BY id FOR SHARE`, tenantID)
	if err != nil {
		return Event{}, err
	}
	var endpointIDs []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return Event{}, err
		}
		endpointIDs = append(endpointIDs, id)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return Event{}, err
	}
	if len(endpointIDs) == 0 {
		return Event{}, ErrNoEndpoints
	}
	result := Event{ID: eventID}
	for _, eid := range endpointIDs {
		did, e := randomID()
		if e != nil {
			return Event{}, e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO deliveries(id,tenant_id,event_id,endpoint_id) VALUES($1,$2,$3,$4)`, did, tenantID, eventID, eid); e != nil {
			return Event{}, e
		}
		result.DeliveryIDs = append(result.DeliveryIDs, did)
	}
	if err = tx.Commit(ctx); err != nil {
		return Event{}, err
	}
	return result, nil
}
func (s *Store) DeleteTenants(ctx context.Context, tenantIDs ...string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM tenants WHERE id::text = ANY($1::text[])`, tenantIDs)
	return err
}
func (s *Store) CountTenantEvents(ctx context.Context, tenantID string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM events WHERE tenant_id=$1`, tenantID).Scan(&n)
	return n, err
}
func (s *Store) CountDeliveries(ctx context.Context, eventID string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM deliveries WHERE event_id=$1`, eventID).Scan(&n)
	return n, err
}
func (s *Store) EventForTenant(ctx context.Context, tenantID, eventID string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM events WHERE tenant_id=$1 AND id=$2)`, tenantID, eventID).Scan(&ok)
	return ok, err
}
func (s *Store) ListDeliveries(ctx context.Context, tenantID, state string, limit int) ([]DashboardDelivery, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text,event_id::text,endpoint_id::text,state,attempts,created_at FROM deliveries WHERE tenant_id=$1 AND ($2::text IS NULL OR state=$2) ORDER BY created_at DESC,id LIMIT $3`, tenantID, nullString(state), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DashboardDelivery, 0)
	for rows.Next() {
		var d DashboardDelivery
		if err = rows.Scan(&d.ID, &d.EventID, &d.EndpointID, &d.State, &d.Attempts, &d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		aRows, e := s.pool.Query(ctx, `SELECT number,started_at,finished_at,http_status,duration_ms,COALESCE(sanitized_error,'') FROM attempts WHERE tenant_id=$1 AND delivery_id=$2 ORDER BY number`, tenantID, out[i].ID)
		if e != nil {
			return nil, e
		}
		out[i].AttemptHistory = make([]Attempt, 0)
		for aRows.Next() {
			var a Attempt
			if e = aRows.Scan(&a.Number, &a.StartedAt, &a.FinishedAt, &a.HTTPStatus, &a.DurationMS, &a.Error); e != nil {
				aRows.Close()
				return nil, e
			}
			out[i].AttemptHistory = append(out[i].AttemptHistory, a)
		}
		aRows.Close()
		if e = aRows.Err(); e != nil {
			return nil, e
		}
	}
	return out, nil
}
func nullString(v string) any {
	if v == "" {
		return nil
	}
	return v
}
func (s *Store) ListEvents(ctx context.Context, tenantID string, limit int) ([]map[string]any, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text,idempotency_key,created_at FROM events WHERE tenant_id=$1 ORDER BY created_at DESC,id LIMIT $2`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	for rows.Next() {
		var id, key string
		var at time.Time
		if err = rows.Scan(&id, &key, &at); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "idempotency_key": key, "created_at": at})
	}
	return out, rows.Err()
}
