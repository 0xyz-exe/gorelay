# Style guide

- Go: `gofmt`; standard library first; small packages and explicit errors. Run `go test ./...`, `go vet ./...`, `go build ./...`.
- API: version under `/v1`; JSON request/response; stable machine-readable error codes; bounded input/pagination; never reveal cross-tenant object existence.
- Security: no secret literals or payload logging; safe errors; all tenant access scoped in persistence; outbound HTTP never follows redirects and must use SSRF-safe transport.
- UI: graphite/indigo, mint success, amber retry, red failure; status never conveyed by color alone; semantic, keyboard-accessible forms/tables; responsive layout.
- Docs distinguish implemented, tested, planned, and unverified. Delivery promise is at-least-once only.
