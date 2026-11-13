package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/zhaojh329/rttys/v5/proto"
)

func TestCommandConcurrentReplyAndDisconnect(t *testing.T) {
	for range 100 {
		ctx, cancel := context.WithCancel(context.Background())
		dev := &Device{id: "test", ctx: ctx}
		c, w := commandTestContext("/cmd/test")
		done := make(chan error, 1)
		dev.msg = proto.NewMsgReaderWriter(proto.RoleRttys, commandTestConn{write: func(b []byte) (int, error) {
			parts := bytes.Split(b[3:], []byte{0})
			reply := []byte(fmt.Sprintf(`{"token":%q,"attrs":{"code":0}}`, parts[2]))
			go func() { done <- handleCmdMsg(dev, reply) }()
			cancel()
			return len(b), nil
		}})
		dev.handleCmdReq(c, &CommandReqInfo{Username: "root", Cmd: "true"})
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		cancel()
		var response map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatalf("response must be single JSON: %s", w.Body.String())
		}
		if response["code"] != float64(0) && response["err"] != float64(rttyCmdErrOffline) {
			t.Fatalf("unexpected response %v", response)
		}
		dev.commands.Range(func(_, _ any) bool { t.Error("pending request leaked"); return true })
	}
}
