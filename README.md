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
built UI. The optional, standalone Debian packaging script requires `fpm`;
standard releases do not contain Debian packages.

### Release bundles

Run `make release` to build three archives in `dist/release/v<version>/`:
Linux amd64, Linux arm64, and Windows amd64. Choose the archive for the
**server** platform. Each includes the corresponding `rttys` binary and
configuration, a systemd service example on Linux, and the same three device
binaries under `clients/`. `SHA256SUMS` covers the archives.

Extract the whole archive and start `rttys` from the extracted directory so the
default `client-bin-dir: clients` finds the installers. When starting from a
different working directory (including a systemd deployment), set
`client-bin-dir` to the absolute path of the extracted `clients/` directory.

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

## Device terminal type

No browser setting, client configuration, or command-line option is needed.
The browser uses xterm.js. On Unix, the client automatically sets `TERM` for
new login sessions using the first installed shared terminfo description from
`xterm-256color`, `xterm`, and `vt100`, in that order. It does not inherit the
service's `TERM` or use its private terminfo environment or home directory,
which may not be available to the login user. Standard directory-based
terminfo installations are detected in `/etc/terminfo`, `/lib/terminfo`,
`/usr/share/terminfo`, `/usr/share/lib/terminfo`, and `/usr/lib/terminfo`.
Windows continues to use ConPTY without this selection.

If none of these descriptions is found, the client logs a warning and uses
`dumb` with limited functionality. Install the device's terminfo package in a
shared directory and open a new terminal session; no configuration change or
client restart is needed. Private-only or non-directory terminfo databases are
not auto-detected. PAM or shell startup files can still override `TERM`; check
`echo "$TERM"` and, when available, `infocmp "$TERM"` inside the actual login
session when diagnosing terminal warnings.

## Terminal file transfers

Upload and download actions are disabled while a transfer is active. Disconnecting
closes transfer dialogs and clears pending file selections; select the file again
after reconnecting. A local file-read failure cancels the device transfer and
clears the progress indicator with an error message. Transfers are not retried
automatically. See the [terminal validation report](docs/terminal-validation.md)
for physical-host QA results, reproduction steps, and the host-PAM test limitation.

## Command execution and history

After the server accepts a command, closing or reloading the browser does not
stop it. Commands still queued in the browser are not submitted. Open **Command
history** again to recover recent results; the server keeps them in memory for
one hour after completion, or until it restarts. Results already synced to the
current tab are also cached there.

The server waits up to 40 seconds for an asynchronous device reply. This does
not increase the device's 30-second execution limit. A missing or unknown result
does not mean the command did not run; commands are never automatically resent.
No device upgrade is needed, and the synchronous command API is unchanged. See
[async command API and rollout notes](server/MIGRATIONS.md#asynchronous-command-results).

## Login and proxy lifetime

An open management tab checks `/alive` every minute to renew the 30-minute
login idle timeout, including in the background. It also checks when the tab
becomes visible, gains focus, or reconnects to the network. Expired sessions
return to the login page automatically. Browser sleep or background-tab freezing
can still interrupt keepalive; closing all management tabs stops those checks.

Authenticated HTTP proxies follow the associated login lifetime instead of
expiring independently after 15 minutes. Traffic in either direction also renews
the login. Once management keepalive and proxy traffic stop, the login can expire
normally. Logout and permission revocation still cancel associated proxies.
Loopback proxies created with `local-auth: false` retain a separate 15-minute
idle timeout because they have no login session. Same-origin `Host`, `Origin`,
and `Referer` headers are rewritten to the target device address for each plain
HTTP request (while preserving WebSocket upgrades). Use a fixed
`addr-http-proxy` (for example `:5914`) when configuring firewalls or reverse
proxies. This does not change the device client's 30-second idle timeout for
individual HTTP tunnel connections or add support for multiple proxies in the
same browser cookie scope.

## Device TLS and one-click client install

When `sslcert` and `sslkey` are omitted and `ssl-auto` is enabled (default),
the server automatically generates and persists a 100-year self-signed ECDSA
certificate (`rttys-auto.crt` / `rttys-auto.key`) next to `db-path`. Add public
IPs or hostnames to `ssl-hosts` (comma-separated) so the certificate SANs cover
external addresses.

With `ssl-allow-plain: true` (default), the device port (`:5912`) accepts both
TLS (`0x16`) and legacy plaintext (`0x00`) connections on the same port for
zero-downtime migration. The online device list shows a lock icon next to each
device ID (green for TLS, grey for plaintext) so operators can verify migration
progress before setting `ssl-allow-plain: false`.

Place prebuilt client binaries (such as `rtty-linux-amd64` and
`rtty-linux-arm64`) in `client-bin-dir` (default `clients/`, populated
automatically under `dist/clients/` by `make client`). The server exposes:

- `GET /ca.crt`: public TLS certificate for device verification (never exposes private keys).
- `GET /downloads/rtty-<os>-<arch>`: client binary download endpoint.
- `GET /install.sh`: one-click Linux installer that downloads `rtty` and `/ca.crt`
  from the same server, writes `/etc/rtty/rtty.conf` with `ssl: true`, and
  configures a `systemd` service.

Administrators can copy ready-to-run install commands (pre-filled with server
URL, group, and token) directly from **User Management → Group Tokens**.

## Web terminal and file transfer

The browser terminal includes a compact dark toolbar for connection status,
one-click **Upload** (`rtty -R`) and **Download** (`rtty -S`), drag-and-drop
file upload, in-terminal search (`Ctrl+F`), font scaling, split panes, virtual
keyboard, and in-place reconnect.

During file transfers, a floating progress card shows transferred size and a
**Cancel** action. Aborted or interrupted uploads automatically remove
partially written files on the updated device client so retrying the same
filename succeeds immediately; aborted downloads discard in-flight chunks
instead of saving corrupt files. File transfer remains compatible with older
device clients without changing the wire protocol.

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
upgrades can be staged independently; client-side fixes (file transfer path
validation, partial-file cleanup on abort, bounded command output, syslog
fallback in minimal/container environments, and heartbeat/reconnect cleanup)
take effect after updating the device client.

## Automation

GitHub Actions workflows in `.github/workflows/` (`build.yml` and `release.yml`)
use the root `Makefile` and monorepo layout. A version tag triggers the release
workflow, which builds and uploads the three bundles and their checksums to a
draft GitHub release.
