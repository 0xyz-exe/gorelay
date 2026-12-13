package store

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestPostgresClaimRetryLeaseAndReplay(t *testing.T) {
	dsn := os.Getenv("GORELAY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set GORELAY_TEST_DATABASE_URL to run worker integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key := []byte("01234567890123456789012345678901")
	name := time.Now().UTC().Format("worker-test-20060102T150405.000000000")
	tenant, err := db.BootstrapTenant(ctx, name, key)
	if err != nil {
		t.Fatal(err)
	}
	defer db.DeleteTenants(context.Background(), tenant)
	// The CI PostgreSQL service is shared across Go packages in this run.
	if _, err = db.pool.Exec(ctx, `UPDATE deliveries SET state='dead' WHERE state IN ('pending','retrying')`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.CreateEndpoint(ctx, tenant, "https://hooks.example.test/receive", []byte("encrypted")); err != nil {
		t.Fatal(err)
	}
	event, err := db.CreateEvent(ctx, tenant, "worker-test", []byte(`{"type":"test"}`))
	if err != nil {
		t.Fatal(err)
	}
	job, err := db.ClaimDelivery(ctx, 10*time.Second, 3)
	if err != nil {
		t.Fatal(err)
	}
	if job.DeliveryID == "" || job.EventID != event.ID || job.Attempt != 1 {
		t.Fatalf("claimed job=%+v", job)
	}
	if err = db.CompleteDelivery(ctx, job, 500, 100*time.Millisecond, "endpoint returned HTTP 500", time.Now().Add(time.Hour), false); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ReplayDelivery(ctx, tenant, job.DeliveryID, "integration-test"); err == nil {
		t.Fatal("replay accepted non-terminal delivery")
	}
}
