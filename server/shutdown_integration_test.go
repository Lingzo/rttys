package main

import (
	"context"
	"database/sql"
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/zhaojh329/rttys/v5/proto"
)

func TestRunContextShutsDownDevicesWebSocketsAndDatabase(t *testing.T) {
	address := func() string {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := ln.Addr().String()
		ln.Close()
		return addr
	}
	cfg := Config{AddrDev: address(), AddrUser: address(), AddrHttpProxy: address(), DBPath: filepath.Join(t.TempDir(), "shutdown.db"), Password: "test"}
	srv := &RttyServer{cfg: cfg}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.RunContext(ctx) }()
	defer cancel()
	dial := func(addr string) net.Conn {
		t.Helper()
		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		tick := time.NewTicker(5 * time.Millisecond)
		defer tick.Stop()
		for {
			conn, err := net.DialTimeout("tcp", addr, 50*time.Millisecond)
			if err == nil {
				return conn
			}
			select {
			case <-deadline.C:
				t.Fatal("listener did not start: ", addr)
			case err := <-done:
				t.Fatal("server exited early:", err)
			case <-tick.C:
			}
		}
	}
	dev := dial(cfg.AddrDev)
	defer dev.Close()
	dev.SetDeadline(time.Now().Add(5 * time.Second))
	rw := proto.NewMsgReaderWriter(proto.RoleRtty, dev)
	// Protocol v5: heartbeat=30 seconds, ID=test, group=a.
	registration := []byte{5, 0, 0, 1, 30, 1, 0, 4, 't', 'e', 's', 't', 4, 0, 1, 'a'}
	if err := rw.Write(proto.MsgTypeRegister, registration); err != nil {
		t.Fatal(err)
	}
	typ, data, err := rw.Read()
	if err != nil || typ != proto.MsgTypeRegister || data[0] != 0 {
		t.Fatalf("registration: %d %v %v", typ, data, err)
	}
	// Include half-open device and HTTP proxy sockets in cleanup.
	pending := dial(cfg.AddrDev)
	defer pending.Close()
	proxy := dial(cfg.AddrHttpProxy)
	defer proxy.Close()
	ready := dial(cfg.AddrUser)
	ready.Close()
	ws, _, err := websocket.DefaultDialer.Dial("ws://"+cfg.AddrUser+"/connect/test?group=a", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	// Finish terminal login so the WebSocket is an active, hijacked connection.
	typ, data, err = rw.Read()
	if err != nil || typ != proto.MsgTypeLogin {
		t.Fatalf("login: %d %v", typ, err)
	}
	if err := rw.Write(proto.MsgTypeLogin, data, byte(0)); err != nil {
		t.Fatal(err)
	}
	ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, _, err := ws.ReadMessage(); err != nil {
		t.Fatal(err)
	}
	// An incomplete HTTP body must also be interrupted rather than blocking exit.
	slow := dial(cfg.AddrUser)
	defer slow.Close()
	io.WriteString(slow, "POST /signin HTTP/1.1\r\nHost: localhost\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{")
	// A sentinel proves offline history cleanup finishes before SQLite closes.
	external, err := sql.Open("sqlite", cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = external.Exec("UPDATE device_history SET last_online = '2000-01-01'")
	external.Close()
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("server failed to stop")
	}
	if err := srv.db.db.Ping(); err == nil {
		t.Fatal("database was not closed")
	}
	for _, addr := range []string{cfg.AddrDev, cfg.AddrUser, cfg.AddrHttpProxy} {
		c, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			c.Close()
			t.Fatal("listener survived shutdown:", addr)
		}
	}
	ws.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err := ws.ReadMessage(); err == nil {
		t.Fatal("WebSocket survived shutdown")
	}
	db, err := InitDB(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var integrity string
	if err := db.db.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity: %q %v", integrity, err)
	}
	history, err := db.GetDeviceHistory("a")
	if err != nil || len(history) != 1 {
		t.Fatalf("device history: %+v %v", history, err)
	}
	if history[0].LastOnline == "2000-01-01T00:00:00Z" || history[0].LastOnline == "2000-01-01" {
		t.Fatal("offline history was not written before database close")
	}
}

func TestRunContextListenerFailureCleansUp(t *testing.T) {
	srv := &RttyServer{cfg: Config{AddrDev: "127.0.0.1:invalid-port", AddrUser: "127.0.0.1:0", AddrHttpProxy: "127.0.0.1:0", Password: "test", DBPath: filepath.Join(t.TempDir(), "failed.db")}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.RunContext(ctx); err == nil {
		t.Fatal("listener failure was ignored")
	}
	if err := srv.db.db.Ping(); err == nil {
		t.Fatal("database remained open after startup failure")
	}
}
