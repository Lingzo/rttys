package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/zhaojh329/rttys/v5/proto"
)

type commandTestConn struct {
	net.Conn
	write func([]byte) (int, error)
}

func (c commandTestConn) Write(b []byte) (int, error) { return c.write(b) }

func commandTestContext(url string) (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, url, strings.NewReader(`{"cmd":"sh","username":"root","params":["-c","true"]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "devid", Value: "test"}}
	return c, w
}

func TestDeviceEntrypointsDenyOtherGroups(t *testing.T) {
	db, err := InitDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	user, err := db.CreateUser("restricted", "password", "user", []string{"allowed"})
	if err != nil {
		t.Fatal(err)
	}
	a := &APIServer{srv: &RttyServer{db: db}}
	for name, handler := range map[string]gin.HandlerFunc{"command": a.handleCmd, "terminal": a.handleConnect, "device": a.handleDev, "proxy": a.handleWeb, "proxy2": a.handleWeb2} {
		t.Run(name, func(t *testing.T) {
			c, w := commandTestContext("/cmd/test?group=denied")
			c.Set("session", &SessionInfo{UserID: user.ID, Role: "user", Username: "restricted"})
			c.Params = append(c.Params, gin.Param{Key: "group", Value: "denied"})
			handler(c)
			if w.Code != http.StatusForbidden {
				t.Fatalf("want 403, got %d: %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestCommandImmediateReplyIsNotLost(t *testing.T) {
	c, w := commandTestContext("/cmd/test?wait=1")
	dev := &Device{id: "test", ctx: context.Background()}
	conn := commandTestConn{write: func(b []byte) (int, error) {
		parts := bytes.Split(b[3:], []byte{0})
		reply := []byte(fmt.Sprintf(`{"token":%q,"attrs":{"code":0,"stdout":"b2s="}}`, parts[2]))
		if err := handleCmdMsg(dev, reply); err != nil {
			t.Error(err)
		}
		return len(b), nil
	}}
	dev.msg = proto.NewMsgReaderWriter(proto.RoleRttys, conn)
	dev.handleCmdReq(c, &CommandReqInfo{Username: "root", Cmd: "sh", Params: []string{"-c", "true"}})
	var response map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("invalid response: %s", w.Body.String())
	}
	if response["code"] != float64(0) {
		t.Fatalf("immediate result lost: %s", w.Body.String())
	}
	dev.commands.Range(func(_, _ any) bool { t.Error("pending request leaked"); return true })
}

func TestCommandTimeoutWritesOneResponse(t *testing.T) {
	var reply []byte
	c, w := commandTestContext("/cmd/test?wait=1")
	dev := &Device{id: "test", ctx: context.Background()}
	dev.msg = proto.NewMsgReaderWriter(proto.RoleRttys, commandTestConn{write: func(b []byte) (int, error) {
		parts := bytes.Split(b[3:], []byte{0})
		reply = []byte(fmt.Sprintf(`{"token":%q,"attrs":{"code":0}}`, parts[2]))
		return len(b), nil
	}})
	dev.handleCmdReq(c, &CommandReqInfo{Username: "root", Cmd: "true"})
	var response map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("want one JSON response, got %s", w.Body.String())
	}
	if response["err"] != float64(rttyCmdErrTimeout) {
		t.Fatalf("want timeout, got %v", response)
	}
	before := w.Body.String()
	if err := handleCmdMsg(dev, reply); err != nil {
		t.Fatal(err)
	}
	if w.Body.String() != before {
		t.Fatal("late reply wrote to a finished HTTP response")
	}
}
