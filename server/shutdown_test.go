package main

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestShutdownClosesConnectionsAndWaitsForCleanup(t *testing.T) {
	srv := &RttyServer{}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tracked, err := srv.trackListener(ln)
	if err != nil {
		t.Fatal(err)
	}
	defer tracked.Close()
	cleaned := make(chan struct{})
	if !srv.beginWork() {
		t.Fatal("server rejected initial work")
	}
	go func() {
		defer srv.work.Done()
		c, err := tracked.Accept()
		if err == nil {
			defer c.Close()
			c.Read(make([]byte, 1))
		}
		close(cleaned)
	}()
	peer, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-cleaned:
	default:
		t.Fatal("shutdown returned before cleanup")
	}
	if srv.beginWork() {
		srv.work.Done()
		t.Fatal("shutdown accepted new work")
	}
	next, err := net.DialTimeout("tcp", ln.Addr().String(), time.Second)
	if err == nil {
		next.Close()
		t.Fatal("listener survived shutdown")
	}
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatal("repeated shutdown:", err)
	}
}
