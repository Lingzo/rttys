package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fanjindong/go-cache"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/zhaojh329/rttys/v5/proto"
)

func TestRevocationClosesTerminalAndProxy(t *testing.T) {
	d := newTestDatabase(t)
	u, err := d.CreateUser("operator", "password", "user", []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	a := &APIServer{srv: &RttyServer{db: d, cfg: Config{LocalAuth: true}}, sessions: cache.NewMemCache(), loginAttempts: cache.NewMemCache()}
	c, w := commandTestContext("/signin")
	c.Request = httptest.NewRequest("POST", "/signin", strings.NewReader(`{"username":"operator","password":"password"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	a.handleSignin(c)
	cookies := w.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("signin failed")
	}
	val, ok := a.sessions.Get(cookies[0].Value)
	if !ok {
		t.Fatal("no session")
	}
	info := val.(*SessionInfo)
	dev := &Device{id: "test", group: "a", ctx: context.Background()}
	dev.msg = proto.NewMsgReaderWriter(proto.RoleRttys, commandTestConn{write: func(b []byte) (int, error) {
		if b[0] == proto.MsgTypeLogin {
			reply := append(append([]byte{}, b[3:]...), byte(0))
			if err := handleLoginMsg(dev, reply); err != nil {
				t.Error(err)
			}
		}
		return len(b), nil
	}})
	a.srv.AddDevice(dev)
	r := gin.New()
	r.GET("/connect/:devid", func(c *gin.Context) {
		if !a.auth(c) {
			c.AbortWithStatus(401)
			return
		}
		a.handleConnect(c)
	})
	srv := httptest.NewServer(r)
	defer srv.Close()
	h := http.Header{}
	h.Add("Cookie", cookies[0].String())
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/connect/test?group=a", h)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := ws.ReadMessage(); err != nil {
		t.Fatal(err)
	}
	// Exercise the actual proxy creation path and its session cancellation binding.
	c, w = commandTestContext("/web/test/http/127.0.0.1:80/")
	c.Set("session", info)
	c.Params = gin.Params{{Key: "devid", Value: "test"}, {Key: "proto", Value: "http"}, {Key: "addr", Value: "127.0.0.1:80"}, {Key: "path", Value: "/"}}
	httpProxyRedirect(a, c, "a")
	var proxy *HttpProxySession
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == "rtty-http-sid" {
			v, ok := httpProxySessions.Load(cookie.Value)
			if ok {
				proxy = v.(*HttpProxySession)
			}
		}
	}
	if proxy == nil {
		t.Fatalf("proxy not created: %d %s", w.Code, w.Body.String())
	}
	defer proxy.cancel()
	// Expired login cookies must not prevent revoking their still-open resources.
	a.sessions.Del(cookies[0].Value)
	a.accessMu.Lock()
	a.revokeUser(u.ID)
	a.accessMu.Unlock()
	if _, _, err := ws.ReadMessage(); err == nil {
		t.Fatal("terminal survived revocation")
	} else if e, ok := err.(interface{ Timeout() bool }); ok && e.Timeout() {
		t.Fatal("terminal was not actively closed")
	}
	select {
	case <-proxy.ctx.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("proxy survived revocation")
	}
	// Registration after cancellation must close immediately as well.
	closed := make(chan struct{})
	stop := bindSession(info, func() { close(closed) })
	defer stop()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("late resource escaped revocation")
	}
}
