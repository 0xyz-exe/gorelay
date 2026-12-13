package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/0xyz-exe/gorelay/internal/store"
	"github.com/mxschmitt/playwright-go"
)

func TestDashboardE2EPostgres(t *testing.T) {
	dsn := os.Getenv("GORELAY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set GORELAY_TEST_DATABASE_URL to run PostgreSQL dashboard E2E")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	db, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	secretKey := make([]byte, 32)
	if _, err = rand.Read(secretKey); err != nil {
		t.Fatal(err)
	}
	keyBytes := make([]byte, 32)
	if _, err = rand.Read(keyBytes); err != nil {
		t.Fatal(err)
	}
	apiKey := hex.EncodeToString(keyBytes)
	name := fmt.Sprintf("dashboard-e2e-%d", time.Now().UnixNano())
	tenant, err := db.BootstrapTenant(ctx, name, []byte(apiKey))
	if err != nil {
		t.Fatal(err)
	}
	defer db.DeleteTenants(context.Background(), tenant)
	api := newAPI(db, secretKey, func(context.Context, string) ([]net.IP, error) { return []net.IP{net.ParseIP("8.8.8.8")}, nil })
	mux := http.NewServeMux()
	mux.Handle("/v1/", api)
	mux.Handle("/", api)
	server := httptest.NewServer(mux)
	defer server.Close()
	pw, err := playwright.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer pw.Stop()
	browser, err := pw.Chromium.Launch()
	if err != nil {
		t.Fatal(err)
	}
	defer browser.Close()
	page, err := browser.NewPage()
	if err != nil {
		t.Fatal(err)
	}
	page.SetDefaultTimeout(10000)
	if _, err = page.Goto(server.URL); err != nil {
		t.Fatal(err)
	}
	if err = page.GetByLabel("API key").Fill(apiKey); err != nil {
		t.Fatal(err)
	}
	if err = page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Connect"}).Click(); err != nil {
		t.Fatal(err)
	}
	if err = page.GetByText("Connected securely for this tab").WaitFor(); err != nil {
		t.Fatal(err)
	}
	if err = page.Locator("[data-view=endpoints]").First().Click(); err != nil {
		t.Fatal(err)
	}
	if err = page.Locator("[data-action=new-endpoint]").Click(); err != nil {
		t.Fatal(err)
	}
	if err = page.GetByLabel("HTTPS destination").Fill("https://hooks.example.com/events"); err != nil {
		t.Fatal(err)
	}
	signingSecret := make([]byte, 32)
	if _, err = rand.Read(signingSecret); err != nil {
		t.Fatal(err)
	}
	if err = page.GetByLabel("Signing secret").Fill(hex.EncodeToString(signingSecret)); err != nil {
		t.Fatal(err)
	}
	if err = page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Register endpoint"}).Click(); err != nil {
		t.Fatal(err)
	}
	if err = page.GetByText("Endpoint registered").WaitFor(); err != nil {
		t.Fatal(err)
	}
	if err = page.Locator("[data-view=events]").First().Click(); err != nil {
		t.Fatal(err)
	}
	if err = page.Locator("#view-events [data-action=new-event]").Click(); err != nil {
		t.Fatal(err)
	}
	if err = page.GetByLabel("Idempotency key").Fill(name); err != nil {
		t.Fatal(err)
	}
	if err = page.Locator("#form").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Submit event"}).Click(); err != nil {
		t.Fatal(err)
	}
	if err = page.GetByText("Event accepted and queued").WaitFor(); err != nil {
		t.Fatal(err)
	}
	if err = page.Locator("[data-view=deliveries]").First().Click(); err != nil {
		t.Fatal(err)
	}
	if err = page.GetByText("No attempts yet").WaitFor(); err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll("../../docs/screenshots", 0755); err != nil {
		t.Fatal(err)
	}
	if _, err = page.Screenshot(playwright.PageScreenshotOptions{Path: playwright.String("../../docs/screenshots/gorelay-dashboard.png"), FullPage: playwright.Bool(true)}); err != nil {
		t.Fatal(err)
	}
	var endpoints []store.Endpoint
	if endpoints, err = db.ListEndpoints(ctx, tenant); err != nil || len(endpoints) != 1 {
		t.Fatalf("seeded endpoint not persisted: count=%d err=%v", len(endpoints), err)
	}
	var events []map[string]any
	if events, err = db.ListEvents(ctx, tenant, 100); err != nil || len(events) != 1 {
		t.Fatalf("seeded event not persisted: count=%d err=%v", len(events), err)
	}
	var deliveries []store.DashboardDelivery
	if deliveries, err = db.ListDeliveries(ctx, tenant, "", 100); err != nil || len(deliveries) != 1 {
		t.Fatalf("seeded delivery not persisted: count=%d err=%v", len(deliveries), err)
	}
	for _, d := range deliveries {
		if d.State != "pending" && d.State != "running" && d.State != "retrying" && d.State != "dead" && d.State != "succeeded" {
			t.Fatalf("unexpected delivery state %q", d.State)
		}
	}
}
