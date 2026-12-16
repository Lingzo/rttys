/* SPDX-License-Identifier: MIT */
/*
 * Author: Jianhui Zhao <zhaojh329@gmail.com>
 */

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zhaojh329/rttys/v5/proto"
	"github.com/zhaojh329/rttys/v5/utils"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
	"github.com/valyala/bytebufferpool"
)

type HttpProxySession struct {
	expire   atomic.Int64
	ctx      context.Context
	cancel   context.CancelFunc
	devid    string
	group    string
	destaddr string
	https    bool
	// Authenticated proxies follow their login lifetime. Cleanup checks without
	// renewing; only actual browser/device traffic renews the login.
	loginAlive func(renew bool) bool
}

var httpProxySessions = sync.Map{}

const httpProxySessionsExpire = 15 * time.Minute

func (ses *HttpProxySession) Expire() bool {
	if ses.ctx != nil && ses.ctx.Err() != nil {
		return false
	}
	if ses.loginAlive != nil && !ses.loginAlive(true) {
		return false
	}
	ses.expire.Store(time.Now().Add(httpProxySessionsExpire).Unix())
	return true
}

func (ses *HttpProxySession) valid(now time.Time) bool {
	if ses.ctx != nil && ses.ctx.Err() != nil {
		return false
	}
	if ses.loginAlive != nil {
		return ses.loginAlive(false)
	}
	return now.Unix() <= ses.expire.Load()
}

// Device responses also count as activity (downloads, SSE and WebSockets).
// Keep the original connection in doHttpProxy for cancellation and reads.
type httpProxyConn struct {
	net.Conn
	session *HttpProxySession
}

func (c *httpProxyConn) Write(b []byte) (int, error) {
	if !c.session.Expire() {
		c.Close()
		return 0, net.ErrClosed
	}
	return c.Conn.Write(b)
}

func (ses *HttpProxySession) String() string {
	return fmt.Sprintf("{devid: %s, group: %s, destaddr: %s, https: %v}",
		ses.devid, ses.group, ses.destaddr, ses.https)
}

func (srv *RttyServer) ListenHttpProxy() {
	cfg := &srv.cfg

	ln, err := net.Listen("tcp", cfg.AddrHttpProxy)
	if err != nil {
		srv.reportServiceError(err)
		return
	}
	defer ln.Close()

	srv.mu.Lock()
	srv.httpProxyPort = ln.Addr().(*net.TCPAddr).Port
	srv.mu.Unlock()

	log.Info().Msgf("Listen http proxy on: %s", ln.Addr().(*net.TCPAddr))

	srv.startService(func() { httpProxySessionsClean(srv.stopChannel()) })
	ln, err = srv.trackListener(ln)
	if err != nil {
		return
	}
	defer ln.Close()
	for {
		c, err := ln.Accept()
		if err != nil {
			srv.reportServiceError(err)
			return
		}
		if !srv.beginWork() {
			c.Close()
			return
		}
		go func() { defer srv.work.Done(); doHttpProxy(srv, c) }()
	}
}

func httpProxySessionsClean(stopped <-chan struct{}) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stopped:
			return
		case <-ticker.C:
		}

		httpProxySessionsCleanOnce(time.Now())
	}
}

func httpProxySessionsCleanOnce(now time.Time) {
	httpProxySessions.Range(func(key, value any) bool {
		ses := value.(*HttpProxySession)
		if !ses.valid(now) {
			log.Debug().Msgf("Http proxy session '%s' expired", key)
			ses.cancel()
			httpProxySessions.Delete(key)
		}
		return true
	})
}

var httpBufPool = sync.Pool{
	New: func() any {
		return &HttpBuf{
			buf: make([]byte, 1024*32),
		}
	},
}

type HttpBuf struct {
	buf []byte
}

func doHttpProxy(srv *RttyServer, c net.Conn) {
	defer recoverPanic()
	defer c.Close()

	head := bytebufferpool.Get()
	defer bytebufferpool.Put(head)

	br := bufio.NewReader(c)

	ses := httpReadRequest(c, br, head)
	if ses == nil {
		return
	}

	dev := srv.GetDevice(ses.group, ses.devid)
	if dev == nil {
		log.Debug().Msgf(`device "%s" group "%s" offline`, ses.devid, ses.group)
		sendHTTPErrorResponse(c, "offline")
		return
	}

	destAddr, _ := genDestAddrAndHost(ses.destaddr, ses.https)

	var srcAddr [18]byte

	tcpAddr2Bytes(c.RemoteAddr().(*net.TCPAddr), srcAddr[:])

	ctx, cancel := context.WithCancel(ses.ctx)
	defer cancel()

	go func() {
		<-ctx.Done()
		c.Close()
		log.Debug().Msgf("http proxy conn closed: %s", ses)
		dev.https.Delete(srcAddr)
		sendHttpReq(dev, ses.https, srcAddr[:], destAddr, nil)
	}()

	log.Debug().Msgf("new http proxy conn: %s", ses)

	dev.https.Store(srcAddr, &httpProxyConn{Conn: c, session: ses})

	sendHttpReq(dev, ses.https, srcAddr[:], destAddr, head.B)

	hb := httpBufPool.Get().(*HttpBuf)
	defer httpBufPool.Put(hb)

	for {
		n, err := br.Read(hb.buf)
		if n > 0 {
			if !ses.Expire() {
				return
			}
			sendHttpReq(dev, ses.https, srcAddr[:], destAddr, hb.buf[:n])
		}
		if err != nil {
			return
		}
	}
}

func httpReadRequest(conn net.Conn, br *bufio.Reader, head *bytebufferpool.ByteBuffer) *HttpProxySession {
	const maxHTTPHeaderBytes = 64 * 1024

	conn.SetReadDeadline(time.Now().Add(3 * time.Second))

	// First line: GET /index.html HTTP/1.0
	reqLine, err := br.ReadString('\n')
	if err != nil || len(reqLine) > maxHTTPHeaderBytes {
		return nil
	}

	sid := ""
	origHost := ""
	hasUpgrade := false
	totalBytes := len(reqLine)
	var rawHeaders []string

	for {
		conn.SetReadDeadline(time.Now().Add(3 * time.Second))

		line, err := br.ReadString('\n')
		if err != nil {
			return nil
		}
		totalBytes += len(line)
		if totalBytes > maxHTTPHeaderBytes {
			return nil
		}
		if line == "\r\n" || line == "\n" {
			break
		}

		k, v, ok := strings.Cut(line, ":")
		if !ok {
			return nil
		}

		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.TrimSpace(v)

		switch key {
		case "host":
			if origHost == "" {
				origHost = val
			}
		case "upgrade":
			if val != "" {
				hasUpgrade = true
			}
		case "cookie":
			if sid == "" {
				cookies, err := http.ParseCookie(val)
				if err == nil {
					for _, cookie := range cookies {
						if cookie.Name == "rtty-http-sid" {
							sid = cookie.Value
							break
						}
					}
				}
			}
		}

		rawHeaders = append(rawHeaders, line)
	}

	if sid == "" {
		log.Debug().Msgf(`not found cookie "rtty-http-sid"`)
		sendHTTPErrorResponse(conn, "unauthorized")
		return nil
	}

	ses, ok := httpProxySessions.Load(sid)
	if !ok {
		log.Debug().Msgf(`not found httpProxySession "%s"`, sid)
		sendHTTPErrorResponse(conn, "unauthorized")
		return nil
	}

	proxy := ses.(*HttpProxySession)
	if !proxy.valid(time.Now()) || !proxy.Expire() {
		proxy.cancel()
		httpProxySessions.Delete(sid)
		sendHTTPErrorResponse(conn, "unauthorized")
		return nil
	}

	conn.SetReadDeadline(time.Time{})

	_, targetHost := genDestAddrAndHost(proxy.destaddr, proxy.https)
	targetScheme := "http"
	if proxy.https {
		targetScheme = "https"
	}

	head.WriteString(reqLine)
	for _, line := range rawHeaders {
		k, v, _ := strings.Cut(line, ":")
		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.TrimSpace(v)

		switch key {
		case "host":
			continue
		case "connection", "proxy-connection":
			if !hasUpgrade {
				continue
			}
			head.WriteString(line)
		case "origin":
			if rewritten, ok := rewriteProxyOrigin(val, origHost, targetScheme, targetHost); ok {
				head.WriteString("Origin: " + rewritten + "\r\n")
			} else {
				head.WriteString(line)
			}
		case "referer":
			if rewritten, ok := rewriteProxyReferer(val, origHost, targetScheme, targetHost); ok {
				head.WriteString("Referer: " + rewritten + "\r\n")
			} else {
				head.WriteString(line)
			}
		default:
			head.WriteString(line)
		}
	}

	head.WriteString("Host: " + targetHost + "\r\n")
	if !hasUpgrade {
		// Force each plain HTTP request onto its own connection so Host, Origin,
		// Referer and session validity are applied to every request, not only
		// the first request on a keep-alive connection.
		head.WriteString("Connection: close\r\n")
	}
	head.WriteString("\r\n")

	return proxy
}

func sameOriginHost(u *url.URL, reqHost string) bool {
	if reqHost == "" || u == nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, reqHost) {
		return true
	}
	normalize := func(host, scheme string) string {
		h, p, err := net.SplitHostPort(host)
		if err != nil {
			h = host
			if scheme == "https" {
				p = "443"
			} else {
				p = "80"
			}
		}
		return strings.ToLower(h) + ":" + p
	}
	return normalize(u.Host, u.Scheme) == normalize(reqHost, u.Scheme)
}

func rewriteProxyOrigin(origin, origHost, targetScheme, targetHost string) (string, bool) {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !sameOriginHost(u, origHost) {
		return "", false
	}
	return targetScheme + "://" + targetHost, true
}

func rewriteProxyReferer(referer, origHost, targetScheme, targetHost string) (string, bool) {
	u, err := url.Parse(referer)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !sameOriginHost(u, origHost) {
		return "", false
	}
	u.Scheme = targetScheme
	u.Host = targetHost
	return u.String(), true
}

func httpProxyRedirect(a *APIServer, c *gin.Context, group string) {
	if !a.requireGroup(c, group) {
		return
	}
	srv := a.srv
	cfg := &srv.cfg

	devid := c.Param("devid")
	proto := c.Param("proto")
	addr := c.Param("addr")
	rawPath := c.Param("path")

	if !a.callUserHookUrl(c) {
		c.Status(http.StatusForbidden)
		return
	}

	log.Debug().Msgf("httpProxyRedirect devid: %s, proto: %s, addr: %s, path: %s", devid, proto, addr, rawPath)

	_, _, err := httpProxyVaildAddr(addr, proto == "https")
	if err != nil {
		log.Debug().Msgf("invalid addr: %s", addr)
		c.Status(http.StatusBadRequest)
		return
	}

	path, err := url.Parse(rawPath)
	if err != nil {
		log.Debug().Msgf("invalid path: %s", rawPath)
		c.Status(http.StatusBadRequest)
		return
	}

	dev := srv.GetDevice(group, devid)
	if dev == nil {
		c.Redirect(http.StatusFound, "/error/offline")
		return
	}

	location := c.Request.Header.Get("HttpProxyRedir")
	if location == "" {
		location = cfg.HttpProxyRedirURL
		if location != "" {
			log.Debug().Msgf("use HttpProxyRedirURL from config: %s, devid: %s", location, devid)
		}
	} else {
		parsed, err := url.Parse(location)
		if err != nil || strings.ContainsAny(location, "\r\n") || (parsed.Scheme != "" && parsed.Scheme != "http" && parsed.Scheme != "https") {
			log.Warn().Msgf("rejected invalid HttpProxyRedir header: %s", location)
			location = ""
		} else {
			log.Debug().Msgf("use HttpProxyRedir from HTTP header: %s, devid: %s", location, devid)
		}
	}

	if location == "" {
		host, _, err := net.SplitHostPort(c.Request.Host)
		if err != nil {
			host = c.Request.Host
		}

		location = "http://" + host

		srv.mu.RLock()
		port := srv.httpProxyPort
		srv.mu.RUnlock()
		if port != 80 {
			location += fmt.Sprintf(":%d", port)
		}
	}

	location += path.Path

	location += fmt.Sprintf("?_=%d", time.Now().Unix())

	if path.RawQuery != "" {
		location += "&" + path.RawQuery
	}

	sid, err := c.Cookie("rtty-http-sid")
	if err == nil {
		if v, loaded := httpProxySessions.LoadAndDelete(sid); loaded {
			s := v.(*HttpProxySession)
			s.cancel()
			log.Debug().Msgf(`del old httpProxySession "%s" for device "%s"`, sid, devid)
		}
	}

	sid = utils.GenUniqueID()

	ctx, cancel := context.WithCancel(dev.ctx)

	ses := &HttpProxySession{
		ctx:      ctx,
		cancel:   cancel,
		devid:    devid,
		group:    group,
		destaddr: addr,
		https:    proto == "https",
	}
	ses.Expire()
	info := getSessionInfo(c)
	if info != nil {
		loginID, _ := c.Cookie("sid")
		ses.loginAlive = func(renew bool) bool {
			a.accessMu.RLock()
			defer a.accessMu.RUnlock()
			if info.ctx == nil || info.ctx.Err() != nil {
				return false
			}
			cached, ok := a.sessions.Get(loginID)
			if !ok || cached != info {
				return false
			}
			return !renew || a.sessions.Expire(loginID, httpSessionExpire)
		}
	}
	httpProxySessions.Store(sid, ses)
	stop := bindSession(info, cancel)

	go func() {
		<-ctx.Done()
		stop()
		httpProxySessions.Delete(sid)
	}()

	log.Debug().Msgf(`new httpProxySession "%s" for device "%s"`, sid, devid)

	domain := c.Request.Header.Get("HttpProxyRedirDomain")
	if strings.ContainsAny(domain, "\r\n; ") {
		log.Warn().Msgf("rejected invalid HttpProxyRedirDomain header: %s", domain)
		domain = ""
	}
	if domain == "" {
		domain = cfg.HttpProxyRedirDomain
		if domain != "" {
			log.Debug().Msgf("set cookie domain from config: %s, devid: %s", domain, devid)
		}
	} else {
		log.Debug().Msgf("set cookie domain from HTTP header: %s, devid: %s", domain, devid)
	}

	http.SetCookie(c.Writer, &http.Cookie{
		Name:     "rtty-http-sid",
		Value:    sid,
		Path:     "/",
		Domain:   domain,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	c.Redirect(http.StatusFound, location)
}

func sendHttpReq(dev *Device, https bool, srcAddr []byte, destAddr []byte, data []byte) {
	bb := bytebufferpool.Get()
	defer bytebufferpool.Put(bb)

	if dev.proto > 3 {
		if https {
			bb.WriteByte(1)
		} else {
			bb.WriteByte(0)
		}
	}

	bb.Write(srcAddr)
	bb.Write(destAddr)
	bb.Write(data)

	dev.WriteMsg(proto.MsgTypeHttp, bb)
}

func genDestAddrAndHost(addr string, https bool) ([]byte, string) {
	destIP, destPort, err := httpProxyVaildAddr(addr, https)
	if err != nil {
		return nil, ""
	}

	b := make([]byte, 6)
	copy(b, destIP)

	binary.BigEndian.PutUint16(b[4:], destPort)

	host := addr

	ips, ports, _ := net.SplitHostPort(addr)
	if (ports == "80" && !https) || (ports == "443" && https) {
		host = ips
	}

	return b, host
}

func tcpAddr2Bytes(addr *net.TCPAddr, b []byte) {
	binary.BigEndian.PutUint16(b[:2], uint16(addr.Port))
	copy(b[2:], addr.IP)
}

func httpProxyVaildAddr(addr string, https bool) (net.IP, uint16, error) {
	ips, ports, err := net.SplitHostPort(addr)
	if err != nil {
		ips = addr

		if https {
			ports = "443"
		} else {
			ports = "80"
		}
	}

	ip := net.ParseIP(ips)
	if ip == nil {
		return nil, 0, errors.New("invalid IPv4 Addr")
	}

	ip = ip.To4()
	if ip == nil {
		return nil, 0, errors.New("invalid IPv4 Addr")
	}

	port, err := strconv.Atoi(ports)
	if err != nil || port < 1 || port > 65535 {
		return nil, 0, errors.New("invalid port")
	}

	return ip, uint16(port), nil
}

func sendHTTPErrorResponse(conn net.Conn, errorType string) {
	fs, _ := fs.Sub(staticFs, "assets")

	f, err := fs.Open("http-proxy-err.html")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer f.Close()

	content, err := io.ReadAll(f)
	if err != nil {
		fmt.Println(err)
		return
	}

	content = bytes.ReplaceAll(content, []byte("{{.}}"), []byte(errorType))

	response := "HTTP/1.1 200 OK\r\n"
	response += "Content-Type: text/html; charset=utf-8\r\n"
	response += fmt.Sprintf("Content-Length: %d\r\n", len(content))
	response += "Connection: close\r\n"
	response += "\r\n"

	conn.Write([]byte(response))
	conn.Write(content)
}
