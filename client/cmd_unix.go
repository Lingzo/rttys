//go:build !windows
// +build !windows

/* SPDX-License-Identifier: MIT */
/*
 * Author: Jianhui Zhao <zhaojh329@gmail.com>
 */

package main

import (
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"syscall"
)

func setSysProcAttr(cmd *exec.Cmd, u *user.User) {
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)

	// Skip explicit Credential when already running as the target uid/gid so
	// root commands also work inside unprivileged user namespaces/containers.
	if uid == os.Getuid() && gid == os.Getgid() {
		return
	}

	cmd.SysProcAttr = &syscall.SysProcAttr{
		Credential: &syscall.Credential{
			Uid: uint32(uid),
			Gid: uint32(gid),
		},
	}
}
