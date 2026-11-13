package main

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestHistoryGroupSelectionAndEmptyPermissions(t *testing.T) {
	d := newTestDatabase(t)
	d.RecordDeviceOnline("same", "ungrouped", "")
	d.RecordDeviceOnline("same", "grouped", "a")
	a := &APIServer{srv: &RttyServer{db: d}}
	for _, test := range []struct {
		url   string
		count int
	}{{"/device-history", 2}, {"/device-history?group=", 1}, {"/device-history?group=a", 1}} {
		c, w := commandTestContext(test.url)
		c.Set("session", &SessionInfo{Role: "admin"})
		a.handleDeviceHistory(c)
		var rows []DeviceHistory
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
			t.Fatal(err)
		}
		if len(rows) != test.count {
			t.Fatalf("%s: %+v", test.url, rows)
		}
		if test.url == "/device-history?group=" && rows[0].GroupName != "" {
			t.Fatal("ungrouped selection returned another group")
		}
	}
	u, err := d.CreateUser("no-groups", "password", "user", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, handler := range []func(*gin.Context){a.handleGroups, a.handleDeviceHistory} {
		c, w := commandTestContext("/device-history")
		c.Set("session", &SessionInfo{UserID: u.ID, Role: "user"})
		handler(c)
		if w.Code != 200 || strings.TrimSpace(w.Body.String()) != "[]" {
			t.Fatalf("empty permissions leaked data: %s", w.Body.String())
		}
	}
}

func TestDeviceIdentityIsolation(t *testing.T) {
	d := newTestDatabase(t)
	d.RecordDeviceOnline("same", "first", "a")
	d.RecordDeviceOnline("same", "second", "b")
	// Exercise the HTTP API as well as storage; both IDs are intentionally equal.
	a := &APIServer{srv: &RttyServer{db: d}}
	for _, group := range []string{"a", "b"} {
		c, w := commandTestContext("/dev/same/note?group=" + group)
		c.Request.Body = io.NopCloser(strings.NewReader(`{"note":"note-` + group + `"}`))
		c.Params[0].Value = "same"
		c.Set("session", &SessionInfo{Role: "admin"})
		a.handleSetDeviceNote(c)
		if w.Code != 200 {
			t.Fatalf("set note: %d", w.Code)
		}
	}
	for _, group := range []string{"a", "b"} {
		if got := d.GetDeviceNote(group, "same"); got != "note-"+group {
			t.Fatalf("group %s note=%s", group, got)
		}
		if got := d.GetDeviceNotes(group, []string{"same"})["same"]; got != "note-"+group {
			t.Fatal("list notes crossed groups")
		}
	}
	history, err := d.GetDeviceHistory("")
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 {
		t.Fatalf("want two independent devices, got %d", len(history))
	}
	if _, err := d.db.Exec("UPDATE device_history SET last_online = '2020-01-01'"); err != nil {
		t.Fatal(err)
	}
	before, err := d.GetDeviceHistory("b")
	if err != nil {
		t.Fatal(err)
	}
	d.RecordDeviceOffline("a", "same")
	other, err := d.GetDeviceHistory("b")
	if err != nil {
		t.Fatal(err)
	}
	if len(other) != 1 || len(before) != 1 || other[0].LastOnline != before[0].LastOnline {
		t.Fatalf("offline crossed groups: %+v", other)
	}
	c, w := commandTestContext("/device-history/same?group=a")
	c.Params[0].Value = "same"
	c.Set("role", "admin")
	a.handleDeleteDeviceHistory(c)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	history, err = d.GetDeviceHistory("")
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0].GroupName != "b" {
		t.Fatalf("wrong history after delete: %+v", history)
	}
}
