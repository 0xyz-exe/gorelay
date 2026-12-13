# Security policy and current status

## Reporting
Do not file public issues for exploitable vulnerabilities. Contact the maintainer privately through GitHub's security advisory mechanism. No response-time guarantee is made while this project is pre-release.

## Implemented controls in current increment
- API keys stored as SHA-256 hashes; bearer authentication derives tenant scope server-side. Dashboard API credentials remain in page memory only.
- Endpoint signing secrets encrypted at rest with AES-256-GCM using an externally configured 32-byte key. No fallback key.
- Strict JSON decoding, 1 MiB body cap, idempotency key, tenant-scoped event/endpoint/delivery queries, transactionally persisted pending deliveries.
- Endpoint registration requires HTTPS and rejects private/loopback/link-local DNS answers. Worker resolves again at dial time and pins the connection to a validated public IP.
- Health and database readiness endpoints; generic errors avoid exposing database details.
- Embedded dashboard escapes API values before rendering and does not persist API key or signing secrets.

## Implemented delivery controls in this increment
- Durable claims use `FOR UPDATE SKIP LOCKED`, attempt rows, leases, expiry recovery, and lease-token fenced completion.
- Outbound delivery re-resolves DNS at dial time, rejects non-public answers, and dials the validated IP while preserving the URL hostname for TLS. Redirects are disabled; response reads are capped.
- HMAC-SHA256 headers sign timestamp plus exact payload; success is only HTTP 2xx. Retryable transport errors, 408, 425, 429, and 5xx retry; bounded attempts then dead-letter.
- Replay is tenant-scoped, allowed only for dead deliveries, links a new delivery to its source, and writes an actor audit row.

## Not implemented; do not deploy
No network egress firewall enforcement, rate limiting, CORS policy, dashboard, or operational metrics. DNS checks do not eliminate routing-level attacks or proxy/environment misconfiguration; use egress controls. PostgreSQL worker migrations and transaction behavior are not live-verified in the current environment. `/readyz` is database-dependent.

## Required controls before production
- Store only API-key hashes; tenant-scope every query and enforce authorization server-side.
- Encrypt signing secrets with externally supplied key-management material; support rotation, never log secrets.
- Validate outbound targets and DNS on every connection; reject non-global IPs, pin resolved IP, prohibit redirects, bound response bytes and concurrency, and add network egress firewall.
- Use parameterized SQL, transactionally enqueue, lease/fence concurrent work, cap retry/replay, sanitize attempt errors, and avoid payload logging.
- Apply request limits, rate limits, explicit CORS, TLS at trusted ingress, structured redacted logs, dependency/security scanning, and secret-free CI.
- Test cross-tenant denial, SSRF rebinding/redirect cases, stale lease fencing, replay authorization, sanitization, overload, and recovery against real PostgreSQL.

## Disclosure
Report exact version/commit, reproduction steps, impact, and safe remediation details. Avoid including real signing keys, API keys, customer payloads, or personal information.
