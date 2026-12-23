/* SPDX-License-Identifier: MIT */
/*
 * Author: Jianhui Zhao <zhaojh329@gmail.com>
 */

package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zhaojh329/rttys/v5/utils"

	"github.com/fanjindong/go-cache"
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	jsoniter "github.com/json-iterator/go"
	"github.com/rs/zerolog/log"
)

const httpSessionExpire = 30 * time.Minute

// Login rate limiting constants
const (
	maxLoginAttempts  = 5               // max failed attempts before lockout
	loginLockDuration = 5 * time.Minute // lockout period after max attempts
)

// SessionInfo stores authenticated user info in session cache.
type SessionInfo struct {
	UserID   int64
	Username string
	Role     string
	ctx      context.Context
	cancel   context.CancelFunc
}

type userAccess struct {
	ctx    context.Context
	cancel context.CancelFunc
}

func (srv *RttyServer) ListenAPI() error {
	cfg := &srv.cfg

	gin.SetMode(gin.ReleaseMode)

	r := gin.New()

	fs, err := fs.Sub(staticFs, "assets/dist")
	if err != nil {
		return err
	}

	root := http.FS(fs)

	a := &APIServer{
		sessions: cache.NewMemCache(cache.WithClearInterval(time.Minute), cache.WithExpiredCallback(func(_ string, val any) error {
			if info, ok := val.(*SessionInfo); ok && info.cancel != nil {
				info.cancel()
			}
			return nil
		})),
		loginAttempts: cache.NewMemCache(cache.WithClearInterval(time.Minute)),
		fh:            http.FileServer(root),
		srv:           srv,
		r:             r,
		root:          root,
	}

	r.Use(func(c *gin.Context) {
		c.Next()
		log.Debug().Msgf("%s - \"%s %s %s %d\"", c.ClientIP(),
			c.Request.Method, c.Request.URL.Path, c.Request.Proto, c.Writer.Status())
	})

	if cfg.AllowOrigins {
		log.Debug().Msg("Allow all origins")
		r.Use(cors.Default())
	}

	authorized := r.Group("/", func(c *gin.Context) {
		if !cfg.LocalAuth && isLocalRequest(c) {
			return
		}

		if !a.auth(c) {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
	})

	authorized.GET("/connect/:devid", a.handleConnect)
	authorized.GET("/counts", a.handleCounts)
	authorized.GET("/groups", a.handleGroups)
	authorized.GET("/devs", a.handleDevs)
	authorized.GET("/dev/:devid", a.handleDev)
	authorized.POST("/cmd/:devid", a.handleCmd)
	authorized.POST("/cmd/:devid/async", a.submitCommandJob)
	authorized.GET("/cmd-jobs", a.listCommandJobs)
	authorized.GET("/cmd-jobs/:job", a.getCommandJob)
	authorized.Any("/web/:devid/:proto/:addr/*path", a.handleWeb)
	authorized.Any("/web2/:group/:devid/:proto/:addr/*path", a.handleWeb2)
	authorized.GET("/signout", a.handleSignout)

	// Device note APIs
	authorized.PUT("/dev/:devid/note", a.handleSetDeviceNote)
	authorized.GET("/dev/:devid/note", a.handleGetDeviceNote)

	// Device history APIs
	authorized.GET("/device-history", a.handleDeviceHistory)
	authorized.DELETE("/device-history/:devid", a.handleDeleteDeviceHistory)

	// User management APIs (admin only)
	authorized.GET("/users", a.adminOnly(a.handleGetUsers))
	authorized.POST("/users", a.adminOnly(a.handleCreateUser))
	authorized.PUT("/users/:id", a.adminOnly(a.handleUpdateUser))
	authorized.DELETE("/users/:id", a.adminOnly(a.handleDeleteUser))

	// Audit log APIs (admin only)
	authorized.GET("/audit-logs", a.adminOnly(a.handleGetAuditLogs))
	authorized.GET("/group-tokens", a.adminOnly(a.handleGetGroupTokens))
	authorized.PUT("/group-tokens", a.adminOnly(a.handleSetGroupToken))
	authorized.PUT("/group-tokens/*group", a.adminOnly(a.handleSetGroupToken))
	authorized.DELETE("/group-tokens", a.adminOnly(a.handleDeleteGroupToken))
	authorized.DELETE("/group-tokens/*group", a.adminOnly(a.handleDeleteGroupToken))
	authorized.GET("/backup", a.adminOnly(a.handleBackup))
	authorized.POST("/restore", a.adminOnly(a.handleRestore))

	r.POST("/signin", a.handleSignin)
	r.GET("/alive", a.handleAlive)
	r.GET("/ca.crt", a.handleDeviceCACert)
	r.GET("/install.sh", a.handleInstallScript)
	r.GET("/downloads/:filename", a.handleDownloadClient)

	r.NoRoute(a.handleFile)

	ln, err := net.Listen("tcp", cfg.AddrUser)
	if err != nil {
		return err
	}
	defer ln.Close()

	log.Info().Msgf("Listen users on: %s", ln.Addr().(*net.TCPAddr))

	defer func() {
		a.accessMu.Lock()
		defer a.accessMu.Unlock()
		for id := range a.access {
			a.revokeUser(id)
		}
	}()
	return srv.serveHTTP(ln, r)
}

func isLocalRequest(c *gin.Context) bool {
	addr, err := net.ResolveTCPAddr("tcp", c.Request.RemoteAddr)
	if err != nil || addr == nil || addr.IP == nil {
		return false
	}
	return addr.IP.IsLoopback()
}

type APIServer struct {
	accessMu      sync.RWMutex // Serializes login and permission mutations.
	access        map[int64]userAccess
	commandJobs   commandJobCache
	srv           *RttyServer
	sessions      cache.ICache
	loginAttempts cache.ICache
	root          http.FileSystem
	fh            http.Handler
	r             *gin.Engine
}

func (a *APIServer) auth(c *gin.Context) bool {
	a.accessMu.RLock()
	defer a.accessMu.RUnlock()
	cfg := &a.srv.cfg

	if !cfg.LocalAuth && isLocalRequest(c) {
		return true
	}

	sid, err := c.Cookie("sid")
	if err != nil {
		return false
	}
	val, ok := a.sessions.Get(sid)
	if !ok {
		return false
	}
	info, ok := val.(*SessionInfo)
	if !ok || info.ctx == nil || info.ctx.Err() != nil {
		a.sessions.Del(sid)
		return false
	}
	c.Set("session", info)
	c.Set("username", info.Username)
	c.Set("role", info.Role)
	c.Set("user_id", info.UserID)

	a.sessions.Expire(sid, httpSessionExpire)

	return true
}

// adminOnly wraps a handler to require admin role.
func (a *APIServer) adminOnly(handler gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !a.srv.cfg.LocalAuth && isLocalRequest(c) {
			handler(c)
			return
		}
		role, _ := c.Get("role")
		if role != "admin" {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		handler(c)
	}
}

// getSessionInfo returns the current session info from context.
func getSessionInfo(c *gin.Context) *SessionInfo {
	if val, ok := c.Get("session"); ok {
		return val.(*SessionInfo)
	}
	return nil
}

// requireGroup authorizes the operation itself, not just device discovery.
func (a *APIServer) requireGroup(c *gin.Context, group string) bool {
	if !a.srv.cfg.LocalAuth && isLocalRequest(c) {
		return true
	}
	session := getSessionInfo(c)
	if session != nil && session.ctx != nil && session.ctx.Err() != nil {
		c.AbortWithStatus(http.StatusUnauthorized)
		return false
	}
	if session != nil && (session.Role == "admin" || (a.srv.db != nil && a.srv.db.IsUserAllowedGroup(session.UserID, session.Role, group))) {
		return true
	}
	c.AbortWithStatus(http.StatusForbidden)
	return false
}

func (a *APIServer) callUserHookUrl(c *gin.Context) bool {
	cfg := &a.srv.cfg

	if cfg.UserHookUrl == "" {
		return true
	}

	upath := c.Request.URL.RawPath

	// Create HTTP request with original headers
	req, err := http.NewRequest("GET", cfg.UserHookUrl, nil)
	if err != nil {
		log.Error().Err(err).Msgf("create hook request for \"%s\" fail", upath)
		return false
	}

	// Copy all headers from original request
	for key, values := range c.Request.Header {
		lowerKey := strings.ToLower(key)
		if lowerKey == "upgrade" || lowerKey == "connection" || lowerKey == "accept-encoding" {
			continue
		}

		for _, value := range values {
			req.Header.Add(key, value)
		}
	}

	// Add custom headers for hook identification
	req.Header.Set("X-Rttys-Hook", "true")
	req.Header.Set("X-Original-Method", c.Request.Method)
	req.Header.Set("X-Original-URL", c.Request.URL.String())

	cli := &http.Client{
		Timeout: 3 * time.Second,
	}

	resp, err := cli.Do(req)
	if err != nil {
		log.Error().Err(err).Msgf("call user hook url for \"%s\" fail", upath)
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Error().Msgf("call user hook url for \"%s\", StatusCode: %d", upath, resp.StatusCode)
		return false
	}

	return true
}

func (a *APIServer) handleConnect(c *gin.Context) {
	if !a.requireGroup(c, c.Query("group")) {
		return
	}
	if !a.callUserHookUrl(c) {
		c.Status(http.StatusForbidden)
		return
	}

	if c.GetHeader("Upgrade") != "websocket" {
		group := c.Query("group")
		devid := c.Param("devid")
		if dev := a.srv.GetDevice(group, devid); dev == nil {
			c.Redirect(http.StatusFound, "/error/offline")
			return
		}

		url := "/rtty/" + devid

		if group != "" {
			url += "?group=" + group
		}

		c.Redirect(http.StatusFound, url)
	} else {
		handleUserConnection(a.srv, c)
	}
}

func (a *APIServer) handleCounts(c *gin.Context) {
	var allowed map[string]bool
	session := getSessionInfo(c)
	if session != nil && session.Role != "admin" && a.srv.db != nil {
		allowedGroups, err := a.srv.db.GetAllowedGroups(session.UserID, session.Role)
		if err != nil {
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		allowed = make(map[string]bool, len(allowedGroups))
		for _, g := range allowedGroups {
			allowed[g] = true
		}
	}

	count := 0

	a.srv.groups.Range(func(key, value any) bool {
		if allowed != nil && !allowed[key.(string)] {
			return true
		}
		count += int(value.(*DeviceGroup).count.Load())
		return true
	})

	c.JSON(http.StatusOK, gin.H{"count": count})
}

func (a *APIServer) handleGroups(c *gin.Context) {
	allGroups := []string{""}

	a.srv.groups.Range(func(key, value any) bool {
		if key != "" {
			allGroups = append(allGroups, key.(string))
		}
		return true
	})

	// Filter groups based on user permissions
	session := getSessionInfo(c)
	if session != nil && session.Role != "admin" && a.srv.db != nil {
		allowedGroups, err := a.srv.db.GetAllowedGroups(session.UserID, session.Role)
		if err != nil {
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		allowed := make(map[string]bool)
		for _, g := range allowedGroups {
			allowed[g] = true
		}
		filtered := make([]string, 0)
		for _, g := range allGroups {
			if allowed[g] {
				filtered = append(filtered, g)
			}
		}
		c.JSON(http.StatusOK, filtered)
		return
	}

	c.JSON(http.StatusOK, allGroups)
}

func (a *APIServer) handleDevs(c *gin.Context) {
	group := c.Query("group")

	// Check group permission for non-admin users
	session := getSessionInfo(c)
	if session != nil && session.Role != "admin" && a.srv.db != nil {
		if !a.srv.db.IsUserAllowedGroup(session.UserID, session.Role, group) {
			c.JSON(http.StatusOK, []*DeviceInfo{})
			return
		}
	}

	devs := make([]*DeviceInfo, 0)
	g := a.srv.GetGroup(group, false)

	if g == nil {
		c.JSON(http.StatusOK, devs)
		return
	}

	// Collect device IDs first for batch note query
	devids := make([]string, 0)
	g.devices.Range(func(key, value any) bool {
		devids = append(devids, key.(string))
		return true
	})

	// Get notes from database
	var notes map[string]string
	if a.srv.db != nil {
		notes = a.srv.db.GetDeviceNotes(group, devids)
	}

	g.devices.Range(func(key, value any) bool {
		dev := value.(*Device)

		info := &DeviceInfo{
			Group:     dev.group,
			ID:        dev.id,
			Desc:      dev.desc,
			Connected: uint32(time.Now().Unix() - dev.timestamp),
			Uptime:    dev.uptime.Load(),
			Proto:     dev.proto,
			IPaddr:    dev.conn.RemoteAddr().(*net.TCPAddr).IP.String(),
			TLS:       dev.tls,
		}

		if notes != nil {
			info.Note = notes[dev.id]
		}

		devs = append(devs, info)

		return true
	})

	c.JSON(http.StatusOK, devs)
}

func (a *APIServer) handleDev(c *gin.Context) {
	if !a.requireGroup(c, c.Query("group")) {
		return
	}
	if dev := a.srv.GetDevice(c.Query("group"), c.Param("devid")); dev != nil {
		info := &DeviceInfo{
			Group:     dev.group,
			ID:        dev.id,
			Desc:      dev.desc,
			Connected: uint32(time.Now().Unix() - dev.timestamp),
			Uptime:    dev.uptime.Load(),
			Proto:     dev.proto,
			IPaddr:    dev.conn.RemoteAddr().(*net.TCPAddr).IP.String(),
			TLS:       dev.tls,
		}
		if a.srv.db != nil {
			info.Note = a.srv.db.GetDeviceNote(dev.group, dev.id)
		}
		c.JSON(http.StatusOK, info)
	} else {
		c.Status(http.StatusNotFound)
	}
}

func (a *APIServer) handleCmd(c *gin.Context) {
	if !a.requireGroup(c, c.Query("group")) {
		return
	}
	if !a.callUserHookUrl(c) {
		c.Status(http.StatusForbidden)
		return
	}

	cmdInfo := &CommandReqInfo{}

	// Allow JSON escaping overhead, but do not accept unbounded request bodies.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024*1024)
	if err := c.ShouldBindJSON(cmdInfo); err != nil {
		cmdErrResp(c, rttyCmdErrInvalid)
		return
	}
	if code := commandValidationError(cmdInfo); code != 0 {
		cmdErrResp(c, code)
		return
	}

	devid := c.Param("devid")
	dev := a.srv.GetDevice(c.Query("group"), devid)
	if dev == nil {
		cmdErrResp(c, rttyCmdErrOffline)
		return
	}

	result := dev.handleCmdReq(c, cmdInfo)

	username := cmdInfo.Username
	if session := getSessionInfo(c); session != nil {
		username = session.Username
	}
	a.auditCommand(username, c.ClientIP(), dev.group, devid, cmdInfo.Cmd, result)
}

func (a *APIServer) auditCommand(username, ip, group, devid, cmd string, result []byte) {
	if a.srv.db != nil {
		type cmdDetail struct {
			Cmd    string `json:"cmd"`
			Stdout string `json:"stdout"`
			Stderr string `json:"stderr"`
		}
		d := cmdDetail{Cmd: cmd}

		if len(result) > 0 {
			var resp struct {
				Stdout string `json:"stdout"`
				Stderr string `json:"stderr"`
			}
			if jsoniter.Unmarshal(result, &resp) == nil {
				const maxResult = 4 * 1024
				stdout, _ := base64.StdEncoding.DecodeString(resp.Stdout)
				stderr, _ := base64.StdEncoding.DecodeString(resp.Stderr)
				if len(stdout) > maxResult {
					stdout = append(stdout[:maxResult], "..."...)
				}
				if len(stderr) > maxResult {
					stderr = append(stderr[:maxResult], "..."...)
				}
				d.Stdout = string(stdout)
				d.Stderr = string(stderr)
			}
		}

		detailJSON, _ := jsoniter.MarshalToString(d)
		a.srv.db.AddAuditLog(username, "cmd", devid, ip, detailJSON, group)
	}
}

func (a *APIServer) handleWeb(c *gin.Context) {
	httpProxyRedirect(a, c, c.Query("group"))
}

func (a *APIServer) handleWeb2(c *gin.Context) {
	group := c.Param("group")
	httpProxyRedirect(a, c, group)
}

func (a *APIServer) handleSignout(c *gin.Context) {
	a.accessMu.Lock()
	defer a.accessMu.Unlock()

	sid, err := c.Cookie("sid")
	if err != nil || !a.sessions.Exists(sid) {
		return
	}

	if val, ok := a.sessions.Get(sid); ok {
		if info, ok := val.(*SessionInfo); ok {
			if info.cancel != nil {
				info.cancel()
			}
			if a.srv.db != nil {
				a.srv.db.AddAuditLog(info.Username, "logout", "", c.ClientIP(), "")
			}
		}
	}

	a.sessions.Del(sid)

	c.Status(http.StatusOK)
}

func (a *APIServer) handleSignin(c *gin.Context) {
	type credentials struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}

	creds := credentials{}

	err := c.BindJSON(&creds)
	if err != nil {
		c.Status(http.StatusBadRequest)
		return
	}

	if a.srv.db == nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}

	ip := c.ClientIP()
	if val, ok := a.loginAttempts.Get(ip); ok {
		if val.(int) >= maxLoginAttempts {
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many login attempts, try again later"})
			return
		}
	}

	// Verify password outside accessMu so slow bcrypt hashing cannot block
	// authenticated API requests or HTTP proxy traffic.
	user, err := a.srv.db.AuthenticateUser(creds.Username, creds.Password)
	if err != nil {
		log.Error().Err(err).Msg("authenticate user failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	if user != nil {
		a.accessMu.Lock()
		// Re-check user state under accessMu in case an admin disabled, deleted,
		// or modified the user while bcrypt was running.
		current, err := a.srv.db.GetUser(user.ID)
		if err != nil {
			a.accessMu.Unlock()
			log.Error().Err(err).Msg("re-check user failed")
			c.Status(http.StatusInternalServerError)
			return
		}
		if current == nil || !current.Enabled || current.Username != user.Username {
			a.accessMu.Unlock()
			c.Status(http.StatusUnauthorized)
			return
		}

		a.loginAttempts.Del(ip)

		sid := utils.GenUniqueID()
		if a.access == nil {
			a.access = make(map[int64]userAccess)
		}
		access, ok := a.access[current.ID]
		if !ok {
			access.ctx, access.cancel = context.WithCancel(context.Background())
			a.access[current.ID] = access
		}
		ctx, cancel := context.WithCancel(access.ctx)
		info := &SessionInfo{
			ctx:      ctx,
			cancel:   cancel,
			UserID:   current.ID,
			Username: current.Username,
			Role:     current.Role,
		}

		a.sessions.Set(sid, info, cache.WithEx(httpSessionExpire))
		a.accessMu.Unlock()

		http.SetCookie(c.Writer, &http.Cookie{
			Name:     "sid",
			Value:    sid,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
		})

		if a.srv.db != nil {
			a.srv.db.AddAuditLog(current.Username, "login", "", c.ClientIP(), "")
		}

		c.JSON(http.StatusOK, gin.H{
			"username": current.Username,
			"role":     current.Role,
		})
		return
	}

	attempts := 1
	if val, ok := a.loginAttempts.Get(ip); ok {
		attempts = val.(int) + 1
	}
	a.loginAttempts.Set(ip, attempts, cache.WithEx(loginLockDuration))

	c.Status(http.StatusUnauthorized)
}

func (a *APIServer) handleAlive(c *gin.Context) {
	if !a.auth(c) {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}

	session := getSessionInfo(c)
	if session != nil {
		c.JSON(http.StatusOK, gin.H{
			"username": session.Username,
			"role":     session.Role,
		})
	} else {
		// local-auth=false and local request: treat as admin
		c.JSON(http.StatusOK, gin.H{
			"username": "",
			"role":     "admin",
		})
	}
}

// --- Device note handlers ---

func (a *APIServer) handleSetDeviceNote(c *gin.Context) {
	if !a.requireGroup(c, c.Query("group")) {
		return
	}
	if a.srv.db == nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}

	devid := c.Param("devid")

	var body struct {
		Note string `json:"note"`
	}

	if err := c.BindJSON(&body); err != nil {
		c.Status(http.StatusBadRequest)
		return
	}

	if err := a.srv.db.SetDeviceNote(c.Query("group"), devid, body.Note); err != nil {
		log.Error().Err(err).Msg("set device note failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	c.Status(http.StatusOK)
}

func (a *APIServer) handleGetDeviceNote(c *gin.Context) {
	if !a.requireGroup(c, c.Query("group")) {
		return
	}
	if a.srv.db == nil {
		c.JSON(http.StatusOK, gin.H{"note": ""})
		return
	}

	devid := c.Param("devid")
	note := a.srv.db.GetDeviceNote(c.Query("group"), devid)
	c.JSON(http.StatusOK, gin.H{"note": note})
}

// --- Device history handlers ---

func (a *APIServer) handleDeviceHistory(c *gin.Context) {
	if a.srv.db == nil {
		c.JSON(http.StatusOK, []DeviceHistory{})
		return
	}

	group := c.Query("group")
	specificGroup := c.Request.URL.Query().Has("group")

	// Filter by user permission
	session := getSessionInfo(c)
	if session != nil && session.Role != "admin" {
		if specificGroup && !a.srv.db.IsUserAllowedGroup(session.UserID, session.Role, group) {
			c.JSON(http.StatusOK, []DeviceHistory{})
			return
		}
	}

	history, err := a.srv.db.GetDeviceHistory(group)
	if err != nil {
		log.Error().Err(err).Msg("get device history failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	if history == nil {
		history = []DeviceHistory{}
	}

	if specificGroup && group == "" {
		ungrouped := make([]DeviceHistory, 0)
		for _, h := range history {
			if h.GroupName == "" {
				ungrouped = append(ungrouped, h)
			}
		}
		history = ungrouped
	}
	// Filter history for non-admin users when no specific group is requested
	if session != nil && session.Role != "admin" && !specificGroup {
		allowedGroups, err := a.srv.db.GetAllowedGroups(session.UserID, session.Role)
		if err != nil {
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		allowed := make(map[string]bool)
		for _, g := range allowedGroups {
			allowed[g] = true
		}
		filtered := make([]DeviceHistory, 0)
		for _, h := range history {
			if allowed[h.GroupName] {
				filtered = append(filtered, h)
			}
		}
		history = filtered
	}

	c.JSON(http.StatusOK, history)
}

func (a *APIServer) handleDeleteDeviceHistory(c *gin.Context) {
	if a.srv.db == nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}

	// Only admin (or local-auth=false loopback) can delete history
	if a.srv.cfg.LocalAuth || !isLocalRequest(c) {
		role, _ := c.Get("role")
		if role != "admin" {
			c.Status(http.StatusForbidden)
			return
		}
	}

	devid := c.Param("devid")
	if err := a.srv.db.DeleteDeviceHistory(c.Query("group"), devid); err != nil {
		log.Error().Err(err).Msg("delete device history failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	c.Status(http.StatusOK)
}

// --- User management handlers ---

func (a *APIServer) handleGetUsers(c *gin.Context) {
	if a.srv.db == nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}

	users, err := a.srv.db.GetUsers()
	if err != nil {
		log.Error().Err(err).Msg("get users failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	if users == nil {
		users = []DBUser{}
	}

	c.JSON(http.StatusOK, users)
}

func (a *APIServer) handleCreateUser(c *gin.Context) {
	if a.srv.db == nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}

	var body struct {
		Username string   `json:"username" binding:"required"`
		Password string   `json:"password" binding:"required"`
		Role     string   `json:"role"`
		Groups   []string `json:"groups"`
	}

	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "username and password are required"})
		return
	}

	if body.Username == "" || body.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "username and password are required"})
		return
	}

	if body.Username == "admin" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cannot create user with username 'admin'"})
		return
	}

	if body.Role == "" {
		body.Role = "user"
	}

	if body.Role != "admin" && body.Role != "user" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "role must be 'admin' or 'user'"})
		return
	}

	user, err := a.srv.db.CreateUser(body.Username, body.Password, body.Role, body.Groups)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			c.JSON(http.StatusConflict, gin.H{"error": "username already exists"})
			return
		}
		log.Error().Err(err).Msg("create user failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	c.JSON(http.StatusCreated, user)
}

func (a *APIServer) handleUpdateUser(c *gin.Context) {
	a.accessMu.Lock()
	defer a.accessMu.Unlock()
	if sessionRevoked(c) {
		return
	}
	if a.srv.db == nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}

	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.Status(http.StatusBadRequest)
		return
	}

	// Check if user exists
	user, err := a.srv.db.GetUser(id)
	if err != nil {
		log.Error().Err(err).Msg("get user failed")
		c.Status(http.StatusInternalServerError)
		return
	}
	if user == nil {
		c.Status(http.StatusNotFound)
		return
	}

	// Cannot modify admin user
	if user.Username == "admin" {
		c.JSON(http.StatusForbidden, gin.H{"error": "cannot modify admin user"})
		return
	}

	var body struct {
		Password string   `json:"password"`
		Role     string   `json:"role"`
		Enabled  *bool    `json:"enabled"`
		Groups   []string `json:"groups"`
	}

	if err := c.ShouldBindJSON(&body); err != nil {
		c.Status(http.StatusBadRequest)
		return
	}

	role := user.Role
	if body.Role != "" {
		if body.Role != "admin" && body.Role != "user" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "role must be 'admin' or 'user'"})
			return
		}
		role = body.Role
	}

	enabled := user.Enabled
	if body.Enabled != nil {
		enabled = *body.Enabled
	}

	if body.Groups == nil {
		body.Groups = user.Groups
	}
	// Revoke even if a multi-step database update subsequently fails.
	a.revokeUser(id)
	if err := a.srv.db.UpdateUser(id, body.Password, role, enabled, body.Groups); err != nil {
		log.Error().Err(err).Msg("update user failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	updated, _ := a.srv.db.GetUser(id)
	c.JSON(http.StatusOK, updated)
}

func (a *APIServer) handleDeleteUser(c *gin.Context) {
	a.accessMu.Lock()
	defer a.accessMu.Unlock()
	if sessionRevoked(c) {
		return
	}
	if a.srv.db == nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}

	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.Status(http.StatusBadRequest)
		return
	}

	// Check if user exists
	user, err := a.srv.db.GetUser(id)
	if err != nil {
		log.Error().Err(err).Msg("get user failed")
		c.Status(http.StatusInternalServerError)
		return
	}
	if user == nil {
		c.Status(http.StatusNotFound)
		return
	}

	// Cannot delete admin user
	if user.Username == "admin" {
		c.JSON(http.StatusForbidden, gin.H{"error": "cannot delete admin user"})
		return
	}

	a.revokeUser(id)
	if err := a.srv.db.DeleteUser(id); err != nil {
		log.Error().Err(err).Msg("delete user failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	c.Status(http.StatusOK)
}

func (a *APIServer) handleGetGroupTokens(c *gin.Context) {
	if a.srv.db == nil {
		c.JSON(http.StatusOK, map[string]string{})
		return
	}

	groupTokens, err := a.srv.db.GetAllGroupTokens()
	if err != nil {
		log.Error().Err(err).Msg("get group tokens failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	if groupTokens == nil {
		groupTokens = map[string]string{}
	}

	c.JSON(http.StatusOK, groupTokens)
}

func (a *APIServer) handleSetGroupToken(c *gin.Context) {
	if a.srv.db == nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}

	var body struct {
		Token string `json:"token"`
	}

	if err := c.BindJSON(&body); err != nil {
		c.Status(http.StatusBadRequest)
		return
	}

	group := strings.TrimPrefix(c.Param("group"), "/")
	if err := a.srv.db.SetGroupToken(group, body.Token); err != nil {
		log.Error().Err(err).Msg("set group token failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	c.Status(http.StatusOK)
}

func (a *APIServer) handleDeleteGroupToken(c *gin.Context) {
	if a.srv.db == nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}

	group := strings.TrimPrefix(c.Param("group"), "/")
	if err := a.srv.db.DeleteGroupToken(group); err != nil {
		log.Error().Err(err).Msg("delete group token failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	c.Status(http.StatusOK)
}

func (a *APIServer) handleBackup(c *gin.Context) {
	if a.srv.db == nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}

	users, err := a.srv.db.GetUsersForBackup()
	if err != nil {
		log.Error().Err(err).Msg("get backup users failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	deviceNotes, err := a.srv.db.GetAllDeviceNotes()
	if err != nil {
		log.Error().Err(err).Msg("get backup device notes failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	deviceHistory, err := a.srv.db.GetDeviceHistory("")
	if err != nil {
		log.Error().Err(err).Msg("get backup device history failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	groupTokens, err := a.srv.db.GetAllGroupTokens()
	if err != nil {
		log.Error().Err(err).Msg("get backup group tokens failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	if users == nil {
		users = []BackupUser{}
	}
	if deviceNotes == nil {
		deviceNotes = []DeviceNote{}
	}
	if deviceHistory == nil {
		deviceHistory = []DeviceHistory{}
	}
	if groupTokens == nil {
		groupTokens = map[string]string{}
	}

	backup := BackupData{
		FormatVersion: 2,
		Version:       RttysVersion,
		Timestamp:     time.Now().UTC().Format(time.RFC3339),
		Users:         users,
		DeviceNotes:   deviceNotes,
		DeviceHistory: deviceHistory,
		GroupTokens:   groupTokens,
	}

	data, err := jsoniter.Marshal(backup)
	if err != nil {
		log.Error().Err(err).Msg("marshal backup failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	filename := fmt.Sprintf("rttys-backup-%s.json", time.Now().UTC().Format("20060102-150405"))
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	c.Data(http.StatusOK, "application/json", data)
}

func (a *APIServer) handleRestore(c *gin.Context) {
	a.accessMu.Lock()
	defer a.accessMu.Unlock()
	if sessionRevoked(c) {
		return
	}
	if a.srv.db == nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}

	const maxBackupSize = 32 * 1024 * 1024
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBackupSize)

	var (
		data    BackupData
		content []byte
		detail  = "manual"
		err     error
	)

	if strings.HasPrefix(c.GetHeader("Content-Type"), gin.MIMEJSON) {
		content, err = io.ReadAll(c.Request.Body)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid backup file"})
			return
		}
	} else {
		fileHeader, fileErr := c.FormFile("file")
		if fileErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid backup file"})
			return
		}

		detail = fileHeader.Filename

		file, openErr := fileHeader.Open()
		if openErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid backup file"})
			return
		}
		defer file.Close()

		content, err = io.ReadAll(file)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid backup file"})
			return
		}
	}

	if err := jsoniter.Unmarshal(content, &data); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid backup file"})
		return
	}

	if data.Version == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing version field"})
		return
	}

	if err := a.srv.db.RestoreBackup(&data); err != nil {
		log.Error().Err(err).Msg("restore backup failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	for id := range a.access {
		a.revokeUser(id)
	}
	restoredUsers := 0
	for _, user := range data.Users {
		if user.Username != "admin" {
			restoredUsers++
		}
	}

	if session := getSessionInfo(c); session != nil {
		a.srv.db.AddAuditLog(session.Username, "restore", "", c.ClientIP(), detail)
	}

	c.JSON(http.StatusOK, gin.H{
		"restored": gin.H{
			"users":          restoredUsers,
			"device_notes":   len(data.DeviceNotes),
			"device_history": len(data.DeviceHistory),
			"group_tokens":   len(data.GroupTokens),
		},
	})
}

// isStaticAsset returns true for static resource files (JS, CSS, images, fonts, favicon).
func isStaticAsset(upath string) bool {
	return strings.HasPrefix(upath, "/assets/") ||
		upath == "/favicon.ico" ||
		strings.HasSuffix(upath, ".js") ||
		strings.HasSuffix(upath, ".css") ||
		strings.HasSuffix(upath, ".png") ||
		strings.HasSuffix(upath, ".svg") ||
		strings.HasSuffix(upath, ".ico") ||
		strings.HasSuffix(upath, ".woff") ||
		strings.HasSuffix(upath, ".woff2") ||
		strings.HasSuffix(upath, ".ttf")
}

func (a *APIServer) handleFile(c *gin.Context) {
	upath := path.Clean(c.Request.URL.Path)
	root := a.root

	// Static assets (JS/CSS/images/fonts) are always served — the login page needs them.
	// HTML pages (SPA routes) require authentication; unauthenticated users get redirected to /login.
	if !isStaticAsset(upath) {
		if !a.auth(c) {
			// Serve index.html for /login so the SPA login page works
			if upath == "/login" {
				c.Request.URL.Path = "/"
				a.fh.ServeHTTP(c.Writer, c.Request)
				return
			}
			c.Redirect(http.StatusFound, "/login")
			return
		}
	}

	if strings.HasSuffix(upath, ".js") || strings.HasSuffix(upath, ".css") {
		if strings.Contains(c.Request.Header.Get("Accept-Encoding"), "gzip") {
			f, err := root.Open(upath + ".gz")
			if err == nil {
				f.Close()

				c.Request.URL.Path += ".gz"

				if strings.HasSuffix(upath, ".js") {
					c.Writer.Header().Set("Content-Type", "application/javascript")
				} else if strings.HasSuffix(upath, ".css") {
					c.Writer.Header().Set("Content-Type", "text/css")
				}

				c.Writer.Header().Set("Content-Encoding", "gzip")
			}
		}
	} else if upath != "/" {
		f, err := root.Open(upath)
		if err != nil {
			c.Request.URL.Path = "/"
			a.r.HandleContext(c)
			return
		}
		defer f.Close()
	}

	a.fh.ServeHTTP(c.Writer, c.Request)
}

func (a *APIServer) handleGetAuditLogs(c *gin.Context) {
	if a.srv.db == nil {
		c.JSON(http.StatusOK, gin.H{"list": []AuditLog{}, "total": 0})
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))

	f := AuditLogFilter{
		Username:  c.Query("username"),
		Action:    c.Query("action"),
		DevID:     c.Query("devid"),
		StartTime: c.Query("start_time"),
		EndTime:   c.Query("end_time"),
		Page:      page,
		PageSize:  pageSize,
	}

	logs, total, err := a.srv.db.GetAuditLogs(f)
	if err != nil {
		log.Error().Err(err).Msg("get audit logs failed")
		c.Status(http.StatusInternalServerError)
		return
	}

	if logs == nil {
		logs = []AuditLog{}
	}

	c.JSON(http.StatusOK, gin.H{"list": logs, "total": total})
}
