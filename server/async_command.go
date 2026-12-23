/* SPDX-License-Identifier: MIT */

package main

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	commandJobTTL         = time.Hour
	commandJobWait        = 40 * time.Second
	maxCommandJobs        = 256
	maxRunningCommandJobs = 32
	// Reserve at most one protocol frame per job: less than 16 MiB of results.
	maxCommandJobResult = 65535
)

type commandJobOwner struct {
	userID   int64
	username string
	local    bool
}

type commandJobKey struct {
	owner commandJobOwner
	id    string
}

type commandJob struct {
	ID      string          `json:"id"`
	Device  string          `json:"device"`
	Group   string          `json:"group"`
	Created time.Time       `json:"created"`
	State   string          `json:"state"`
	Reason  string          `json:"reason,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	expires time.Time
}

type commandJobCache struct {
	mu      sync.Mutex
	jobs    map[commandJobKey]commandJob
	running int
}

func commandOwner(session *SessionInfo) commandJobOwner {
	if session == nil {
		return commandJobOwner{local: true}
	}
	return commandJobOwner{userID: session.UserID, username: session.Username}
}

// Callers either passed requireGroup or derive the owner from an authenticated request.
func (a *APIServer) mayRunCommandJob(session *SessionInfo, group string) bool {
	return session == nil || ((session.ctx == nil || session.ctx.Err() == nil) &&
		(session.Role == "admin" || (a.srv.db != nil && a.srv.db.IsUserAllowedGroup(session.UserID, session.Role, group))))
}

func (a *APIServer) submitCommandJob(c *gin.Context) {
	group, device := c.Query("group"), c.Param("devid")
	if !a.requireGroup(c, group) {
		return
	}
	id := c.GetHeader("X-Command-Submission")
	if _, err := hex.DecodeString(id); len(id) != 32 || err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid submission ID"})
		return
	}
	if !a.callUserHookUrl(c) {
		c.Status(http.StatusForbidden)
		return
	}
	var info CommandReqInfo
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024*1024)
	if c.ShouldBindJSON(&info) != nil || commandValidationError(&info) != 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid command"})
		return
	}
	if a.srv.GetDevice(group, device) == nil {
		c.JSON(http.StatusConflict, gin.H{"error": "device offline", "notAccepted": true})
		return
	}
	session := getSessionInfo(c)
	key := commandJobKey{commandOwner(session), id}
	job := commandJob{ID: id, Device: device, Group: group, Created: time.Now(), State: "pending"}
	cache := &a.commandJobs
	cache.mu.Lock()
	cache.prune(job.Created)
	if _, ok := cache.jobs[key]; ok {
		cache.mu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"error": "submission already accepted"})
		return
	}
	if len(cache.jobs) >= maxCommandJobs || cache.running >= maxRunningCommandJobs || !a.srv.beginWork() {
		cache.mu.Unlock()
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "command capacity unavailable", "notAccepted": true})
		return
	}
	if cache.jobs == nil {
		cache.jobs = make(map[commandJobKey]commandJob)
	}
	cache.jobs[key] = job
	cache.running++
	cache.mu.Unlock()
	ip := c.ClientIP()
	go func() {
		defer a.srv.work.Done()
		a.runCommandJob(key, job, session, ip, &info)
	}()
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusAccepted, job)
}

func (a *APIServer) runCommandJob(key commandJobKey, job commandJob, session *SessionInfo, ip string, info *CommandReqInfo) {
	job.State, job.Reason = "not_sent", "offline"
	defer func() {
		job.expires = time.Now().Add(commandJobTTL)
		cache := &a.commandJobs
		cache.mu.Lock()
		cache.jobs[key] = job
		cache.running--
		cache.mu.Unlock()
		// Release memory even if nobody visits the history again. A reused key
		// must not be removed by a timer for an earlier job.
		expires := job.expires
		time.AfterFunc(time.Until(expires), func() {
			cache.mu.Lock()
			defer cache.mu.Unlock()
			if cache.jobs[key].expires == expires {
				delete(cache.jobs, key)
			}
		})
	}()
	stopped := a.srv.stopChannel()
	select {
	case <-stopped:
		job.Reason = "shutdown"
		return
	default:
	}
	a.accessMu.RLock()
	allowed := a.mayRunCommandJob(session, job.Group)
	a.accessMu.RUnlock()
	if !allowed {
		job.Reason = "permission"
		return
	}
	dev := a.srv.GetDevice(job.Group, job.Device)
	if dev == nil || dev.ctx.Err() != nil {
		return
	}
	job.State, job.Reason = "unknown", "offline"
	username := info.Username
	if session != nil {
		username = session.Username
	}
	// Keep the existing execution audit, but do not persist asynchronous output.
	defer a.auditCommand(username, ip, job.Group, job.Device, info.Cmd, nil)
	req, cleanup, err := dev.sendCommand(info)
	defer cleanup()
	if err != nil {
		return
	}
	timer := time.NewTimer(commandJobWait)
	defer timer.Stop()
	var result json.RawMessage
	select {
	case result = <-req.result:
	case <-timer.C:
		job.Reason = "timeout"
	case <-dev.ctx.Done():
	case <-stopped:
		job.Reason = "shutdown"
	}
	// Prefer a reply already delivered before a simultaneous disconnect/timeout.
	if result == nil {
		select {
		case result = <-req.result:
		default:
		}
	}
	if len(result) > maxCommandJobResult {
		job.Reason = "output_limit"
		return
	}
	if result != nil {
		job.State, job.Reason, job.Result = "completed", "", result
	}
}

func (cache *commandJobCache) prune(now time.Time) {
	for key, job := range cache.jobs {
		if !job.expires.IsZero() && !now.Before(job.expires) {
			delete(cache.jobs, key)
		}
	}
}

func (a *APIServer) getCommandJob(c *gin.Context) {
	session := getSessionInfo(c)
	if sessionRevoked(c) {
		return
	}
	key := commandJobKey{commandOwner(session), c.Param("job")}
	cache := &a.commandJobs
	cache.mu.Lock()
	cache.prune(time.Now())
	job, ok := cache.jobs[key]
	cache.mu.Unlock()
	if !ok || !a.mayRunCommandJob(session, job.Group) {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, job)
}

func (a *APIServer) listCommandJobs(c *gin.Context) {
	session := getSessionInfo(c)
	if sessionRevoked(c) {
		return
	}
	owner := commandOwner(session)
	cache := &a.commandJobs
	cache.mu.Lock()
	cache.prune(time.Now())
	jobs := make([]commandJob, 0)
	for key, job := range cache.jobs {
		if key.owner == owner {
			job.Result = nil
			jobs = append(jobs, job)
		}
	}
	cache.mu.Unlock()
	groups := make(map[string]bool)
	visible := jobs[:0]
	for _, job := range jobs {
		allowed, checked := groups[job.Group]
		if !checked {
			allowed = a.mayRunCommandJob(session, job.Group)
			groups[job.Group] = allowed
		}
		if allowed {
			visible = append(visible, job)
		}
	}
	sort.Slice(visible, func(i, j int) bool { return visible[i].Created.After(visible[j].Created) })
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, visible)
}
