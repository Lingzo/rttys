/* SPDX-License-Identifier: MIT */

package main

// migrateDeviceIdentity preserves legacy notes under the device's last known
// group (or the ungrouped namespace if no history exists). Historical collisions
// overwritten by older releases cannot be reconstructed.
func (d *Database) migrateDeviceIdentity() error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var version int
	if err = tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version >= 1 {
		return tx.Commit()
	}

	_, err = tx.Exec(`
		CREATE TABLE device_notes_v2 (
			group_name TEXT NOT NULL DEFAULT '',
			devid      TEXT NOT NULL,
			note       TEXT NOT NULL DEFAULT '',
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY(group_name, devid)
		);
		INSERT INTO device_notes_v2 (group_name, devid, note, updated_at)
		SELECT COALESCE(h.group_name, ''), n.devid, n.note, n.updated_at
		FROM device_notes n LEFT JOIN device_history h ON n.devid = h.devid;

		CREATE TABLE device_history_v2 (
			devid       TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			group_name  TEXT NOT NULL DEFAULT '',
			last_online DATETIME,
			first_seen  DATETIME DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY(group_name, devid)
		);
		INSERT INTO device_history_v2 (devid, description, group_name, last_online, first_seen)
		SELECT devid, description, group_name, last_online, first_seen FROM device_history;

		DROP TABLE device_notes;
		DROP TABLE device_history;
		ALTER TABLE device_notes_v2 RENAME TO device_notes;
		ALTER TABLE device_history_v2 RENAME TO device_history;
		ALTER TABLE audit_logs ADD COLUMN group_name TEXT NOT NULL DEFAULT '';
		PRAGMA user_version = 1;
	`)
	if err != nil {
		return err
	}
	return tx.Commit()
}
