# Technology decisions

- Go 1.27.5 (`go 1.27.0`, `toolchain go1.27.5`): official stable release observed from go.dev metadata and downloaded to scoped scratch; archive SHA-256 verified. Not installed globally.
- PostgreSQL 17: durable tenant/event/delivery/attempt schema and source of truth. Migration exists; live migration/integration verification pending.
- `github.com/jackc/pgx/v5`: PostgreSQL driver and connection pool.
- Standard library HTTP server and HMAC for initial slice. No framework or Redis.
- Dashboard: embedded responsive HTML/CSS/JS served by the Go API; no UI dependencies. Browser-driven behavior/E2E remains pending.
- Docker Compose remains local packaging configuration. GitHub Actions runs Go checks and PostgreSQL integration against an ephemeral PostgreSQL 17 service.

Stack reflects the target architecture in `PRD.md`, not all implemented capabilities. Reassess dependency/toolchain versions at implementation time and pin exact reproducible versions.