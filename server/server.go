/* SPDX-License-Identifier: MIT */
/*
 * Author: Jianhui Zhao <zhaojh329@gmail.com>
 */

package main

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"
)

type RttyServer struct {
	lifecycle
	mu            sync.RWMutex
	groups        sync.Map
	cfg           Config
	httpProxyPort int
	db            *Database
	devTLSConfig  *tls.Config
	devCertPEM    []byte
}

type DeviceGroup struct {
	devices sync.Map
	count   atomic.Int32
}

func (srv *RttyServer) Run() error {
	return srv.RunContext(context.Background())
}

func (srv *RttyServer) RunContext(ctx context.Context) error {
	log.Debug().Msgf("%+v", srv.cfg)

	// Initialize database (always)
	db, err := InitDB(srv.cfg.DBPath)
	if err != nil {
		return err
	}
	srv.db = db
	defer func() {
		db.Close()
		log.Info().Msg("Database closed; shutdown complete")
	}()

	// Sync admin user: use configured password, or default "admin" if not set
	adminPassword := srv.cfg.Password
	if adminPassword == "" {
		adminPassword = "admin"
		log.Warn().Msg("No password configured, using default admin password 'admin' — please change it in the config file")
	}

	if err := db.SyncAdminUser(adminPassword); err != nil {
		return err
	}

	srv.serviceErrors = make(chan error, 4)
	if srv.cfg.PprofAddr != "" {
		srv.startService(srv.ListenPprof)
	}
	srv.startService(srv.ListenDevices)
	srv.startService(srv.ListenHttpProxy)
	srv.startService(func() { srv.reportServiceError(srv.ListenAPI()) })

	var runErr error
	select {
	case <-ctx.Done():
		log.Info().Msg("Shutdown requested; closing listeners and connections")
	case runErr = <-srv.serviceErrors:
		log.Error().Err(runErr).Msg("Listener failed; shutting down")
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		// Never close SQLite while admitted handlers can still write to it.
		// A second termination signal restores the OS's force-exit behavior.
		log.Warn().Err(err).Msg("Cleanup is taking longer than expected; waiting for handlers (press Ctrl+C again to force exit)")
		srv.work.Wait()
		return err
	}
	log.Info().Msg("Connections closed; closing database")
	return runErr
}

func (srv *RttyServer) ListenPprof() {
	addr, err := net.ResolveTCPAddr("tcp", srv.cfg.PprofAddr)
	if err != nil {
		log.Error().Err(err).Msgf("invalid pprof address")
		return
	}

	if !addr.IP.IsLoopback() && !addr.IP.IsUnspecified() {
		log.Warn().Msgf("pprof is bound to non-loopback address %s — this exposes debug info without authentication", addr)
	}
	if addr.IP.IsUnspecified() {
		log.Warn().Msg("pprof is bound to 0.0.0.0 — consider restricting to localhost for security")
	}

	ln, err := net.Listen("tcp", srv.cfg.PprofAddr)
	if err != nil {
		srv.reportServiceError(err)
		log.Error().Err(err).Msgf("Failed to start pprof server")
		return
	}
	defer ln.Close()

	lnAddr := ln.Addr().(*net.TCPAddr)
	log.Info().Msgf("Starting pprof server on: %s", lnAddr)

	host := lnAddr.IP.String()
	if host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	log.Info().Msgf("Access pprof at: http://%s:%d/debug/pprof/", host, lnAddr.Port)

	err = srv.serveHTTP(ln, http.DefaultServeMux)
	if err != nil {
		log.Error().Err(err).Msgf("pprof server failed")
	}
}

func (srv *RttyServer) GetDevice(group, id string) *Device {
	srv.mu.RLock()
	defer srv.mu.RUnlock()

	g := srv.GetGroup(group, false)
	if g == nil {
		return nil
	}

	if v, ok := g.devices.Load(id); ok {
		return v.(*Device)
	}

	return nil
}

func (srv *RttyServer) AddDevice(dev *Device) bool {
	srv.mu.Lock()
	defer srv.mu.Unlock()

	g := srv.GetGroup(dev.group, true)

	if _, loaded := g.devices.LoadOrStore(dev.id, dev); loaded {
		return false
	}

	g.count.Add(1)

	return true
}

func (srv *RttyServer) DelDevice(dev *Device) bool {
	srv.mu.Lock()
	defer srv.mu.Unlock()

	g := srv.GetGroup(dev.group, false)
	if g == nil {
		return false
	}

	if deleted := g.devices.CompareAndDelete(dev.id, dev); deleted {
		if g.count.Add(-1) == 0 {
			srv.groups.Delete(dev.group)
		}
		return true
	}
	return false
}

func (srv *RttyServer) GetGroup(group string, create bool) *DeviceGroup {
	if create {
		val, _ := srv.groups.LoadOrStore(group, &DeviceGroup{})
		return val.(*DeviceGroup)
	} else {
		val, ok := srv.groups.Load(group)
		if !ok {
			return nil
		}
		return val.(*DeviceGroup)
	}
}
