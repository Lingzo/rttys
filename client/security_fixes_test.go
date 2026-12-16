/* SPDX-License-Identifier: MIT */

package main

import (
	"context"
	"testing"
	"time"

	"github.com/valyala/bytebufferpool"
)

func TestLimitedBufferCapsMemory(t *testing.T) {
	b := &limitedBuffer{limit: 16}
	for range 10 {
		if _, err := b.Write([]byte("1234567890")); err != nil {
			t.Fatal(err)
		}
	}
	if !b.overflow {
		t.Fatal("expected overflow flag to be set")
	}
	if b.buf.Len() != 16 {
		t.Fatalf("expected buffer len 16, got %d", b.buf.Len())
	}
}

func TestHttpConnEnqueueDoesNotBlockWhenFull(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &RttyHttpConn{
		data:   make(chan *bytebufferpool.ByteBuffer, 1),
		ctx:    ctx,
		cancel: cancel,
	}
	c.active.Store(time.Now().Add(httpTimeOut).Unix())

	bb1 := bytebufferpool.Get()
	bb1.WriteString("first")
	c.enqueue(bb1)

	bb2 := bytebufferpool.Get()
	bb2.WriteString("second")

	done := make(chan struct{})
	go func() {
		c.enqueue(bb2)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("enqueue blocked when queue was full")
	}

	if ctx.Err() == nil {
		t.Fatal("expected slow HTTP connection to be cancelled when queue overflowed")
	}
	c.drain()
}
