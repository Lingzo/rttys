# Agent Guidance

## Repository layout

This is a Go workspace containing the device client and the rttys server:

- `client/`: module `rttys.local/client`; device connections, terminals,
  remote commands and HTTP/file tunnelling. Platform-specific implementations
  use `_unix.go` / `_windows.go` files and build tags.
- `server/`: module `github.com/zhaojh329/rttys/v5`; Gin API, device management,
  browser WebSockets, HTTP proxy, SQLite storage and embedded UI.
- `server/ui/`: Vue 3 Composition API (`<script setup>`), Vite, Element Plus,
  xterm.js and vue-i18n. Translations live in `src/i18n/`.
- `go.work`: joins both modules; run workspace commands from the repository root.
- `dist/`: ignored build output. Never commit binaries or generated UI assets.

See `README.md` for build/development commands and `server/MIGRATIONS.md` for
upgrade and API compatibility details.

## Build order

The server embeds all of `server/assets/` using `//go:embed assets` in
`server/embed.go`. Build the UI before the server; `server/assets/dist/` is
ignored by Git.

From the repository root:

```sh
make ui                       # npm install, build, move output to server/assets/dist/
make server                   # Rebuild UI, then server into dist/rttys
make client                   # Build device client into dist/rtty
make GOOS=linux GOARCH=arm64   # Build both
```

Module-local build scripts must be run from `client/` or `server/` respectively.
Both server build/packaging scripts require built UI assets. Debian packaging
requires `fpm`. Do not assume a Dockerfile exists in this checkout.

## Architecture

Server sources are mostly in one `main` package:

| File | Responsibility |
| --- | --- |
| `main.go`, `config.go` | CLI, YAML configuration; CLI overrides YAML |
| `server.go`, `device.go` | Groups, device listeners, registration and protocol |
| `api.go`, `access.go` | HTTP routes, authentication, permissions and session revocation |
| `user.go` | Browser terminal WebSocket connections |
| `shutdown.go`, `signal_*.go` | Connection/work tracking and signal-driven shutdown |
| `http.go` | Device HTTP proxy sessions |
| `command.go` | Remote command request/response handling |
| `database.go`, `migration_identity.go` | SQLite CRUD, backups and schema migration |
| `embed.go` | Static asset embedding |

Both modules have `proto/`, `utils/` and `log/` packages. Protocol changes must
consider both modules and existing devices. Default listeners: devices `:5912`,
web/API `:5913`; the HTTP proxy port is auto-assigned.

## Security and persistence invariants

- Device identity is `(group, device ID)`, not just ID. Keep notes, history,
  audit records, backup data and frontend selections group-qualified.
- Permission checks belong on operation endpoints, not only discovery APIs.
  An empty allowed-group list means no access; database errors must fail closed.
- User edits/deletion and backup restoration revoke affected login sessions and
  cancel existing terminal/proxy resources. Login and permission mutations are
  serialized by `APIServer.accessMu`; call `revokeUser` under that lock.
- Session cookie `sid` is HttpOnly and SameSite=Lax. HTTP authentication renews
  the 30-minute idle expiry. Logout/expiry cancels session resources.
- `local-auth: false` bypasses authentication for loopback requests. Preserve
  that explicit deployment behavior; watch out for local reverse proxies.
- The configured administrator username is `admin`; its password is synced at
  startup. The UI cannot edit/delete this built-in account.
- SQLite schema migration is transactional and tracked by `PRAGMA user_version`.
  Preserve old data and document irreversible changes and backup compatibility.
- Server shutdown stops admission and closes tracked listeners/connections,
  including hijacked WebSockets and half-open device sockets. Wait for admitted
  handlers before closing SQLite. Do not use `log.Fatal` in listener goroutines;
  propagate failures through `reportServiceError` so cleanup can run.
- Each client reconnect attempt owns a separate transport/session lifecycle.
  Late goroutines must never write to the next connection. Cleanup is idempotent;
  network I/O must not hold shared lifecycle locks.

## Conventions

- Go 1.25 or later; normal builds use `CGO_ENABLED=0` and pure-Go SQLite.
- Use `gofmt`, zerolog, and json-iterator (`jsoniter`) on the server, following
  nearby code. `command.go` and some tests use `encoding/json`.
- Build metadata names are `main.GitCommit` and `main.BuildTime`.
- Server version: `const RttysVersion` in `server/main.go`; client version:
  `const RttyVersion` in `client/main.go`. Do not bump versions without a release
  requirement; scripts extract these constants.
- Frontend ESLint conventions: 2 spaces, single quotes, no semicolons, no `var`,
  strict equality, no trailing spaces, no space before function parentheses.
- Vite compresses JS/CSS of at least 10 KB and deletes the uncompressed originals.
  Keep the server's gzip-serving behavior in mind.

## Verification

Build UI assets first on a clean checkout, then run from the root:

```sh
go test -race ./server/... -skip '^TestRttysStress$'
go test -race ./client/...
go vet ./server/... ./client/...
npm --prefix server/ui test
npm --prefix server/ui run build
```

Tests cover permissions/session revocation, group-qualified device storage,
legacy migration/backup round trips, commands, and client lifecycle/ACK cleanup.
Frontend tests use Node's test runner in `server/ui/tests/`. Shutdown integration
coverage includes registered and half-open devices, proxy sockets, WebSockets,
partial HTTP requests, listener startup failure, and database integrity.

Language preferences live in `server/ui/src/i18n/language.js`; initialize i18n
in composition mode and call `useI18n` only at the top level of component setup.
Language selectors are on login/home pages; keep Element Plus locale and page
metadata reactive to the global language.

`server/rttys_stress_test.go` is an external-device integration/stress test. It
starts a server and requires clients connected with `-f username`; do not run it
as part of the self-contained suite. Explicitly report when it is not run.

Existing CI workflows still refer to the old server-only root layout. They are
not evidence that this workspace's tests/builds run successfully in CI; use the
commands above and handle workflow migration as a separate task.
