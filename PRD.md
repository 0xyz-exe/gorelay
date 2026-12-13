# GoRelay — Product Requirements

## Overview
GoRelay is a self-hostable, multi-tenant webhook delivery platform. Teams register destinations, submit JSON events, inspect attempts, and replay dead-letter deliveries. Intended for engineering teams needing auditable outbound integrations without a managed service.

## Outcomes and non-goals
- Durable event acceptance and inspectable delivery lifecycle; honest at-least-once semantics.
- Secure tenant-scoped API and dashboard, locally runnable using Docker Compose.
- No exactly-once promise, inbound webhook ingestion, billing, managed hosting, or Redis dependency in v1.

## Roles and flows
Tenant operator creates an API key, registers a destination and signing secret, submits an event with an idempotency key, inspects attempts, fixes a destination, and replays a dead-letter delivery. Receiver validates timestamped HMAC and deduplicates by stable delivery ID. Operator rotates/revokes keys and endpoint secrets without exposing prior values again.

## Functional requirements
1. Versioned `/v1` API: create/list/update/disable endpoints; create/list/get events and deliveries; inspect attempts; manually replay eligible dead-letter delivery. OpenAPI document must reflect implemented routes.
2. Tenant identity from hashed API key only; enforce tenant predicate and authorization on every query and mutation. Show raw key only once.
3. Validate JSON, request limits, URL, pagination, identifiers, and idempotency. Return consistent non-sensitive errors.
4. Each delivery attempt POSTs original JSON with `X-GoRelay-Delivery`, `X-GoRelay-Timestamp`, `X-GoRelay-Signature` (`sha256=<hex>` over `timestamp + "." + raw body`). Constant-time verify; receivers reject stale timestamps and deduplicate delivery ID.
5. PostgreSQL is durable source of truth. Transactional enqueue prevents accepted event loss. Workers claim with `FOR UPDATE SKIP LOCKED`, leases, and fencing token. Expired leases recover. Bounded exponential backoff plus jitter and maximum attempts lead to dead-letter state. Replay reuses tracked delivery identity and records actor/replay event.
6. Record timestamp, HTTP status, duration, attempt number, sanitized error. Never persist response credentials or full payload in logs. Fixed timeout/response size; no redirects; SSRF controls on registration and every connection.
7. Dashboard: overview, endpoints, event/delivery detail and attempt history, filters, safe errors, confirmed replay. Responsive and keyboard accessible; secrets masked after creation.
8. Structured logs, basic metrics, graceful shutdown, `/healthz` and DB-backed `/readyz`; environment configuration, repeatable migrations, safe demo seed.

## Non-functional/security requirements
- Go 1.27.5, PostgreSQL 17; Linux/Windows/macOS dev, container deployment.
- Tenant isolation; TLS termination expected at trusted reverse proxy for deployment. Rate limits and bounded concurrency/resource use. No secrets in repo or logs.
- SSRF defense rejects non-global resolved addresses (including IPv4-mapped IPv6), pins validated IP for dial, disables redirects, revalidates DNS per delivery. Residual DNS/network topology risk documented; egress firewall recommended.
- At-least-once only: crash after remote acceptance before local acknowledgement may duplicate delivery; receivers must dedupe.

## Architecture
Single Go service: REST API + server-rendered/embedded dashboard + PostgreSQL-backed worker. PostgreSQL stores tenants/API-key hashes, endpoints/encrypted signing secrets, events, deliveries, attempts, replay audit. API event write + delivery enqueue in one DB transaction. Worker claims rows in short transactions; HTTP outside transaction; records result using lease fencing. No separate queue service.

## Data model (logical)
`tenants(id, name, created_at)`; `api_keys(id, tenant_id, key_hash, prefix, revoked_at, created_at)`; `endpoints(id, tenant_id, url, secret_ciphertext, enabled, created_at, updated_at)`; `events(id, tenant_id, idempotency_key, payload_json, created_at)` unique `(tenant_id,idempotency_key)`; `deliveries(id, tenant_id, event_id, endpoint_id, state, attempts, max_attempts, next_attempt_at, lease_until, lease_token, created_at)`; `attempts(id, delivery_id, number, started_at, finished_at, http_status, duration_ms, sanitized_error)`; `replay_audit(id, delivery_id, tenant_id, actor, created_at)`. Foreign keys and tenant-scoped indexes required. Secrets encrypted at rest via configured master key; no default key.

## Acceptance criteria
- A local compose stack migrates cleanly and reports health/readiness.
- Tenant-authenticated endpoint/event/delivery flow works; cross-tenant access denied.
- Worker safely retries, recovers expired leases, dead-letters, and records manual replay.
- Signature verification, SSRF defenses, request bounds, secret sanitization, and concurrency have regressions.
- Browser E2E covers create endpoint → submit event → inspect attempt → replay failed delivery.
- Build, gofmt, vet, unit/integration, race where supported, Docker smoke, Playwright E2E, docs/config and final diff checks report actual results.

## UI direction
Dark responsive operations console embedded in `internal/httpapi/dashboard.html`, served at `/` by the Go API. It authenticates using a user-entered API key held only in page memory and consumes tenant-scoped endpoint, event, delivery, attempt and replay APIs. `web/prototype.html` and `docs/UI-UX.md` remain design references. Dashboard and browser E2E verification are pending.
