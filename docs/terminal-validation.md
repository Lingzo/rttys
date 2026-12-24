# Terminal and file-transfer validation

## Recorded run

- Date: 2026-12-24 (+08:00).
- Host: SSH target `wlabpc`, Ubuntu 24.04, Linux `6.14.0-36-generic`, amd64.
- Native host processes: the test server and Google Chrome `141.0.7390.107`.
- Device client: a disposable Ubuntu 22.04 container using the host's real Linux
  PTYs, `/usr/bin/login`, PAM and Bash, logging in as a non-root test user.
- Server/UI commit: `5eab234`.
- Client commit: `5eab234` for the main matrix; `51f57e2` for the additional
  zero-byte progress fix and its upload/download retest.

**Scope limitation:** this is physical-host browser/server validation with an
isolated container device client, not validation of the host's own PAM/login
configuration. The SSH account has no passwordless sudo, and a direct host
`login -f` probe was rejected for lacking effective root. Updating or restarting
its existing system `rtty` service was not attempted. Native-host PAM/login
verification still requires administrator authorization.

## Isolation and safety

The test used a separate directory, SQLite database, certificate, device token,
and browser profile. Web, device TLS and Chrome debugging listeners used
loopback addresses; the server's unused HTTP proxy used its default auto port.
The device connection verified the generated server certificate with `cacert`;
`insecure` was not enabled. The registered test device reported `tls: true`.

The container reused the cached `ros:humble` image (Ubuntu 22.04), with its own
PID namespace and only the test directory/binary mounted from the host,
read-only. It was not privileged. `SYS_PTRACE` was added inside the container
because the client reads the test helper's `/proc/<pid>/cwd` across user IDs;
the default Docker capabilities denied this operation. Host terminfo files and
host PAM configuration were never changed.

Chrome ran headlessly in a dedicated test profile with `--no-sandbox`, against
the local test application. This run does not validate browser sandbox hardening,
public reverse proxies, public-IP certificate SANs, or production authentication.

## Results

| Case | Verification | Result |
| --- | --- | --- |
| Login and inherited `TERM=linux` | Actual login user was `rttyqa`; the new session selected `xterm-256color`, not `linux` | Pass |
| Terminal capabilities | `tput colors` returned 256; `stty size` returned nonzero dimensions after resizing | Pass |
| Interactive application | `top` rendered and exited back to the shell with `q` | Pass |
| Terminal type fallbacks | Remove only container entries, open new sessions: `xterm-256color` → `xterm` → `vt100` → `dumb` | Pass |
| Terminfo restored | Restore container entries; a new session returned to `xterm-256color` without restarting the client | Pass |
| Context menu | Dark computed background `rgb(23, 26, 38)`; remained inside a 1000×420 viewport | Pass |
| Menu keyboard handling | End focused and revealed Close, with menu scrollTop 99; Esc restored terminal input focus | Pass |
| Normal upload | 256 KiB browser-selected file matched device SHA-256 | Pass |
| Busy transfer | 64 MiB upload completed with matching SHA-256; upload/download menu actions were disabled while active | Pass |
| Download | Browser download of the uploaded file matched its source SHA-256 | Pass |
| Real file-read failure | After selection, remove source read permission; Chrome displayed Failed to read file, cleared progress, and the device removed the partial file | Pass |
| Recovery after read failure | Restore read permission and upload again; SHA-256 matched | Pass |
| Disconnect during selection | Stop only the test client; transfer dialog, progress and drag overlay disappeared | Pass |
| Reconnect | Restart only the test container; the next upload dialog had no stale file preselection | Pass |
| Drop inside upload dialog | Real Chrome file drag/drop selected and uploaded the file; SHA-256 matched and no dashed overlay remained | Pass |
| Drop onto terminal | File was preselected in the upload dialog; Cancel cleared the overlay and transfer UI | Pass |
| Empty upload/download | Both resulting files were zero bytes; terminal progress displayed `100%`, not `100%%`, after the client fix | Pass |

The successful browser runs recorded no uncaught JavaScript exceptions.

### File-integrity evidence

| File | Size | SHA-256 |
| --- | ---: | --- |
| `payload.bin` (upload and download) | 262144 | `a505f5a7996e4f51f4e2293e53c26b3c81b771391ec1c4674c43a21efb2b4bdc` |
| `busy.bin` | 67108864 | `5935aab02985b6e5dfa40493f44964c533a479b91d9b847c64d1e96b8b23aa26` |
| Empty file | 0 | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` |

## Issue found during testing

The zero-byte control-message paths used `fmt.Println("100%% ...")`. Unlike
`Printf`, `Println` does not interpret percent escapes, so the terminal displayed
an extra percent sign. Commit `51f57e2` corrects both paths and adds a regression
test for each. Real browser empty-file upload and download were then repeated
successfully with the updated client. The main transfer contents were not affected.

## Repeating the checks

1. Run the self-contained suite after building UI assets:

   ```sh
   npm --prefix server/ui test
   make ui
   go test -race ./server/... -skip '^TestRttysStress$'
   go test -race ./client/...
   go vet ./server/... ./client/...
   ```

2. Build server and client from the intended commits and record their build IDs.
   Use separate test listeners/database/certificates and a disposable device;
   do not replace an existing system service merely to run this matrix.
3. Use an actual browser against the rebuilt UI. Wait for loading masks and
   dialog transitions to finish before pointer actions. Verify file hashes on
   both sides, not just the frontend success message.
4. For the busy-state check, throttle the browser connection and upload a large
   file. Avoid streaming every large WebSocket payload through a remote CDP/SSH
   capture, which can saturate the debugging link and cause harness timeouts.
5. Change terminfo only in the disposable client filesystem, restoring it in a
   cleanup handler. Do not alter the host's shared terminal descriptions.
6. For read failure, select a user-owned test file, remove its read permission,
   submit it, verify cancellation/partial-file cleanup, and restore permission.
7. For disconnect, stop only the disposable client. Verify dialog cleanup and
   stale-selection behavior after it reconnects.
8. Stop and remove only resources created for the test. Check database integrity
   after shutdown and confirm existing services remained unchanged.

The automated checks passed: 42 frontend tests, UI build, server/client race
suites and vet. The external-device stress test `TestRttysStress` was not run.
Windows cross-compilation is not Windows runtime validation.

## Cleanup and artifacts

The test container was removed, the native test server/Chrome processes were
stopped, and the tested ports were confirmed closed. SQLite
`PRAGMA integrity_check` returned `ok`. The existing host `rtty` service remained
`active` with the same PID, `414271`, before and after the run.

Run-specific screenshots, JSON results, logs and automation scripts are retained
locally under `dist/qa/wlabpc-5eab234/` (ignored, not committed). The stopped test
binaries and private logs/configuration remain under
`/tmp/rttys-5eab234-qa.5FY2lV` on `wlabpc`; there is no running QA service.
Do not commit test credentials, browser profiles, databases, binaries or generated
UI assets.
