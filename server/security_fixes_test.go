/* SPDX-License-Identifier: MIT */

package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/valyala/bytebufferpool"
	"github.com/zhaojh329/rttys/v5/proto"
)

func TestMalformedTLVDoesNotPanic(t *testing.T) {
	// Empty register payload
	dev := &Device{}
	if err := dev.ParseRegister(nil); err == nil {
		t.Fatal("expected error for empty register payload")
	}

	// Proto 5 with 0-length heartbeat TLV (previously panicked and called os.Exit(2))
	malformedZeroLenHB := []byte{
		5, // proto
		proto.MsgRegAttrHeartbeat, 0x00, 0x00,
	}
	if err := dev.ParseRegister(malformedZeroLenHB); err == nil {
		t.Fatal("expected error for zero-length heartbeat TLV")
	}

	// Proto 5 with 0-second heartbeat value
	malformedZeroValHB := []byte{
		5,
		proto.MsgRegAttrHeartbeat, 0x00, 0x01, 0x00,
		proto.MsgRegAttrDevid, 0x00, 0x03, 'd', 'e', 'v',
	}
	if err := dev.ParseRegister(malformedZeroValHB); err == nil {
		t.Fatal("expected error for zero-second heartbeat TLV")
	}

	// Proto 5 heartbeat with truncated uptime TLV (< 4 bytes)
	dev.proto = 5
	malformedUptime := []byte{
		proto.MsgHeartbeatAttrUptime, 0x00, 0x02, 0x01, 0x02,
	}
	if parseHeartbeat(dev, malformedUptime) {
		t.Fatal("expected false for truncated uptime TLV")
	}
}

func TestUnsupportedProtoReturnsCorrectErrorCode(t *testing.T) {
	srv := &RttyServer{}
	dev := &Device{proto: RttyProtoRequired - 1, id: "old-dev"}
	if got := dev.Register(srv); got != devRegErrUnsupportedProto {
		t.Fatalf("expected devRegErrUnsupportedProto (%d), got %d", devRegErrUnsupportedProto, got)
	}
}

func TestConflictingDeviceCloseDoesNotMarkOnlineDeviceOffline(t *testing.T) {
	db, err := InitDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	srv := &RttyServer{db: db}
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	online := &Device{id: "dev1", group: "g1", proto: 5, conn: c1}
	online.ctx, online.cancel = context.WithCancel(context.Background())
	if code := online.Register(srv); code != 0 {
		t.Fatalf("register online device failed: %d", code)
	}
	// Set a distinct historical timestamp so we can detect any overwrite.
	const sentinel = "2020-01-01 00:00:00"
	if _, err := db.db.Exec("UPDATE device_history SET last_online = ? WHERE group_name = ? AND devid = ?", sentinel, "g1", "dev1"); err != nil {
		t.Fatal(err)
	}

	c3, c4 := net.Pipe()
	defer c3.Close()
	defer c4.Close()
	conflict := &Device{id: "dev1", group: "g1", proto: 5, conn: c3}
	conflict.ctx, conflict.cancel = context.WithCancel(context.Background())
	if code := conflict.Register(srv); code != devRegErrIdConflicting {
		t.Fatalf("expected conflict error, got %d", code)
	}
	conflict.Close(srv)

	var lastOnline string
	if err := db.db.QueryRow("SELECT last_online FROM device_history WHERE group_name = ? AND devid = ?", "g1", "dev1").Scan(&lastOnline); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(lastOnline, "2020-01-01") {
		t.Fatalf("conflicting device Close overwrote online device last_online: got %q, want 2020-01-01...", lastOnline)
	}

	online.Close(srv)
}

func TestIsLocalRequestHandlesInvalidRemoteAddr(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, remote := range []string{"", "not-an-addr", "127.0.0.1"} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		c.Request.RemoteAddr = remote
		if isLocalRequest(c) {
			t.Fatalf("expected false for invalid RemoteAddr %q", remote)
		}
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Request.RemoteAddr = "127.0.0.1:12345"
	if !isLocalRequest(c) {
		t.Fatal("expected true for loopback RemoteAddr")
	}
}

func TestLocalAuthDisabledAllowsLoopbackAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	a := &APIServer{srv: &RttyServer{cfg: Config{LocalAuth: false}}}

	called := false
	h := a.adminOnly(func(c *gin.Context) {
		called = true
		c.Status(http.StatusOK)
	})

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/users", nil)
	c.Request.RemoteAddr = "127.0.0.1:54321"
	h(c)

	if !called || w.Code != http.StatusOK {
		t.Fatalf("expected loopback request with local-auth=false to pass adminOnly, called=%v status=%d", called, w.Code)
	}
}

func TestHttpProxyValidAddrRejectsInvalidPorts(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:0", "127.0.0.1:-1", "127.0.0.1:70000", "127.0.0.1:abc"} {
		if _, _, err := httpProxyVaildAddr(addr, false); err == nil {
			t.Fatalf("expected error for invalid addr %q", addr)
		}
	}
	ip, port, err := httpProxyVaildAddr("127.0.0.1:8080", false)
	if err != nil || ip.String() != "127.0.0.1" || port != 8080 {
		t.Fatalf("unexpected result for valid addr: ip=%v port=%d err=%v", ip, port, err)
	}
}

func TestHttpReadRequestStripsHostAfterCookie(t *testing.T) {
	_, _, _, ses, sid, _ := newProxySessionTest(t)

	left, right := net.Pipe()
	defer left.Close()
	go func() {
		defer right.Close()
		req := "POST /api/login HTTP/1.1\r\n" +
			"Cookie: rtty-http-sid=" + sid + "\r\n" +
			"Host: proxy.example.com:5914\r\n" +
			"Origin: http://proxy.example.com:5914\r\n" +
			"Referer: http://proxy.example.com:5914/login?next=%2F\r\n" +
			"Connection: keep-alive\r\n" +
			"X-Custom: ok\r\n" +
			"\r\n"
		right.Write([]byte(req))
	}()

	head := bytebufferpool.Get()
	defer bytebufferpool.Put(head)
	got := httpReadRequest(left, bufio.NewReader(left), head)
	if got != ses {
		t.Fatal("expected valid proxy session")
	}

	raw := string(head.B)
	if strings.Contains(raw, "proxy.example.com") {
		t.Fatalf("expected proxy host/origin/referer to be rewritten, got:\n%s", raw)
	}
	for _, want := range []string{
		"Host: 127.0.0.1\r\n",
		"Origin: http://127.0.0.1\r\n",
		"Referer: http://127.0.0.1/login?next=%2F\r\n",
		"Connection: close\r\n",
		"X-Custom: ok\r\n",
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("expected %q in rewritten headers, got:\n%s", want, raw)
		}
	}
	if strings.Count(strings.ToLower(raw), "\r\nhost:") != 1 {
		t.Fatalf("expected exactly one Host header, got:\n%s", raw)
	}
}

func TestHttpReadRequestPreservesCrossOriginAndWebSocketUpgrade(t *testing.T) {
	_, _, _, ses, sid, _ := newProxySessionTest(t)

	// Cross-site Origin must NOT be rewritten to target origin.
	left1, right1 := net.Pipe()
	defer left1.Close()
	go func() {
		defer right1.Close()
		req := "POST /api/login HTTP/1.1\r\n" +
			"Host: proxy.example.com:5914\r\n" +
			"Origin: https://evil.example\r\n" +
			"Cookie: rtty-http-sid=" + sid + "\r\n" +
			"\r\n"
		right1.Write([]byte(req))
	}()
	head1 := bytebufferpool.Get()
	defer bytebufferpool.Put(head1)
	if got := httpReadRequest(left1, bufio.NewReader(left1), head1); got != ses {
		t.Fatal("expected valid proxy session")
	}
	if !strings.Contains(string(head1.B), "Origin: https://evil.example\r\n") {
		t.Fatalf("expected cross-site Origin to be preserved, got:\n%s", string(head1.B))
	}

	// WebSocket upgrade must preserve Connection: Upgrade.
	left2, right2 := net.Pipe()
	defer left2.Close()
	go func() {
		defer right2.Close()
		req := "GET /ws HTTP/1.1\r\n" +
			"Host: proxy.example.com:5914\r\n" +
			"Connection: Upgrade\r\n" +
			"Upgrade: websocket\r\n" +
			"Origin: http://proxy.example.com:5914\r\n" +
			"Cookie: rtty-http-sid=" + sid + "\r\n" +
			"\r\n"
		right2.Write([]byte(req))
	}()
	head2 := bytebufferpool.Get()
	defer bytebufferpool.Put(head2)
	if got := httpReadRequest(left2, bufio.NewReader(left2), head2); got != ses {
		t.Fatal("expected valid proxy session")
	}
	raw2 := string(head2.B)
	if !strings.Contains(raw2, "Connection: Upgrade\r\n") || strings.Contains(raw2, "Connection: close\r\n") {
		t.Fatalf("expected WebSocket Upgrade connection header to be preserved, got:\n%s", raw2)
	}
	if !strings.Contains(raw2, "Origin: http://127.0.0.1\r\n") {
		t.Fatalf("expected WebSocket Origin to be rewritten to target, got:\n%s", raw2)
	}
}

func TestWebSocketOriginCheck(t *testing.T) {
	strict := newWSUpgrader(false)
	permissive := newWSUpgrader(true)

	sameOrigin := httptest.NewRequest(http.MethodGet, "http://example.com/connect/d1", nil)
	sameOrigin.Host = "example.com"
	sameOrigin.Header.Set("Origin", "http://example.com")
	if !strict.CheckOrigin(sameOrigin) {
		t.Fatal("expected same-origin WebSocket to be allowed")
	}

	crossOrigin := httptest.NewRequest(http.MethodGet, "http://example.com/connect/d1", nil)
	crossOrigin.Host = "example.com"
	crossOrigin.Header.Set("Origin", "https://evil.example")
	if strict.CheckOrigin(crossOrigin) {
		t.Fatal("expected cross-origin WebSocket to be rejected when AllowOrigins is false")
	}
	if !permissive.CheckOrigin(crossOrigin) {
		t.Fatal("expected cross-origin WebSocket to be allowed when AllowOrigins is true")
	}
}

func TestUserGroupsDeduplicationAndForeignKeyCascade(t *testing.T) {
	db, err := InitDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	u, err := db.CreateUser("alice", "secret", "user", []string{"g1", "g1", "g2"})
	if err != nil {
		t.Fatalf("CreateUser with duplicate groups failed: %v", err)
	}
	if len(u.Groups) != 2 {
		t.Fatalf("expected 2 deduplicated groups, got %v", u.Groups)
	}

	if err := db.UpdateUser(u.ID, "", "user", true, []string{"g2", "g2", "g3"}); err != nil {
		t.Fatalf("UpdateUser with duplicate groups failed: %v", err)
	}

	if err := db.DeleteUser(u.ID); err != nil {
		t.Fatalf("DeleteUser failed: %v", err)
	}

	var count int
	if err := db.db.QueryRow("SELECT COUNT(*) FROM user_groups WHERE user_id = ?", u.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("expected user_groups to be cascade deleted, remaining=%d", count)
	}
}

func TestHandleCountsRespectsUserAllowedGroups(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := InitDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	u, err := db.CreateUser("bob", "secret", "user", []string{"g1"})
	if err != nil {
		t.Fatal(err)
	}

	srv := &RttyServer{db: db, cfg: Config{LocalAuth: true}}
	srv.AddDevice(&Device{id: "d1", group: "g1"})
	srv.AddDevice(&Device{id: "d2", group: "g2"})
	a := &APIServer{srv: srv}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/counts", nil)
	c.Set("session", &SessionInfo{UserID: u.ID, Username: u.Username, Role: u.Role, ctx: context.Background()})
	a.handleCounts(c)

	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"count":1}` {
		t.Fatalf("expected count=1 for bob, got status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestHandleFileAbortSendsJSONTextMessage(t *testing.T) {
	up := newWSUpgrader(true)
	srvConnCh := make(chan *websocket.Conn, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		srvConnCh <- c
	}))
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")
	clientConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer clientConn.Close()

	srvConn := <-srvConnCh
	defer srvConn.Close()

	sid := "0123456789abcdef0123456789abcdef"
	dev := &Device{id: "dev-file"}
	dev.users.Store(sid, &User{conn: srvConn, sid: sid, dev: dev})

	payload := append([]byte(sid), proto.MsgTypeFileAbort)
	if err := handleFileMsg(dev, payload); err != nil {
		t.Fatal(err)
	}

	msgType, msg, err := clientConn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if msgType != websocket.TextMessage || string(msg) != `{"type":"fileAbort"}` {
		t.Fatalf("expected text fileAbort JSON, got type=%d body=%q", msgType, string(msg))
	}
}

func TestBatchGetDeviceNotesChunkedAndGroupScoped(t *testing.T) {
	db, err := InitDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Insert 620 notes in group "g1" (exceeds single 500-item chunk) and 1 colliding ID in "g2".
	const total = 620
	devids := make([]string, 0, total)
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("dev-%04d", i)
		devids = append(devids, id)
		if err := db.SetDeviceNote("g1", id, fmt.Sprintf("note-%04d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetDeviceNote("g2", "dev-0000", "other-group-note"); err != nil {
		t.Fatal(err)
	}

	notes := db.GetDeviceNotes("g1", devids)
	if len(notes) != total {
		t.Fatalf("expected %d notes, got %d", total, len(notes))
	}
	if notes["dev-0000"] != "note-0000" || notes["dev-0619"] != "note-0619" {
		t.Fatalf("unexpected note values: first=%q last=%q", notes["dev-0000"], notes["dev-0619"])
	}
}
