# rtty / rttys

Remote terminal access through a web browser. This repository contains both the
Go device client and the server with its Vue web UI.

## Layout

| Path | Contents |
| --- | --- |
| `client/` | Device client (`rttys.local/client`) |
| `server/` | Server, API, SQLite storage and embedded assets (`github.com/zhaojh329/rttys/v5`) |
| `server/ui/` | Vue 3 + Vite web UI |
| `go.work` | Go workspace joining the two modules |
| `dist/` | Local build output; not tracked by Git |

## Local packages and dependencies

`rttys.local/client` is the client module's local name, not a downloaded
third-party dependency. Its `proto`, `log` and `utils` packages are source
folders under `client/`; Go resolves them within the main module, even with
`GOWORK=off`. No upstream rtty-go module is required.

External Go dependencies remain version-pinned in each `go.mod`, with checksums
in `go.sum`. Keep checksum verification enabled and review dependency updates;
pinning prevents silent upgrades but does not prove a version is vulnerability-
free. Vendoring is not enabled.

## Build

Requires Go 1.25 or later, Node.js 20 or later, npm and make. Run from the repository root:

```sh
make                  # Build client, UI and server into dist/
make client           # Client only
make server           # UI and server
make ui               # Build UI into server/assets/dist/
make GOOS=linux GOARCH=arm64
```

The server embeds `server/assets/`, so build the UI before compiling the server.
The existing `client/build.sh` and `server/build.sh` scripts are also available;
run each from its respective module directory. Server packaging requires the
built UI; Debian packaging additionally requires `fpm`.

## Run and develop

Configuration examples: [`server/rttys.conf`](server/rttys.conf) and
[`client/rtty.conf`](client/rtty.conf). Use each binary's `--help` for CLI options.
The default device and web listeners are `:5912` and `:5913`.

```sh
# After building; start the server and device client in separate terminals.
./dist/rttys --conf server/rttys.conf
./dist/rtty --conf client/rtty.conf

# UI development, with API requests proxied to localhost:5913.
npm --prefix server/ui run dev
```

Configure a non-default administrator password before exposing the web listener.
Review `local-auth`: when disabled, loopback requests bypass authentication,
including requests arriving through a local reverse proxy.

## Shutdown and web language

Ctrl+C (SIGINT) and SIGTERM stop the server through its cleanup path: stop
accepting connections, close device/proxy/WebSocket sockets, wait for admitted
handlers to finish cleanup, then close SQLite. Wait for the log message
"Database closed; shutdown complete" before replacing files or copying the
database. If cleanup exceeds 10 seconds the server warns and continues waiting;
a second termination signal can force exit, bypassing that cleanup.

The login page and device list have a language selector in the upper-right
corner: **简体中文 / English**. Changes take effect immediately and are saved in
this browser's localStorage. Without a saved selection, Chinese browser language
variants default to simplified Chinese; other languages default to English.
Storage restrictions do not prevent switching in the current page.

After replacing a running binary, restart the server to load the new behavior
and embedded UI. Replacing dist/rttys alone does not update an existing process.

## Verify

Run from the repository root after building the UI:

```sh
go test -race ./server/... -skip '^TestRttysStress$'
go test -race ./client/...
go vet ./server/... ./client/...
npm --prefix server/ui test
npm --prefix server/ui run build
```

The excluded stress test starts a server and requires externally connected rtty
clients with `-f username`; it is not a self-contained unit test:

```sh
cd server
go test -run '^TestRttysStress$' -timeout 10m
```

Windows targets can be cross-compiled with `GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build ./server/... ./client/...`; successful compilation is not a Windows
runtime test.

## Upgrade and compatibility

See [`server/MIGRATIONS.md`](server/MIGRATIONS.md) before upgrading. It covers
SQLite migration, group-qualified device identities, JSON backup compatibility,
session revocation, and client rollout. Back up the database first.

The client/server wire protocol is unchanged by these fixes. Server and client
upgrades can be staged independently; client heartbeat/reconnect cleanup fixes
only take effect after updating the device client.

## Automation note

The existing workflows in `.github/workflows/` still use paths from the former
server-only layout, and release workflows reference a Dockerfile not present in
this checkout. Use the root Makefile and verification commands above; those
legacy workflows need a separate update before relying on automated releases.
