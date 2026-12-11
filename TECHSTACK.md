# Technology decisions

- Go 1.27.5 (`go 1.27.0`, `toolchain go1.27.5`): official stable release observed from go.dev metadata and downloaded to scoped scratch; archive SHA-256 verified. Not installed globally.
- PostgreSQL 17: intended durable queue and tenant store. Not yet implemented; use supported current minor in deployment when ready.
- `github.com/jackc/pgx/v5`: planned PostgreSQL driver; defer adoption until persistence slice.
- Standard library HTTP server and HMAC for initial slice. No framework or Redis.
- Dashboard: native HTML/CSS prototype, no UI dependencies. Production dashboard/API integration not implemented.
- Docker Compose and GitHub Actions are planned packaging/CI, not yet present.

Stack reflects the target architecture in `PRD.md`, not all implemented capabilities. Reassess dependency/toolchain versions at implementation time and pin exact reproducible versions.