package main

import (
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/zhaojh329/rtty-go/proto"
)

func TestConcurrentSessionCleanup(t *testing.T) {
	for i := 0; i < 50; i++ {
		cli := &RttyClient{ntty: 2}
		first := &TermSession{cli: cli, sid: "a"}
		second := &TermSession{cli: cli, sid: "b"}
		cli.sessions.Store("a", first)
		cli.sessions.Store("b", second)
		var wg sync.WaitGroup
		for _, f := range []func(){cli.Close, func() { first.close(cli) }, func() { handleLogoutMsg(cli, []byte("b")) }} {
			wg.Add(1)
			go func(f func()) { defer wg.Done(); f() }(f)
		}
		wg.Wait()
		if cli.ntty != 0 {
			t.Fatalf("count after cleanup: %d", cli.ntty)
		}
		cli.sessions.Range(func(_, _ any) bool { t.Error("session leaked"); return true })
		// A delayed session goroutine must not recreate its idle timer after close.
		first.Run(cli)
		if first.timer != nil {
			t.Fatal("closed session resurrected timer")
		}
		if err := cli.WriteMsg(proto.MsgTypeHeartbeat); !errors.Is(err, net.ErrClosed) {
			t.Fatalf("late write: %v", err)
		}
	}
}

func TestCloseClosesTransport(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	cli := &RttyClient{conn: a}
	cli.Close()
	b.SetReadDeadline(time.Now().Add(time.Second))
	_, err := b.Read(make([]byte, 1))
	if err == nil {
		t.Fatal("transport still open")
	}
	if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("Close left transport open")
	}
}

func TestCloseInterruptsHeartbeatWrite(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	cli := &RttyClient{conn: a, cfg: Config{heartbeat: 0}, msg: proto.NewMsgReaderWriter(proto.RoleRtty, a)}
	cli.startHeartbeat()
	b.SetReadDeadline(time.Now().Add(time.Second))
	// Read only the frame header, leaving the heartbeat body blocked in Write.
	if _, err := io.ReadFull(b, make([]byte, 3)); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { cli.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Close blocked behind heartbeat write")
	}
	cli.mu.Lock()
	defer cli.mu.Unlock()
	if !cli.closed || cli.heartbeatTimer != nil {
		t.Fatal("heartbeat timer survived close")
	}
}

func TestHeartbeatCloseDoesNotRace(t *testing.T) {
	for i := 0; i < 50; i++ {
		a, b := net.Pipe()
		cli := &RttyClient{conn: a, cfg: Config{heartbeat: 0}, msg: proto.NewMsgReaderWriter(proto.RoleRtty, a)}
		go io.Copy(io.Discard, b)
		cli.startHeartbeat()
		cli.Close()
		a.Close()
		b.Close()
	}
}
