# Agent Guidance for rttys

## Project Overview

rttys is the server component of [rtty](https://github.com/zhaojh329/rtty). It provides a web UI and API for remote terminal access to devices running the rtty client.

- **Backend**: Go (module `github.com/zhaojh329/rttys/v5`), Gin framework, single `main` package
- **Frontend**: Vue 3 + Vite in `ui/` subdirectory
- **Database**: SQLite via `modernc.org/sqlite` (pure Go, no CGO required)
- **Build artifact**: UI built into `assets/dist/`, then the entire `assets/` directory is embedded into the Go binary via `//go:embed assets` in `embed.go`

## Build Order (Critical)

The UI **must** be built before the Go binary. The `assets/dist/` directory is gitignored.

```bash
# Step 1: Build UI
cd ui && npm install && npm run build && mv dist ../assets

# Step 2: Build Go binary (fails if assets/dist is missing)
./build.sh <os> <arch>   # e.g., ./build.sh linux amd64
```

Both `build.sh` and `build-deb.sh` check for `assets/dist` and exit with error if missing.

## Key Commands

```bash
# UI development (proxies API routes to :5913)
cd ui && npm run dev

# UI production build
cd ui && npm run build

# Go build (requires assets/dist)
./build.sh linux amd64
./build.sh linux arm64
./build.sh windows amd64

# Ubuntu .deb package (requires fpm: gem install fpm)
./build-deb.sh amd64
./build-deb.sh arm64

# Docker build (handles UI + Go in multi-stage)
docker build -t rttys .

# Run stress test (requires rtty clients connected externally with "-f username")
go test -run TestRttysStress -timeout 10m
```

## Version

Version is `const RttysVersion` in `main.go`. Build scripts extract it with:
```sh
VERSION=$(grep 'const RttysVersion' main.go | cut -d'"' -f2 | sed 's/^v//')
```
Update this single constant when bumping version.

## Architecture

### Go Backend (flat structure — all in package `main`)

| File | Responsibility |
|---|---|
| `main.go` | CLI flags (urfave/cli/v3), entry point, config parsing |
| `server.go` | `RttyServer` — device group management, listener orchestration |
| `device.go` | Device TCP connections, registration, binary protocol handling |
| `user.go` | WebSocket connections from browser users to devices |
| `api.go` | Gin HTTP routes, auth (cookie sessions), user/device/audit APIs |
| `http.go` | HTTP proxy — tunnels HTTP through devices to remote web servers |
| `command.go` | Remote command execution on devices via REST API |
| `config.go` | YAML config file + CLI flag merging (CLI flags override YAML) |
| `database.go` | SQLite schema, migrations, user/device/audit CRUD |
| `embed.go` | `//go:embed assets` — embeds the entire `assets/` dir |

Sub-packages: `utils/` (TLV parsing, ID generation), `log/` (verbose logging helper).

### Listeners

- `:5912` — Device TCP listener (raw binary protocol, optional TLS/mTLS)
- `:5913` — User/web HTTP listener (Gin, serves SPA + REST API + WebSocket)
- Auto-assigned — HTTP proxy listener (for tunneling HTTP through devices)

### Frontend (Vue 3 SPA)

Routes: `/login`, `/` (home/device list), `/rtty/:devid` (terminal), `/admin` (user management), `/audit-log`, `/error/:err`

The Vite dev server proxies these backend routes to `:5913`:
`/groups`, `/devs`, `/signin`, `/signout`, `/alive`, `/users`, `/device-history`, `/counts`, `/dev/*`, `/cmd/*`, `/connect/*` (WebSocket), `/web/*`

### Embedded Static Files

`assets/dist/` — Vite build output (SPA). Served with gzip support for `.js`/`.css` files.
`assets/http-proxy-err.html` — Error page template for HTTP proxy errors. Uses `{{.}}` placeholder.

## CI Workflow

- `build.yml`: Compilation check on push to any branch (linux amd64/arm64, windows amd64). No lint, typecheck, or tests.
- `release.yml`: On `v*` tags — builds binaries + .deb packages + Docker images (DockerHub `zhaojh329/rttys` + GHCR). Release is created as **draft**.

## Go Conventions

- Go 1.25.0 (`go.mod`), `CGO_ENABLED=0` for all builds
- No vendoring, no linter in CI, no golangci-lint config
- Logging: `github.com/rs/zerolog` — use `log.Info()`, `log.Error()`, `log.Debug()` etc.
- JSON: `github.com/json-iterator/go` (aliased as `jsoniter`), not `encoding/json` (except `command.go`)
- Build with ldflags: `-X main.GitCommit=... -X main.BuildTime=...`

## Frontend Conventions

- Vue 3 Composition API with `<script setup>`
- Element Plus for UI components, xterm.js for terminal
- i18n via vue-i18n (translations in `ui/src/i18n/`)
- ESLint flat config (`ui/eslint.config.js`):
  - 2-space indent, single quotes, no semicolons, unix line endings
  - `eqeqeq`, `no-var`, `no-trailing-spaces`
  - `space-before-function-paren: never`
- Vite gzip compression plugin: files ≥10KB are gzipped, originals deleted from build output

## Testing

- Only one test file: `rttys_stress_test.go` — a stress/integration test, not a unit test
- Requires external rtty clients connected to `:5912` with `-f username` flag
- No unit test suite; CI only verifies compilation
- The stress test starts a full server internally and runs WebSocket + HTTP proxy tests against connected devices

## Gotchas

- **Dockerfile ldflags bug**: Uses lowercase `main.gitCommit`/`main.buildTime` instead of `main.GitCommit`/`main.BuildTime` — the values won't actually be set in Docker builds
- **Config merging**: YAML config file values are loaded first, then CLI flags override. Both use the same kebab-case names (e.g., `addr-dev`, `db-path`)
- **Auth bypass**: When `local-auth: false`, loopback requests skip authentication entirely
- **Admin user**: Username `admin` is hardcoded and synced from config password on every startup. Cannot be modified or deleted via the web UI
- **Session cookie**: Named `sid`, HttpOnly, SameSite=Lax. Session expires after 30 minutes of inactivity
