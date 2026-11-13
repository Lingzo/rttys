/* SPDX-License-Identifier: MIT */

package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
)

// lifecycle prevents new work from being admitted once shutdown starts. All
// admitted handlers finish before the database is closed by RunContext.
type lifecycle struct {
	lifeMu        sync.Mutex
	stopping      bool
	listeners     map[*trackedListener]struct{}
	connections   map[*trackedConn]struct{}
	stopped       chan struct{}
	work          sync.WaitGroup
	serviceErrors chan error
}

func (srv *RttyServer) isStopping() bool {
	srv.lifeMu.Lock()
	defer srv.lifeMu.Unlock()
	return srv.stopping
}

func (srv *RttyServer) beginWork() bool {
	srv.lifeMu.Lock()
	defer srv.lifeMu.Unlock()
	if srv.stopping {
		return false
	}
	srv.work.Add(1)
	return true
}

func (srv *RttyServer) stopChannel() <-chan struct{} {
	srv.lifeMu.Lock()
	defer srv.lifeMu.Unlock()
	if srv.stopped == nil {
		srv.stopped = make(chan struct{})
	}
	return srv.stopped
}

func (srv *RttyServer) startService(service func()) {
	if !srv.beginWork() {
		return
	}
	go func() { defer srv.work.Done(); service() }()
}

func (srv *RttyServer) reportServiceError(err error) {
	if err == nil || errors.Is(err, net.ErrClosed) || errors.Is(err, http.ErrServerClosed) {
		return
	}
	select {
	case srv.serviceErrors <- err:
	default:
	}
}

func (srv *RttyServer) trackListener(ln net.Listener) (net.Listener, error) {
	srv.lifeMu.Lock()
	defer srv.lifeMu.Unlock()
	if srv.stopping {
		ln.Close()
		return nil, net.ErrClosed
	}
	if srv.listeners == nil {
		srv.listeners = make(map[*trackedListener]struct{})
	}
	tracked := &trackedListener{Listener: ln, srv: srv}
	srv.listeners[tracked] = struct{}{}
	return tracked, nil
}

type trackedListener struct {
	net.Listener
	srv *RttyServer
}

func (ln *trackedListener) Accept() (net.Conn, error) {
	conn, err := ln.Listener.Accept()
	if err != nil {
		return nil, err
	}
	srv := ln.srv
	srv.lifeMu.Lock()
	defer srv.lifeMu.Unlock()
	if srv.stopping {
		conn.Close()
		return nil, net.ErrClosed
	}
	if srv.connections == nil {
		srv.connections = make(map[*trackedConn]struct{})
	}
	tracked := &trackedConn{Conn: conn, srv: srv}
	srv.connections[tracked] = struct{}{}
	return tracked, nil
}

func (ln *trackedListener) Close() error {
	err := ln.Listener.Close()
	ln.srv.lifeMu.Lock()
	delete(ln.srv.listeners, ln)
	ln.srv.lifeMu.Unlock()
	return err
}

type trackedConn struct {
	net.Conn
	srv  *RttyServer
	once sync.Once
	err  error
}

func (conn *trackedConn) Close() error {
	conn.once.Do(func() {
		conn.err = conn.Conn.Close()
		conn.srv.lifeMu.Lock()
		delete(conn.srv.connections, conn)
		conn.srv.lifeMu.Unlock()
	})
	return conn.err
}

func (srv *RttyServer) serveHTTP(ln net.Listener, handler http.Handler) error {
	tracked, err := srv.trackListener(ln)
	if err != nil {
		return err
	}
	defer tracked.Close()
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !srv.beginWork() {
			http.Error(w, "server shutting down", http.StatusServiceUnavailable)
			return
		}
		defer srv.work.Done()
		handler.ServeHTTP(w, r)
	})}
	err = server.Serve(tracked)
	if errors.Is(err, net.ErrClosed) || errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown stops admission, unblocks network reads/writes (including hijacked
// WebSockets and unregistered device sockets), then waits for handler cleanup.
func (srv *RttyServer) Shutdown(ctx context.Context) error {
	srv.lifeMu.Lock()
	srv.stopping = true
	if srv.stopped == nil {
		srv.stopped = make(chan struct{})
	}
	select {
	case <-srv.stopped:
	default:
		close(srv.stopped)
	}
	listeners := make([]*trackedListener, 0, len(srv.listeners))
	for ln := range srv.listeners {
		listeners = append(listeners, ln)
	}
	conns := make([]*trackedConn, 0, len(srv.connections))
	for c := range srv.connections {
		conns = append(conns, c)
	}
	srv.lifeMu.Unlock()
	for _, ln := range listeners {
		ln.Close()
	}
	for _, c := range conns {
		c.Close()
	}
	done := make(chan struct{})
	go func() { srv.work.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
