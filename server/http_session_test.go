package main

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/fanjindong/go-cache"
	"github.com/gin-gonic/gin"
	"github.com/valyala/bytebufferpool"
	"github.com/zhaojh329/rttys/v5/proto"
)

func newProxySessionTest(t *testing.T) (*APIServer, *SessionInfo, string, *HttpProxySession, string, *Device) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	info := &SessionInfo{UserID: 1, Role: "admin", ctx: ctx, cancel: cancel}
	a := &APIServer{srv: &RttyServer{cfg: Config{LocalAuth: true}}, sessions: cache.NewMemCache()}
	const loginID = "proxy-test-login"
	a.sessions.Set(loginID, info, cache.WithEx(httpSessionExpire))
	dev := &Device{id: "test", ctx: context.Background()}
	dev.msg = proto.NewMsgReaderWriter(proto.RoleRttys, commandTestConn{write: func(b []byte) (int, error) { return len(b), nil }})
	a.srv.AddDevice(dev)
	c, w := commandTestContext("/web/test/http/127.0.0.1:80/")
	c.Set("session", info)
	c.Request.AddCookie(&http.Cookie{Name: "sid", Value: loginID})
	c.Params = gin.Params{{Key: "devid", Value: "test"}, {Key: "proto", Value: "http"}, {Key: "addr", Value: "127.0.0.1:80"}, {Key: "path", Value: "/"}}
	httpProxyRedirect(a, c, "")
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == "rtty-http-sid" {
			v, ok := httpProxySessions.Load(cookie.Value)
			if !ok {
				t.Fatal("proxy session missing")
			}
			ses := v.(*HttpProxySession)
			t.Cleanup(func() { ses.cancel(); httpProxySessions.Delete(cookie.Value) })
			return a, info, loginID, ses, cookie.Value, dev
		}
	}
	t.Fatalf("proxy creation failed: %d %s", w.Code, w.Body.String())
	return nil, nil, "", nil, "", nil
}

func TestProxyFollowsLiveLoginInsteadOfIndependentIdleExpiry(t *testing.T) {
	a, _, loginID, ses, sid, _ := newProxySessionTest(t)
	ses.expire.Store(time.Now().Add(-time.Hour).Unix())
	httpProxySessionsCleanOnce(time.Now())
	if _, ok := httpProxySessions.Load(sid); !ok {
		t.Fatal("proxy expired despite a live login")
	}
	// Merely cleaning sessions must not renew login indefinitely.
	a.sessions.Expire(loginID, time.Minute)
	before, _ := a.sessions.Ttl(loginID)
	httpProxySessionsCleanOnce(time.Now())
	after, _ := a.sessions.Ttl(loginID)
	if after > before {
		t.Fatal("cleanup renewed an idle login")
	}
	a.sessions.Del(loginID)
	httpProxySessionsCleanOnce(time.Now())
	if _, ok := httpProxySessions.Load(sid); ok {
		t.Fatal("proxy survived missing login")
	}
	if ses.ctx.Err() == nil {
		t.Fatal("expired proxy resources not cancelled")
	}
}

func TestUnauthenticatedProxyStillExpires(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ses := &HttpProxySession{ctx: ctx, cancel: cancel}
	httpProxySessions.Store("local-proxy-expiry", ses)
	defer httpProxySessions.Delete("local-proxy-expiry")
	httpProxySessionsCleanOnce(time.Now())
	if ctx.Err() == nil {
		t.Fatal("unauthenticated idle proxy never expired")
	}
}

func TestProxyRequestRenewsLoginAndRejectsRevocation(t *testing.T) {
	a, info, loginID, ses, sid, _ := newProxySessionTest(t)
	for _, revoked := range []bool{false, true} {
		if revoked {
			info.cancel()
		} else {
			a.sessions.Expire(loginID, time.Minute)
		}
		left, right := net.Pipe()
		go func() {
			defer right.Close()
			right.Write([]byte("GET / HTTP/1.1\r\nHost: proxy\r\nCookie: rtty-http-sid=" + sid + "\r\n\r\n"))
			right.SetReadDeadline(time.Now().Add(time.Second))
			bufio.NewReader(right).ReadString('\n')
		}()
		head := bytebufferpool.Get()
		got := httpReadRequest(left, bufio.NewReader(left), head)
		bytebufferpool.Put(head)
		left.Close()
		if revoked {
			if got != nil {
				t.Fatal("revoked proxy still admitted a request")
			}
		} else {
			if got != ses {
				t.Fatal("valid proxy rejected")
			}
			ttl, _ := a.sessions.Ttl(loginID)
			if ttl < httpSessionExpire-time.Minute {
				t.Fatalf("proxy activity did not renew login: %v", ttl)
			}
		}
	}
}

func TestProxyResponseTrafficRenewsLogin(t *testing.T) {
	a, _, loginID, _, sid, dev := newProxySessionTest(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, err := ln.Accept()
		if err == nil {
			doHttpProxy(a.srv, c)
		}
	}()
	browser, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		browser.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("proxy did not close")
		}
	}()
	browser.SetDeadline(time.Now().Add(3 * time.Second))
	var addr [18]byte
	tcpAddr2Bytes(browser.LocalAddr().(*net.TCPAddr), addr[:])
	// Wait for admission via a real forwarded request, rather than a timing sleep.
	forwarded := make(chan struct{}, 2)
	dev.msg = proto.NewMsgReaderWriter(proto.RoleRttys, commandTestConn{write: func(b []byte) (int, error) {
		select {
		case forwarded <- struct{}{}:
		default:
		}
		return len(b), nil
	}})
	browser.Write([]byte("GET / HTTP/1.1\r\nHost: proxy\r\nCookie: rtty-http-sid=" + sid + "\r\n\r\n"))
	// Wait for the forwarded request header before shortening the login TTL so
	// only response traffic can renew it.
	select {
	case <-forwarded:
	case <-time.After(3 * time.Second):
		t.Fatal("request not forwarded")
	}
	a.sessions.Expire(loginID, time.Minute)
	response := []byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
	if err := handleHttpMsg(dev, append(addr[:], response...)); err != nil {
		t.Fatal(err)
	}
	if _, err := http.ReadResponse(bufio.NewReader(browser), nil); err != nil {
		t.Fatal(err)
	}
	ttl, _ := a.sessions.Ttl(loginID)
	if ttl < httpSessionExpire-time.Minute {
		t.Fatalf("response traffic did not renew login: %v", ttl)
	}
}

func TestProxyActivityCannotReviveExpiredOrLoggedOutLogin(t *testing.T) {
	for _, action := range []string{"expire", "logout"} {
		t.Run(action, func(t *testing.T) {
			a, _, loginID, ses, _, _ := newProxySessionTest(t)
			if action == "expire" {
				a.sessions.Expire(loginID, -time.Second)
			} else {
				c, _ := commandTestContext("/signout")
				c.Request.AddCookie(&http.Cookie{Name: "sid", Value: loginID})
				a.handleSignout(c)
			}
			if ses.Expire() {
				t.Fatal("invalid login renewed by proxy traffic")
			}
			if a.sessions.Exists(loginID) {
				t.Fatal("invalid login restored in cache")
			}
		})
	}
}
