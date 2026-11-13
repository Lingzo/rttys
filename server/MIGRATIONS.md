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
