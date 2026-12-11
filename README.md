# GoRelay

Self-hosted webhook delivery platform concept, built with Go. **Current status: early local prototype, not a production-ready service.**

> Delivery model target: **at-least-once**. A receiver may see duplicates if GoRelay crashes after remote acceptance but before recording success. Receivers must deduplicate by stable delivery ID. Exactly-once delivery is not promised.

## Current implementation
- Go HTTP process binds to `127.0.0.1:8080` by default (`GORELAY_ADDR` overrides).
- `/healthz` responds 204. `/readyz` responds 503 until database-backed readiness exists.
- HMAC-SHA256 timestamp/body signing and constant-time signature verification utility, with stale timestamp rejection.
- Static responsive UI prototype: `web/prototype.html`; it is not connected to a backend and contains no real operational data.

Not implemented yet: tenants/API keys, endpoint/event API, PostgreSQL persistence, worker/retries/replay, SSRF protection, production dashboard, Compose, OpenAPI, CI, Playwright E2E. See `TASK.md`, `SECURITY.md`.

## Run
Go 1.27.5 is pinned via `go.mod`.

```sh
go test ./...
go run .
curl -i http://127.0.0.1:8080/healthz
```

Prototype preview: open `web/prototype.html` directly in a browser. No credentials or environment secrets are required.

## Signature format
The utility signs `timestamp + "." + raw JSON body` using HMAC-SHA256 and represents it as `sha256=<lowercase hex>`. The verifier uses constant-time comparison and a caller-provided timestamp tolerance. This utility is not an implemented webhook delivery feature.

## Docs
- [Product requirements](PRD.md)
- [UI/UX brief](docs/UI-UX.md)
- [Technology decisions](TECHSTACK.md)
- [Security status](SECURITY.md)
- [Style guide](STYLEGUIDE.md)
- [Task and verification ledger](TASK.md)

## License
No license file yet; reuse and redistribution are not yet granted. Add a license before inviting external contributions.
