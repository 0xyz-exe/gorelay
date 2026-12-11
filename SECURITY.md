# Security policy and current status

## Reporting
Do not file public issues for exploitable vulnerabilities. Contact the maintainer privately through GitHub's security advisory mechanism. No response-time guarantee is made while this project is pre-release.

## Implemented in current prototype
- HMAC-SHA256 utility signs `unix_timestamp + "." + raw_body`; verification uses constant-time comparison and rejects malformed/stale timestamps (`main.go`, tests).
- HTTP server binds to loopback by default; request/read/write/header timeouts and header-size limit are set.
- Health endpoint does not expose configuration. No payload or credential logging.

## Not implemented; do not deploy
There is currently no tenant authentication, database, encryption/key management, delivery worker, endpoint registration, SSRF-safe dialer, rate limiting, CORS policy, UI/API product, or operational audit trail. `/readyz` intentionally reports unavailable. This code is an early local prototype, not a secure multi-tenant service.

## Required controls before production
- Store only API-key hashes; tenant-scope every query and enforce authorization server-side.
- Encrypt signing secrets with externally supplied key-management material; support rotation, never log secrets.
- Validate outbound targets and DNS on every connection; reject non-global IPs, pin resolved IP, prohibit redirects, bound response bytes and concurrency, and add network egress firewall.
- Use parameterized SQL, transactionally enqueue, lease/fence concurrent work, cap retry/replay, sanitize attempt errors, and avoid payload logging.
- Apply request limits, rate limits, explicit CORS, TLS at trusted ingress, structured redacted logs, dependency/security scanning, and secret-free CI.
- Test cross-tenant denial, SSRF rebinding/redirect cases, stale lease fencing, replay authorization, sanitization, overload, and recovery against real PostgreSQL.

## Disclosure
Report exact version/commit, reproduction steps, impact, and safe remediation details. Avoid including real signing keys, API keys, customer payloads, or personal information.
