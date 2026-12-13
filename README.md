# GoRelay

Self-hosted, PostgreSQL-backed webhook API under active development. **Not production-ready.**

> Delivery target is **at-least-once**. Receiver duplicates remain possible after remote acceptance followed by process failure. Deduplicate using delivery ID. Exactly-once delivery is not claimed.

![GoRelay dashboard](docs/screenshots/gorelay-dashboard.png)

## Implemented
- Tenant bootstrap stores API-key hashes; `Authorization: Bearer <API_KEY>` authenticates `/v1` routes.
- `POST /v1/endpoints` registers an HTTPS destination using a caller-supplied signing secret; secret is encrypted at rest with AES-256-GCM and never returned. `GET /v1/endpoints`, `GET /v1/events`, and `GET /v1/deliveries` list only the authenticated tenant’s data.
- `GET /` serves a responsive dashboard. User-entered API keys are kept only in tab memory; dashboard queries are tenant-authenticated. It lists endpoints/events/deliveries/attempt summaries, creates endpoints/events, filters statuses, and requests manual replay.
- `POST /v1/events` requires `Idempotency-Key`; event and pending deliveries insert in one transaction. Same key/same JSON returns existing tracked delivery; different payload conflicts. Acceptance means persisted/queued only—not delivered.
- PostgreSQL migration creates tenants, keys, endpoints, events, deliveries, attempts. `/readyz` checks DB.
- Endpoint registration requires HTTPS; outbound worker resolves again at dial time, rejects non-public answers, and dials a validated IP. Redirects are disabled. This does not replace network egress controls.

## Local PostgreSQL
Requires Go 1.27.5 and Docker Compose. Copy `.env.example` to `.env`; set a unique local `POSTGRES_PASSWORD`, matching `DATABASE_URL`, a 32-byte hex `GORELAY_ENCRYPTION_KEY`, and a high-entropy `GORELAY_BOOTSTRAP_API_KEY` (at least 32 characters). Do not commit `.env`.

```sh
# Set POSTGRES_PASSWORD, matching DATABASE_URL, GORELAY_ENCRYPTION_KEY,
# and GORELAY_BOOTSTRAP_API_KEY in the local .env first.
docker compose up --build -d
```

Compose starts PostgreSQL, applies migrations, bootstraps the configured tenant/key (idempotently), then starts the API. To use `go run .` directly, export `DATABASE_URL` and `GORELAY_ENCRYPTION_KEY`; set both bootstrap variables on first run.

Test endpoint/event creation with the configured bearer key:

```sh
curl -X POST http://127.0.0.1:8080/v1/endpoints -H "Authorization: Bearer $GORELAY_BOOTSTRAP_API_KEY" -H 'Content-Type: application/json' -d '{"url":"https://hooks.example.com/events"}'
curl -X POST http://127.0.0.1:8080/v1/events -H "Authorization: Bearer $GORELAY_BOOTSTRAP_API_KEY" -H 'Idempotency-Key: evt-001' -H 'Content-Type: application/json' -d '{"type":"invoice.paid"}'
```

Integration tests require an isolated disposable PostgreSQL database: set `GORELAY_TEST_DATABASE_URL`, then run `go test ./...`. The integration tests skip when it is unset.

## Worker and delivery semantics
A PostgreSQL-backed worker claims deliveries with leases, writes attempts, signs outbound requests, retries retryable errors with jittered backoff, dead-letters exhausted work, and supports tenant-authenticated replay via `POST /v1/deliveries/{id}/replay`. Replay creates a linked delivery; original history is retained. Delivery is at-least-once: crashes after receiver acceptance but before acknowledgement can produce duplicates.

## Limitations and verification
Dashboard browser E2E and PostgreSQL integration tests run in GitHub Actions against a disposable PostgreSQL 17 service; local execution skips database-backed tests without `GORELAY_TEST_DATABASE_URL`. OpenAPI, rate limiting, and API-key rotation/revocation remain out of scope for this initial self-hosted release and must be added before exposing a multi-tenant service publicly. Docker Compose is documented but has not been smoke-tested. This project is not production-ready. See `TASK.md` and `SECURITY.md`.

## Docs
- [Product requirements](PRD.md) · [UI/UX brief](docs/UI-UX.md) · [Stack](TECHSTACK.md) · [Security](SECURITY.md) · [Style guide](STYLEGUIDE.md) · [Task ledger](TASK.md)

## License
Released under the [MIT License](LICENSE).
