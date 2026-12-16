//go:build !windows
// +build !windows

/* SPDX-License-Identifier: MIT */

package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"rttys.local/client/proto"
)

func TestIsValidDownloadFilename(t *testing.T) {
	invalid := []string{
		"",
		".",
		"..",
		"../etc/passwd",
		"../../cron.d/pwn",
		"/etc/passwd",
		"sub/file.txt",
		`sub\file.txt`,
		"bad\x00name",
	}
	for _, name := range invalid {
		if isValidDownloadFilename(name) {
			t.Fatalf("expected %q to be rejected", name)
		}
	}

	valid := []string{"test.txt", "archive.tar.gz", ".env"}
	for _, name := range valid {
		if !isValidDownloadFilename(name) {
			t.Fatalf("expected %q to be allowed", name)
		}
	}
}

func TestHandleFileMsgSafeWithoutFifoAndPreventsUnderflow(t *testing.T) {
	cli := &RttyClient{}
	sid := "0123456789abcdef0123456789abcdef"
	s := &TermSession{cli: cli, sid: sid}
	s.fc = &RttyFileContext{ses: s}
	cli.sessions.Store(sid, s)

	// Sending fileInfo or fileAbort when fifo is nil must not panic.
	infoPayload := append([]byte(sid), proto.MsgTypeFileInfo, 0, 0, 0, 4)
	infoPayload = append(infoPayload, []byte("test")...)
	if err := handleFileMsg(cli, infoPayload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	abortPayload := append([]byte(sid), proto.MsgTypeFileAbort)
	if err := handleFileMsg(cli, abortPayload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Oversized file data must not underflow remainSize or write extra bytes.
	tmpFile, err := os.Create(filepath.Join(t.TempDir(), "dl.bin"))
	if err != nil {
		t.Fatal(err)
	}
	s.fc.file = tmpFile
	s.fc.remainSize = 4

	dataPayload := append([]byte(sid), proto.MsgTypeFileData)
	dataPayload = append(dataPayload, []byte("0123456789")...)
	if err := handleFileMsg(cli, dataPayload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.fc.file != nil {
		t.Fatal("expected file transfer to be reset on oversized data chunk")
	}

	// Truncated fileInfo payload (< 4 bytes) must not panic even when fifo is open.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	s.fc.fifo = w
	shortInfo := append([]byte(sid), proto.MsgTypeFileInfo, 0x01, 0x02)
	if err := handleFileMsg(cli, shortInfo); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Path traversal filename must be rejected before creating any file.
	r2, w2, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()
	defer w2.Close()
	dir := t.TempDir()
	s.fc.fifo = w2
	s.fc.savepath = dir
	trav := make([]byte, 4)
	binary.BigEndian.PutUint32(trav, 4)
	trav = append(trav, []byte("../escaped.txt")...)
	travPayload := append([]byte(sid), proto.MsgTypeFileInfo)
	travPayload = append(travPayload, trav...)
	if err := handleFileMsg(cli, travPayload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.fc.file != nil {
		t.Fatal("expected path traversal download to be rejected")
	}
}
