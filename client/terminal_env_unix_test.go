//go:build !windows

package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelectTerminalType(t *testing.T) {
	for _, tt := range []struct {
		name, want string
		available  []string
	}{
		{"prefer 256 colors", "xterm-256color", []string{"xterm-256color", "xterm", "vt100"}},
		{"xterm fallback", "xterm", []string{"xterm", "vt100"}},
		{"vt100 fallback", "vt100", []string{"vt100"}},
		{"ignore incompatible types", "dumb", []string{"linux", "screen-256color"}},
		{"no terminfo", "dumb", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			supports := func(name string) bool {
				for _, available := range tt.available {
					if available == name {
						return true
					}
				}
				return false
			}
			if got := selectTerminalType(supports); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTerminfoLookup(t *testing.T) {
	for _, prefix := range []string{"x", "78"} {
		t.Run(prefix, func(t *testing.T) {
			dir := t.TempDir()
			writeTerminfoEntry(t, filepath.Join(dir, prefix, "xterm"))
			if !terminfoInDirs("xterm", []string{dir}) {
				t.Fatal("installed entry not found")
			}
			for _, invalid := range []string{"", "../xterm", "x/../../xterm", "missing"} {
				if terminfoInDirs(invalid, []string{dir}) {
					t.Fatalf("unexpected support for %q", invalid)
				}
			}
		})
	}
}

func writeTerminfoEntry(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("entry"), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestTerminfoIgnoresServicePrivateDatabases(t *testing.T) {
	dir := t.TempDir()
	name := "rtty-private-test-entry"
	writeTerminfoEntry(t, filepath.Join(dir, ".terminfo", "r", name))
	writeTerminfoEntry(t, filepath.Join(dir, "r", name))
	t.Setenv("HOME", dir)
	t.Setenv("TERMINFO", dir)
	t.Setenv("TERMINFO_DIRS", dir)
	if hasTerminfo(name) {
		t.Fatal("the service's private terminfo may not be available to the login user")
	}
}

func TestTerminalPassesAutoDetectedTypeToLogin(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "login"), []byte("#!/bin/sh\nprintf 'TERM=%s\\n' \"$TERM\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	want := "TERM=" + selectTerminalType(hasTerminfo)
	for _, inherited := range []string{"", "dumb", "linux", "screen-256color"} {
		t.Run("inherited="+inherited, func(t *testing.T) {
			t.Setenv("TERM", inherited)
			term, err := NewTerminal("")
			if err != nil {
				t.Fatal(err)
			}
			defer term.Close()
			// Linux PTYs may return EIO after their child exits.
			output, _ := io.ReadAll(term)
			if got := strings.TrimSpace(string(output)); got != want {
				t.Fatalf("login environment: %q, want %q", got, want)
			}
		})
	}
}
