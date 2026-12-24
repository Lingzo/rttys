package main

import (
	"fmt"
	"os"
	"path/filepath"
)

func selectTerminalType(supports func(string) bool) string {
	// Match xterm.js, not the service's parent terminal. Only advertise a
	// compatible type for which the device has a shared terminal description.
	for _, candidate := range []string{"xterm-256color", "xterm", "vt100"} {
		if supports(candidate) {
			return candidate
		}
	}
	return "dumb"
}

func hasTerminfo(name string) bool {
	// login changes users and resets HOME/environment. The service's private
	// ~/.terminfo, TERMINFO and TERMINFO_DIRS are not reliable for login users.
	return terminfoInDirs(name, []string{
		"/etc/terminfo", "/lib/terminfo", "/usr/share/terminfo",
		"/usr/share/lib/terminfo", "/usr/lib/terminfo",
	})
}

func terminfoInDirs(name string, dirs []string) bool {
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
		return false
	}
	// ncurses uses a first-character directory on Linux and a hexadecimal
	// first-byte directory on some other Unix systems.
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		for _, prefix := range []string{name[:1], fmt.Sprintf("%02x", name[0])} {
			info, err := os.Stat(filepath.Join(dir, prefix, name))
			if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
				return true
			}
		}
	}
	return false
}
