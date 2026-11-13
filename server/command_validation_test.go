package main

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestOversizedCommandHasSpecificError(t *testing.T) {
	c, w := commandTestContext("/cmd/test")
	c.Set("session", &SessionInfo{Role: "admin", Username: "admin"})
	payload := `{"username":"root","cmd":"sh","params":["-c","` + strings.Repeat("x", 65490) + `"]}`
	c.Request.Body = io.NopCloser(strings.NewReader(payload))
	a := &APIServer{srv: &RttyServer{}}
	a.handleCmd(c)
	var response map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["err"] != float64(1004) {
		t.Fatalf("want payload-too-large error 1004, got %s", w.Body.String())
	}
}

func TestCommandValidationBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name  string
		info  CommandReqInfo
		valid bool
	}{
		{"maximum", CommandReqInfo{Username: "root", Cmd: "sh", Params: []string{"-c", strings.Repeat("x", 65489)}}, true},
		{"too large", CommandReqInfo{Username: "root", Cmd: "sh", Params: []string{"-c", strings.Repeat("x", 65490)}}, false},
		{"UTF8 bytes", CommandReqInfo{Username: "root", Cmd: "sh", Params: []string{"-c", strings.Repeat("中", 22000)}}, false},
		{"NUL username", CommandReqInfo{Username: "root\x00other", Cmd: "sh"}, false},
		{"NUL argument", CommandReqInfo{Username: "root", Cmd: "sh", Params: []string{"a\x00b"}}, false},
		{"parameter count", CommandReqInfo{Username: "root", Cmd: "sh", Params: make([]string, 256)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := commandValidationError(&tc.info) == 0; got != tc.valid {
				t.Fatalf("valid=%v, want %v", got, tc.valid)
			}
		})
	}
}
