package main

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/valyala/bytebufferpool"
)

func TestHttpLoopExitsOnCancel(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	ctx, cancel := context.WithCancel(context.Background())
	c := &RttyHttpConn{ctx: ctx, cancel: cancel, conn: a, data: make(chan *bytebufferpool.ByteBuffer, 1)}
	done := make(chan struct{})
	go func() { c.loop(); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("HTTP cleanup stuck draining unclosed channel")
	}
}
