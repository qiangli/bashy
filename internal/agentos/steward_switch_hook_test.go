// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

//go:build !windows

package agentos

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/meet"
)

func TestStewardSwitchHook(t *testing.T) {
	ok := func(a string) (string, error) { return "canon-" + a, nil }
	noPost := func(string, string, string) (meet.Event, error) {
		t.Error("unexpected post")
		return meet.Event{}, nil
	}

	t.Run("other role refused", func(t *testing.T) {
		if err := stewardSwitchHook(context.Background(), "/bin/true", "chair", "x", ok, noPost); err == nil {
			t.Fatal("want refusal for a non-steward role")
		}
	})

	t.Run("unknown agent refused before launch", func(t *testing.T) {
		bad := func(string) (string, error) { return "", errors.New("no such agent") }
		if err := stewardSwitchHook(context.Background(), "/nonexistent", "steward", "x", bad, noPost); err == nil {
			t.Fatal("want validation error")
		}
	})

	t.Run("launches switch with canonical name", func(t *testing.T) {
		dir := t.TempDir()
		marker := filepath.Join(dir, "args")
		exe := filepath.Join(dir, "fake-bashy")
		script := "#!/bin/sh\necho \"$@\" > " + marker + "\n"
		if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := stewardSwitchHook(context.Background(), exe, "steward", "codex", ok, noPost); err != nil {
			t.Fatal(err)
		}
		got := waitForFile(t, marker)
		if strings.TrimSpace(got) != "steward switch canon-codex" {
			t.Fatalf("args = %q", got)
		}
	})

	t.Run("failure is posted to the steward room", func(t *testing.T) {
		dir := t.TempDir()
		exe := filepath.Join(dir, "fake-bashy")
		if err := os.WriteFile(exe, []byte("#!/bin/sh\necho incumbent would not stop\nexit 3\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		posted := make(chan string, 1)
		post := func(ref, author, text string) (meet.Event, error) {
			if ref != "steward" || author != "steward" {
				t.Errorf("post to %s as %s", ref, author)
			}
			posted <- text
			return meet.Event{}, nil
		}
		if err := stewardSwitchHook(context.Background(), exe, "steward", "codex", ok, post); err != nil {
			t.Fatal(err)
		}
		select {
		case text := <-posted:
			if !strings.Contains(text, "canon-codex failed") || !strings.Contains(text, "incumbent would not stop") {
				t.Fatalf("posted %q", text)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no failure post")
		}
	})
}

func waitForFile(t *testing.T, path string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
			return string(b)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s never written", path)
	return ""
}
