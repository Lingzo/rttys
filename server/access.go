/* SPDX-License-Identifier: MIT */

package main

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
)

func sessionRevoked(c *gin.Context) bool {
	info := getSessionInfo(c)
	if info != nil && info.ctx != nil && info.ctx.Err() != nil {
		c.AbortWithStatus(http.StatusUnauthorized)
		return true
	}
	return false
}

// revokeUser is called under accessMu. Cancelling a generation also closes
// connections whose login cookie has already expired from the session cache.
func (a *APIServer) revokeUser(id int64) {
	if access, ok := a.access[id]; ok {
		access.cancel()
		delete(a.access, id)
	}
	if a.sessions != nil {
		for sid, val := range a.sessions.ToMap() {
			if info, ok := val.(*SessionInfo); ok && info.UserID == id {
				if info.cancel != nil {
					info.cancel()
				}
				a.sessions.Del(sid)
			}
		}
	}
}

// bindSession closes a resource on logout or permission changes. AfterFunc also
// handles revocation racing with connection creation.
func bindSession(info *SessionInfo, close func()) func() bool {
	if info == nil || info.ctx == nil {
		return func() bool { return true }
	}
	return context.AfterFunc(info.ctx, close)
}
