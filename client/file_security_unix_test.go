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

func TestDownloadAbortRemovesPartialFileAndUploadPreservesSource(t *testing.T) {
	cli := &RttyClient{}
	sid := "0123456789abcdef0123456789abcdef"
	s := &TermSession{cli: cli, sid: sid}
	s.fc = &RttyFileContext{ses: s}
	cli.sessions.Store(sid, s)

	dir := t.TempDir()

	// 1. Aborted receive removes partial file so retrying the same filename succeeds.
	r1, w1, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r1.Close()
	defer w1.Close()
	go func() {
		buf := make([]byte, 1024)
		for {
			if _, err := r1.Read(buf); err != nil {
				return
			}
		}
	}()

	s.fc.fifo = w1
	s.fc.savepath = dir
	info := make([]byte, 4)
	binary.BigEndian.PutUint32(info, 10)
	info = append(info, []byte("retry.bin")...)
	if err := handleFileMsg(cli, append(append([]byte(sid), proto.MsgTypeFileInfo), info...)); err != nil {
		t.Fatal(err)
	}
	if err := handleFileMsg(cli, append(append([]byte(sid), proto.MsgTypeFileData), []byte("1234")...)); err != nil {
		t.Fatal(err)
	}
	if err := handleFileMsg(cli, append([]byte(sid), proto.MsgTypeFileAbort)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "retry.bin")); !os.IsNotExist(err) {
		t.Fatalf("expected partial file to be removed after abort, stat err=%v", err)
	}

	// 2. Completed receive preserves the file.
	r2, w2, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()
	defer w2.Close()
	go func() {
		buf := make([]byte, 1024)
		for {
			if _, err := r2.Read(buf); err != nil {
				return
			}
		}
	}()

	s.fc.fifo = w2
	s.fc.savepath = dir
	info2 := make([]byte, 4)
	binary.BigEndian.PutUint32(info2, 5)
	info2 = append(info2, []byte("done.bin")...)
	if err := handleFileMsg(cli, append(append([]byte(sid), proto.MsgTypeFileInfo), info2...)); err != nil {
		t.Fatal(err)
	}
	if err := handleFileMsg(cli, append(append([]byte(sid), proto.MsgTypeFileData), []byte("hello")...)); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "done.bin"))
	if err != nil || string(got) != "hello" {
		t.Fatalf("expected completed file 'hello', got %q err=%v", string(got), err)
	}

	// 3. Aborting an upload (device -> browser) must NEVER delete the local source file.
	srcPath := filepath.Join(dir, "source.txt")
	if err := os.WriteFile(srcPath, []byte("keep-me"), 0644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	s.fc.file = f
	s.fc.savepath = srcPath
	s.fc.remainSize = 7
	s.fc.downloading = false
	s.fc.reset()
	if _, err := os.Stat(srcPath); err != nil {
		t.Fatalf("upload reset must never remove local source file: %v", err)
	}
}
