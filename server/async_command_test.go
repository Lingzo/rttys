package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/zhaojh329/rttys/v5/proto"
)

func TestAsyncCommandSurvivesRequestCancellation(t *testing.T) {
	a := &APIServer{srv: &RttyServer{}}
	dev := &Device{id: "test", group: "default", ctx: context.Background()}
	if !a.srv.AddDevice(dev) {
		t.Fatal("device not added")
	}
	sent := make(chan string, 2)
	dev.msg = proto.NewMsgReaderWriter(proto.RoleRttys, commandTestConn{write: func(b []byte) (int, error) {
		sent <- string(bytes.Split(b[3:], []byte{0})[2])
		return len(b), nil
	}})
	const id = "00000000000000000000000000000001"
	submit := func() (int, context.CancelFunc) {
		c, w := commandTestContext("/cmd-jobs/test?group=default")
		c.Request.Header.Set("X-Command-Submission", id)
		ctx, cancel := context.WithCancel(c.Request.Context())
		c.Request = c.Request.WithContext(ctx)
		c.Set("session", &SessionInfo{Role: "admin", UserID: 1})
		a.submitCommandJob(c)
		return w.Code, cancel
	}
	code, cancel := submit()
	cancel()
	if code != http.StatusAccepted {
		t.Fatalf("submission status = %d", code)
	}
	t.Cleanup(a.srv.work.Wait)
	select {
	case token := <-sent:
		if err := handleCmdMsg(dev, []byte(fmt.Sprintf(`{"token":%q,"attrs":{"code":0}}`, token))); err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("command not sent")
	}
	a.srv.work.Wait()
	c, w := commandTestContext("/cmd-jobs/" + id)
	c.Params = gin.Params{{Key: "job", Value: id}}
	c.Set("session", &SessionInfo{Role: "admin", UserID: 1})
	a.getCommandJob(c)
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"state":"completed"`)) {
		t.Fatalf("result not saved: %d %s", w.Code, w.Body)
	}
	c, _ = commandTestContext("/cmd-jobs/" + id)
	c.Params = gin.Params{{Key: "job", Value: id}}
	c.Set("session", &SessionInfo{Role: "admin", UserID: 2})
	a.getCommandJob(c)
	if c.Writer.Status() != 404 {
		t.Fatalf("other account can read job: %d", c.Writer.Status())
	}
	code, cancel = submit()
	cancel()
	if code != http.StatusConflict {
		t.Fatalf("duplicate status = %d", code)
	}
	select {
	case <-sent:
		t.Fatal("command resent")
	default:
	}
}

func TestAsyncCommandDisconnectAfterDispatchIsUnknown(t *testing.T) {
	a := &APIServer{srv: &RttyServer{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dev := &Device{id: "test", ctx: ctx}
	if !a.srv.AddDevice(dev) {
		t.Fatal("device not added")
	}
	writes := 0
	dev.msg = proto.NewMsgReaderWriter(proto.RoleRttys, commandTestConn{write: func(b []byte) (int, error) {
		writes++
		cancel()
		return len(b), nil
	}})
	key := commandJobKey{id: "job"}
	job := commandJob{ID: key.id, Device: dev.id, State: "pending"}
	a.commandJobs.jobs = map[commandJobKey]commandJob{key: job}
	a.commandJobs.running = 1
	a.runCommandJob(key, job, nil, "", &CommandReqInfo{Username: "root", Cmd: "true"})
	stored := a.commandJobs.jobs[key]
	if stored.State != "unknown" || stored.Reason != "offline" || writes != 1 {
		t.Fatalf("want one dispatch and unknown outcome; got %+v, %d writes", stored, writes)
	}
}

func TestCommandJobCacheExpiresOnlyTerminalJobs(t *testing.T) {
	now := time.Now()
	live := commandJobKey{id: "live"}
	fresh := commandJobKey{id: "fresh"}
	expired := commandJobKey{id: "expired"}
	cache := commandJobCache{jobs: map[commandJobKey]commandJob{
		live:    {Created: now.Add(-2 * time.Hour), State: "pending"},
		fresh:   {State: "completed", expires: now.Add(time.Minute)},
		expired: {State: "unknown", expires: now},
	}}
	cache.prune(now)
	if len(cache.jobs) != 2 || cache.jobs[live].State != "pending" || cache.jobs[fresh].State != "completed" {
		t.Fatalf("unexpected jobs after expiry: %+v", cache.jobs)
	}
}
