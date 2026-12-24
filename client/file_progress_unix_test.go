//go:build !windows

package main

import (
	"os"
	"strings"
	"testing"
)

func TestEmptyFileProgressUsesSinglePercent(t *testing.T) {
	for _, tt := range []struct {
		name string
		typ  byte
	}{{"request accepted", MsgTypeFileCtlRequestAccept}, {"file info", MsgTypeFileCtlInfo}} {
		t.Run(tt.name, func(t *testing.T) {
			typ := tt.typ
			reader, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			message := make([]byte, fileCtlMsgSize)
			message[0] = typ
			if _, err := writer.Write(message); err != nil {
				writer.Close()
				t.Fatal(err)
			}
			writer.Close()

			capture, err := os.CreateTemp(t.TempDir(), "progress")
			if err != nil {
				t.Fatal(err)
			}
			defer capture.Close()
			original := os.Stdout
			os.Stdout = capture
			defer func() { os.Stdout = original }()

			var source *os.File
			if typ == MsgTypeFileCtlRequestAccept {
				source, err = os.CreateTemp(t.TempDir(), "empty")
				if err != nil {
					t.Fatal(err)
				}
				defer source.Close()
			}
			handleFileControlMsg(reader, source, 0, "empty.bin")
			os.Stdout = original
			output, err := os.ReadFile(capture.Name())
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(output), "100%%") || !strings.Contains(string(output), "100%    0 B") {
				t.Fatalf("unexpected empty-file progress: %q", output)
			}
		})
	}
}
