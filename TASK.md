# GoRelay delivery ledger

Last checked: 2026-12-11 (local initial increment)

| Workstream | Status | Evidence / gap |
|---|---|---|
| Repo identity | BLOCKED | Local project initialized at `main`; GitHub `0xyz-exe/gorelay` returned 404 (not found or inaccessible). |
| Go runtime | PASS | Scoped official Go 1.27.5 archive checksum verified; no global install. |
| PRD, UI brief, prototype | PASS | `PRD.md`, `docs/UI-UX.md`, `web/prototype.html`; prototype opened in preview. |
| HTTP/signature seed | PARTIAL | `main.go`; HMAC test and `/healthz` unit test. `/readyz` deliberately unavailable without DB. |
| Durable multi-tenant product | NOT DONE | PostgreSQL, auth/tenant API, endpoint delivery, SSRF-safe networking, retry/leases, dashboard integration not implemented. |
| Security audit | PARTIAL | Current status and required controls documented in `SECURITY.md`; full controls absent. |
| CI, Compose, E2E | NOT DONE | Docker CLI exists; daemon unavailable. Playwright E2E not run. |
| Git commit/publish/screenshots | BLOCKED | No repository found remotely; no commit or push. No app screenshot captured; UI prototype is not a running app. |
| Hermes skill | NOT DONE | Add reusable project skill after a reusable verified workflow exists. |

Checks actually run: `go mod tidy`, `go fmt ./...`, `go test ./...`, `go vet ./...`, `go build ./...` — all exited 0 on Go 1.27.5. Local HTTP smoke: `/healthz` returned 204; `/readyz` returned expected 503 `database not configured`. `git diff --check` passed. `go test -race ./...` was attempted but unavailable because CGO is disabled and no supported C compiler was verified. Docker daemon is unavailable; Playwright and Edge executable were not found. Tests cover HMAC valid/tampered/stale cases and health handler only. This is not completion of the supplied product brief.
