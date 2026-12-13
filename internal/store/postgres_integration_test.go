package store

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMigrationContainsCoreTenantConstraints(t *testing.T) {
	sql, err := migrationFiles.ReadFile("migrations/001_core.sql")
	if err != nil {
		t.Fatal(err)
	}
	workerSQL, err := migrationFiles.ReadFile("migrations/002_delivery_worker.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"CREATE TABLE IF NOT EXISTS tenants", "CREATE TABLE IF NOT EXISTS api_keys", "key_hash bytea NOT NULL UNIQUE", "CREATE TABLE IF NOT EXISTS endpoints", "CREATE TABLE IF NOT EXISTS events", "UNIQUE (tenant_id, idempotency_key)", "CREATE TABLE IF NOT EXISTS deliveries", "CREATE TABLE IF NOT EXISTS attempts", "FOREIGN KEY (tenant_id, event_id)", "FOREIGN KEY (tenant_id, endpoint_id)"} {
		if !strings.Contains(string(sql), required) {
			t.Errorf("migration missing %q", required)
		}
	}
	for _, required := range []string{"lease_until", "lease_token", "next_attempt_at", "source_delivery_id", "CREATE TABLE IF NOT EXISTS delivery_replays", "deliveries_source_tenant_fk"} {
		if !strings.Contains(string(workerSQL), required) {
			t.Errorf("worker migration missing %q", required)
		}
	}
	if !strings.Contains(string(mustReadMigration(t, "migrations/002_delivery_worker.sql")), "source_delivery_id") {
		t.Fatal("missing replay linkage")
	}
}
func mustReadMigration(t *testing.T, name string) []byte {
	t.Helper()
	b, err := migrationFiles.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPostgresTenantAuthenticationAndDurableEvent(t *testing.T) {
	dsn := os.Getenv("GORELAY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set GORELAY_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := Open(ctx, dsn)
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
	name := fmt.Sprintf("integration-%d", time.Now().UnixNano())
	tenantA, err := db.BootstrapTenant(ctx, name+"-a", keyA)
	if err != nil {
		t.Fatal(err)
	}
	tenantB, err := db.BootstrapTenant(ctx, name+"-b", keyB)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.DeleteTenants(context.Background(), tenantA, tenantB) }()
	identA, err := db.Authenticate(ctx, keyA)
	if err != nil || identA.TenantID != tenantA {
		t.Fatalf("tenant A authentication = %+v, %v", identA, err)
	}
	if _, err = db.Authenticate(ctx, []byte("wrong-key-not-even-close-to-valid")); err == nil {
		t.Fatal("unknown API key authenticated")
	}
	if _, err = db.CreateEndpoint(ctx, tenantA, "https://hooks.example.test/receive", []byte("ciphertext")); err != nil {
		t.Fatal(err)
	}
	if _, err = db.CreateEndpoint(ctx, tenantB, "https://hooks.example.test/receive", []byte("ciphertext")); err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"type":"invoice.paid","amount":10}`)
	event, err := db.CreateEvent(ctx, tenantA, "idem-1", payload)
	if err != nil {
		t.Fatal(err)
	}
	if event.Duplicate || len(event.DeliveryIDs) != 1 {
		t.Fatalf("new event result = %+v", event)
	}
	count, err := db.CountTenantEvents(ctx, tenantA)
	if err != nil || count != 1 {
		t.Fatalf("tenant A events=%d err=%v", count, err)
	}
	count, err = db.CountTenantEvents(ctx, tenantB)
	if err != nil || count != 0 {
		t.Fatalf("tenant B events=%d err=%v", count, err)
	}
	count, err = db.CountDeliveries(ctx, event.ID)
	if err != nil || count != 1 {
		t.Fatalf("deliveries=%d err=%v", count, err)
	}
	ok, err := db.EventForTenant(ctx, tenantB, event.ID)
	if err != nil || ok {
		t.Fatalf("cross-tenant event access ok=%v err=%v", ok, err)
	}
	durable, err := db.CreateEvent(ctx, tenantA, "idem-1", payload)
	if err != nil || !durable.Duplicate || durable.ID != event.ID {
		t.Fatalf("idempotent replay = %+v, %v", durable, err)
	}
	if _, err = db.CreateEvent(ctx, tenantA, "idem-1", []byte(`{"type":"changed"}`)); err != ErrConflict {
		t.Fatalf("idempotency payload conflict = %v", err)
	}
}
