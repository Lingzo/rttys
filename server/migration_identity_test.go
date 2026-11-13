package main

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestLegacyMigrationAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`
 CREATE TABLE device_notes(devid TEXT PRIMARY KEY,note TEXT NOT NULL DEFAULT '',updated_at DATETIME DEFAULT CURRENT_TIMESTAMP);
 CREATE TABLE device_history(devid TEXT PRIMARY KEY,description TEXT NOT NULL DEFAULT '',group_name TEXT NOT NULL DEFAULT '',last_online DATETIME,first_seen DATETIME DEFAULT CURRENT_TIMESTAMP);
 INSERT INTO device_history VALUES('same','legacy','a','2026-01-01','2025-01-01');
 INSERT INTO device_notes(devid,note) VALUES('same','preserved'),('orphan','ungrouped');
 `)
	old.Close()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		d, err := InitDB(path)
		if err != nil {
			t.Fatal(err)
		}
		wantB := ""
		if i > 0 {
			wantB = "independent"
		}
		if d.GetDeviceNote("a", "same") != "preserved" || d.GetDeviceNote("b", "same") != wantB || d.GetDeviceNote("", "orphan") != "ungrouped" {
			t.Fatal("legacy notes lost or leaked")
		}
		d.RecordDeviceOnline("same", "new", "b")
		if err := d.SetDeviceNote("b", "same", "independent"); err != nil {
			t.Fatal(err)
		}
		history, err := d.GetDeviceHistory("")
		if err != nil {
			t.Fatal(err)
		}
		if len(history) != 2 {
			t.Fatalf("history=%+v", history)
		}
		d.Close()
	}
}

func TestIdentityBackupRoundTrip(t *testing.T) {
	d := newTestDatabase(t)
	for _, g := range []string{"", "a", "b"} {
		d.RecordDeviceOnline("same", g, g)
		if err := d.SetDeviceNote(g, "same", "note-"+g); err != nil {
			t.Fatal(err)
		}
	}
	notes, err := d.GetAllDeviceNotes()
	if err != nil {
		t.Fatal(err)
	}
	history, err := d.GetDeviceHistory("")
	if err != nil {
		t.Fatal(err)
	}
	target := newTestDatabase(t)
	if err := target.RestoreBackup(&BackupData{FormatVersion: 2, DeviceNotes: notes, DeviceHistory: history}); err != nil {
		t.Fatal(err)
	}
	for _, g := range []string{"", "a", "b"} {
		if target.GetDeviceNote(g, "same") != "note-"+g {
			t.Fatalf("wrong note for %q", g)
		}
	}
}
