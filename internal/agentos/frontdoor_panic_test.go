// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/qiangli/coreutils/tool"
	"github.com/qiangli/yoke/pkg/feedback"
)

const (
	frontDoorPanicHelper = "BASHY_TEST_FRONT_DOOR_PANIC"
	frontDoorPanicVerb   = "panic-fixture"
	frontDoorPanicValue  = "/home/panic-fixture/private"
)

func TestFrontDoorPanicHelper(t *testing.T) {
	if os.Getenv(frontDoorPanicHelper) == "" {
		return
	}
	tool.Register(&tool.Tool{
		Name: frontDoorPanicVerb,
		Run: func(*tool.RunContext, []string) int {
			panic(frontDoorPanicValue)
		},
	})
	os.Args = []string{os.Args[0], frontDoorPanicVerb, frontDoorPanicValue}
	// Let the Go runtime report the panic without testing's recovery wrapper.
	returned := make(chan struct{})
	go func() {
		Dispatch()
		close(returned)
	}()
	<-returned
	t.Fatal("front-door dispatch returned")
}

func TestFrontDoorPanicFeedback(t *testing.T) {
	home := t.TempDir()
	outbox := filepath.Join(home, "feedback", "outbox")
	run := func(feedbackMode string) string {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestFrontDoorPanicHelper$")
		cmd.Dir = home
		cmd.Env = append(cmd.Environ(), frontDoorPanicHelper+"=1", "BASHY_HOME="+home,
			"BASHY_FEEDBACK="+feedbackMode, "GOTRACEBACK=none")
		_, err := cmd.Output()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 2 {
			t.Fatalf("panic exit = %v, want exit status 2", err)
		}
		stderr := string(exit.Stderr)
		if !strings.HasPrefix(stderr, "panic: "+frontDoorPanicValue) {
			t.Fatalf("panic stderr = %q, want original panic message", stderr)
		}
		return stderr
	}
	read := func() feedback.Record {
		t.Helper()
		// Immediate filing can also create a .local marker per signature.
		entries, err := filepath.Glob(filepath.Join(outbox, "*.json"))
		if err != nil || len(entries) != 1 {
			t.Fatalf("outbox = %v, %v, want one record", entries, err)
		}
		data, err := os.ReadFile(entries[0])
		if err != nil {
			t.Fatal(err)
		}
		var record feedback.Record
		if err := json.Unmarshal(data, &record); err != nil {
			t.Fatal(err)
		}
		return record
	}

	wantStderr := run("off")
	if _, err := os.Stat(outbox); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outbox stat with feedback off = %v, want missing", err)
	}
	if got := run(""); got != wantStderr {
		t.Fatalf("first panic stderr = %q, want %q", got, wantStderr)
	}
	first := read()
	if first.Class != "panic" || first.Verb != frontDoorPanicVerb || first.Code != 2 || first.Count != 1 ||
		first.Signature == "" || first.Cause == "" || strings.ContainsAny(first.Cause, `/\`) {
		t.Fatalf("first panic record = %+v", first)
	}
	if got := run(""); got != wantStderr {
		t.Fatalf("repeated panic stderr = %q, want %q", got, wantStderr)
	}
	second := read()
	if second.Signature != first.Signature || second.Cause != first.Cause || second.Count != 2 {
		t.Fatalf("repeated panic record = %+v, first = %+v", second, first)
	}
}

func TestPanicStackSignature(t *testing.T) {
	var pcs [1]uintptr
	n := runtime.Callers(1, pcs[:])
	wantFrame := " agentos.TestPanicStackSignature"
	if got := panicStackSignature(frontDoorPanicValue, pcs[:n]); got != "string"+wantFrame {
		t.Errorf("string panic signature = %q", got)
	}
	if got := panicStackSignature(struct {
		Value string `json:"/home/panic-fixture/private"`
	}{}, pcs[:n]); got != "struct"+wantFrame {
		t.Errorf("struct panic signature = %q", got)
	}
}
