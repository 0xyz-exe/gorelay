# GoRelay delivery ledger

Last updated: durable delivery worker increment.

| Workstream | Status | Evidence / gap |
|---|---|---|
| Repository | READY TO PUBLISH, NOT PUBLISHED | Existing `main` base `9363e71`; `origin` is public `https://github.com/0xyz-exe/gorelay`; no remote branch. Local release changes staged for review; no force push. |
| PostgreSQL schema/repository | IMPLEMENTED, CI VERIFICATION PENDING | Embedded migrations and pgx repository for tenants, keys, endpoints, events, deliveries, attempts, leases and replay audit. Workflow provides disposable PostgreSQL 17, runs migrations through tests, and runs real integrations; no local DB available. |
| Auth/API | IMPLEMENTED, LOCAL UNIT TESTED | Tenant-derived bearer auth, endpoint/event APIs, tenant-scoped lists, durable transaction enqueue, idempotency, replay. API integration awaits CI run. |
| Delivery worker | IMPLEMENTED, LOCAL UNIT TESTED | `SKIP LOCKED`, expired-lease recovery, attempts, token fencing, jitter retries, dead-letter and replay. DB concurrency/persistence awaits PostgreSQL CI. |
| Dashboard/E2E | E2E ADDED, RUN PENDING | Playwright Chromium test signs in via UI, creates endpoint/event, verifies PostgreSQL rows, captures `docs/screenshots/gorelay-dashboard.png`; requires CI's PostgreSQL service and browser. |
| CI | CONFIGURED, NOT YET RUN | PostgreSQL integration/E2E + formatting, dependency verification, vet/build; independent Ubuntu `go test -race`. Exact-head green CI pending publication. |
| Docker | PRESERVED, NOT RUN | Existing untracked `Dockerfile`, `docker-compose.yml`, `.env.example` reviewed and included unchanged; no Docker configuration modified. |
| Local checks | PASS (DB/E2E SKIPPED) | `go fmt ./...`; `go test -count=1 -v ./...` passes unit tests but skips PostgreSQL integration and E2E with absent DSN; `go vet ./...`; `go build ./...`; `go mod verify`; staged diff check. Local race test cannot run: CGO disabled. |
| Screenshot | PENDING | Generated only by successful live PostgreSQL-backed Playwright test; no image fabricated. |
| GitHub release | PENDING | Authenticated as `0xyz-exe`, repository exists public; commit/push and exact-SHA CI not yet done. |
