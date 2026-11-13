package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/fanjindong/go-cache"
	"github.com/gin-gonic/gin"
)

func newTestDatabase(t *testing.T) *Database {
	t.Helper()
	d, err := InitDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

func TestNotesRequireGroupPermission(t *testing.T) {
	d := newTestDatabase(t)
	u, err := d.CreateUser("restricted", "password", "user", []string{"allowed"})
	if err != nil {
		t.Fatal(err)
	}
	a := &APIServer{srv: &RttyServer{db: d}}
	for _, handler := range []gin.HandlerFunc{a.handleGetDeviceNote, a.handleSetDeviceNote} {
		c, w := commandTestContext("/dev/test/note?group=denied")
		c.Set("session", &SessionInfo{UserID: u.ID, Role: "user"})
		handler(c)
		if w.Code != http.StatusForbidden {
			t.Fatalf("want 403, got %d", w.Code)
		}
	}
}

func TestUserUpdateRevokesSessions(t *testing.T) {
	for _, action := range []string{"disable", "demote", "password", "groups", "delete"} {
		t.Run(action, func(t *testing.T) {
			d := newTestDatabase(t)
			u, err := d.CreateUser("operator", "password", "admin", []string{"a"})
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
			body := map[string]string{"disable": `{"enabled":false}`, "demote": `{"role":"user"}`, "password": `{"password":"new"}`, "groups": `{"groups":["b"]}`, "delete": `{}`}[action]
			c, _ = commandTestContext("/users/1")
			c.Params = gin.Params{{Key: "id", Value: strconv.FormatInt(u.ID, 10)}}
			c.Request = httptest.NewRequest("PUT", "/users/1", strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			if action == "delete" {
				a.handleDeleteUser(c)
			} else {
				a.handleUpdateUser(c)
			}
			if c.Writer.Status() != http.StatusOK {
				t.Fatalf("user mutation failed: %d", c.Writer.Status())
			}
			c, _ = commandTestContext("/alive")
			c.Request.AddCookie(cookies[0])
			if a.auth(c) {
				t.Fatal("old session still authorized")
			}
			password := "password"
			if action == "password" {
				password = "new"
			}
			c, w = commandTestContext("/signin")
			c.Request.Body = io.NopCloser(strings.NewReader(`{"username":"operator","password":"` + password + `"}`))
			a.handleSignin(c)
			if action == "disable" || action == "delete" {
				if c.Writer.Status() != http.StatusUnauthorized {
					t.Fatalf("deleted/disabled user signed in: %d", c.Writer.Status())
				}
			} else {
				fresh := w.Result().Cookies()
				if w.Code != http.StatusOK || len(fresh) == 0 {
					t.Fatal("new login failed after revocation")
				}
				c, _ = commandTestContext("/alive")
				c.Request.AddCookie(fresh[0])
				if !a.auth(c) {
					t.Fatal("new session inherited revoked generation")
				}
				if action == "demote" && getSessionInfo(c).Role != "user" {
					t.Fatal("new session retained admin role")
				}
			}
		})
	}
}
