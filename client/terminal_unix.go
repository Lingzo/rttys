//go:build !windows
// +build !windows

/* SPDX-License-Identifier: MIT */
/*
 * Author: Jianhui Zhao <zhaojh329@gmail.com>
 */

package main

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/creack/pty"
	"github.com/rs/zerolog/log"
)

type Terminal struct {
	pty       *os.File
	cmd       *exec.Cmd
	wait_ack  atomic.Int32
	cond      *sync.Cond
	ack_block int32
	closeOnce sync.Once
	closed    bool // guarded by cond.L
}

type winsize struct {
	Row    uint16
	Col    uint16
	Xpixel uint16
	Ypixel uint16
}

func resolveLoginPath() (string, error) {
	if p, err := exec.LookPath("login"); err == nil {
		return p, nil
	}

	fallbacks := []string{"/bin/login", "/usr/bin/login"}
	for _, p := range fallbacks {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}

	return "", fmt.Errorf("login executable not found")
}

func NewTerminal(username string) (*Terminal, error) {
	loginPath, err := resolveLoginPath()
	if err != nil {
		return nil, err
	}

	var cmd *exec.Cmd
	if username != "" {
		cmd = exec.Command(loginPath, "-f", username)
	} else {
		cmd = exec.Command(loginPath)
	}

	selected := selectTerminalType(hasTerminfo)
	if selected == "dumb" {
		log.Warn().Msg("No compatible shared terminfo found; install the device's terminal descriptions (falling back to dumb with limited functionality)")
	}
	cmd.Env = append(os.Environ(), "TERM="+selected)

	ptmx, err := pty.Start(cmd)
	if err != nil {
		return nil, err
	}

	t := &Terminal{
		pty:       ptmx,
		cmd:       cmd,
		ack_block: 4096,
		cond:      sync.NewCond(&sync.Mutex{}),
	}

	return t, nil
}

func (t *Terminal) Read(buf []byte) (int, error) {
	return t.pty.Read(buf)
}

func (t *Terminal) Write(data []byte) (int, error) {
	return t.pty.Write(data)
}

func (t *Terminal) SetWinSize(cols, rows uint16) error {
	ws := &winsize{
		Row: rows,
		Col: cols,
	}

	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		t.pty.Fd(),
		uintptr(syscall.TIOCSWINSZ),
		uintptr(unsafe.Pointer(ws)),
	)
	if errno != 0 {
		return errno
	}

	return nil
}

func (t *Terminal) Close() error {
	t.closeOnce.Do(func() {
		t.cond.L.Lock()
		t.closed = true
		t.wait_ack.Store(0)
		t.cond.Broadcast()
		t.cond.L.Unlock()
		if t.pty != nil {
			t.pty.Close()
		}
		if t.cmd != nil && t.cmd.Process != nil {
			t.cmd.Process.Kill()
			t.cmd.Wait()
		}
	})
	return nil
}

func (t *Terminal) Ack(n uint16) {
	t.cond.L.Lock()
	defer t.cond.L.Unlock()
	if !t.closed {
		t.wait_ack.Add(-int32(n))
	}
	t.cond.Broadcast()
}

func (t *Terminal) WaitAck(length int) {
	t.cond.L.Lock()
	defer t.cond.L.Unlock()
	if t.closed {
		return
	}
	t.wait_ack.Add(int32(length))
	for !t.closed && t.wait_ack.Load() > t.ack_block {
		t.cond.Wait()
	}
}
