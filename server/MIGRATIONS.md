# Upgrade notes: device identity and connection lifecycle

## Before upgrading

1. Stop the server and save a complete SQLite backup. If copying database files,
   include any WAL state or checkpoint it first; copying a live `.db` alone is
   not a reliable backup.
2. Deploy the new server and its rebuilt UI together. Startup migrates the
   database automatically; check startup logs before allowing access.
3. Verify grouped notes/history and sign in again as needed. Keep the backup
   until verification is complete.
4. For rollback, stop the new server and restore the pre-upgrade database with
   the old server/UI. Do not run the old binary against the migrated database.

## Device identity and backup compatibility

Device identity is now `(group, device ID)`, including notes, connection history,
command audit records, and backup data.

- Back up the SQLite database before upgrading. Startup migrates the tables in a
  transaction and records schema version 1 in `PRAGMA user_version`.
- Existing notes inherit the group from the corresponding historical device.
  Notes without history remain in the ungrouped namespace.
- Data already overwritten by same-ID devices in older releases cannot be
  reconstructed. Old audit records have no reliable group information and retain
  an empty group field.
- New JSON backups have `format_version: 2` and include each note's group. Legacy
  backups remain importable; their note groups are inferred from backup history.
- Note GET/PUT and history DELETE requests must include `?group=...` for grouped
  devices. Omitting it targets the ungrouped namespace, never every group.
- History GET without a `group` parameter returns all authorized groups;
  `?group=` explicitly selects ungrouped devices.

## Asynchronous command results

The rebuilt UI uses `POST /cmd/:devid/async?group=...` with a 32-digit hex
`X-Command-Submission` header. Accepted jobs return `202`; results can be
recovered using `GET /cmd-jobs` and `GET /cmd-jobs/:job`. Duplicate submission
IDs within the current account's cache are rejected, not redispatched.

Backend-accepted jobs do not depend on the browser request. Jobs still in the
browser's queue are not submitted when the page closes. The server waits up to
40 seconds for a reply after dispatch; the device's own execution timeout and
protocol are unchanged. Terminal jobs expire after one hour or on server
restart. The server keeps at most 256 jobs, including at most 32 active jobs,
and rejects new submissions while at capacity; command output is not written
to SQLite by the async path. Timeout or disconnect after dispatch does not
imply the command did not run. No commands are resent automatically.

Deploy the server and UI together. Existing `/cmd/:devid` clients continue to
work unchanged. Deployments using an external user-hook allowlist may need to
allow `/cmd/:devid/async` in addition to the old command path.

## Session behavior

User edits (including password/group changes) and deletion revoke that user's
login sessions and close their terminal/proxy connections. Successful backup
restoration revokes all currently tracked users' sessions, including the
operator's. User edits require signing in again. Expired or signed-out sessions
also close their connections. The configured loopback authentication bypass remains unchanged.

## Client compatibility

The binary wire protocol is unchanged. Existing clients can connect to the new
server, and the updated client can connect to the existing server; deployment
does not require a simultaneous upgrade.

Client reconnect attempts now have isolated transports and session state.
Deploy the updated client to receive heartbeat, terminal counter/ACK and HTTP
cleanup fixes; updating the server alone does not apply these client fixes.
The existing Unix and Windows terminal implementations are both maintained;
Windows cross-compilation checks do not imply Windows runtime testing.

## Terminal UI and Unix terminal detection

Deploy the server with its rebuilt UI for the dark, keyboard-accessible context
menu and file-transfer fixes. The UI now rejects new transfers while a transfer
is active or the connection is unavailable, clears pending selections/dialogs on
disconnect, and cancels a transfer when the browser cannot read the local file.
Cancellation and file-read callbacks are isolated from subsequent uploads. Users
must manually select files again after reconnecting; transfers are not retried.

Update the Unix device client separately to enable automatic terminal detection.
For each new login session it selects the first shared, installed description
from `xterm-256color`, `xterm`, and `vt100`. It does not inherit arbitrary service
`TERM` values or inspect the service account's private terminfo database. If none
is found, it warns and falls back to `dumb`. Install the device's terminfo package
in a standard shared directory and open a new session to restore capabilities.
There is no browser selector, CLI flag or YAML setting for the terminal type.
Windows retains its existing ConPTY behavior. The Unix client also fixes the
cosmetic `100%%` display for zero-byte file transfers; this does not change the
file contents or transfer protocol.

These changes add no wire-protocol messages or database migrations. Rebuild the
server after building UI assets, refresh open browser tabs, and restart upgraded
device clients. Existing terminal sessions retain their original environment;
open a new session to verify the selected `TERM`. The configuration administrator
should also check PAM/shell overrides if a new session reports a different type.
