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

	t.Run("launches switch with canonical name and the reply room", func(t *testing.T) {
		dir := t.TempDir()
		marker := filepath.Join(dir, "args")
		exe := filepath.Join(dir, "fake-bashy")
		script := "#!/bin/sh\necho \"$@\" > " + marker + "\n"
		if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		ctx := meet.WithSwitchReplyRoom(context.Background(), "dm-zoe-steward")
		if err := stewardSwitchHook(ctx, exe, "steward", "codex", ok, noPost); err != nil {
			t.Fatal(err)
		}
		got := waitForFile(t, marker)
		if strings.TrimSpace(got) != "steward switch canon-codex --reply-room dm-zoe-steward" {
			t.Fatalf("args = %q", got)
		}
	})

	t.Run("a switch that posted its own outcome is not reported again", func(t *testing.T) {
		dir := t.TempDir()
		exe := filepath.Join(dir, "fake-bashy")
		done := filepath.Join(dir, "done")
		script := "#!/bin/sh\necho '" + stewardSwitchPostedMarker + "' >&2\necho ran > " + done + "\nexit 1\n"
		if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := stewardSwitchHook(context.Background(), exe, "steward", "codex", ok, noPost); err != nil {
			t.Fatal(err)
		}
		waitForFile(t, done)
		time.Sleep(200 * time.Millisecond) // the hook goroutine must not post after it
	})

	// REGRESSION (sprint 776 live check): an older bashy refused --reply-room
	// and exited 1 before posting anything, and the hook stayed silent.
	t.Run("a switch that died before posting is reported", func(t *testing.T) {
		dir := t.TempDir()
		exe := filepath.Join(dir, "fake-bashy")
		if err := os.WriteFile(exe, []byte("#!/bin/sh\necho 'unknown flag: --reply-room' >&2\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		posted := make(chan [2]string, 1)
		post := func(ref, _, text string) (meet.Event, error) {
			posted <- [2]string{ref, text}
			return meet.Event{}, nil
		}
		ctx := meet.WithSwitchReplyRoom(context.Background(), "dm-zoe-steward")
		if err := stewardSwitchHook(ctx, exe, "steward", "codex", ok, post); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-posted:
			if got[0] != "dm-zoe-steward" || !strings.Contains(got[1], "unknown flag") {
				t.Fatalf("posted %q to %q", got[1], got[0])
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no failure post")
		}
	})

	t.Run("a switch that cannot run is posted to the requesting room", func(t *testing.T) {
		posted := make(chan [2]string, 1)
		post := func(ref, author, text string) (meet.Event, error) {
			if author != "steward" {
				t.Errorf("post as %s", author)
			}
			posted <- [2]string{ref, text}
			return meet.Event{}, nil
		}
		ctx := meet.WithSwitchReplyRoom(context.Background(), "dm-zoe-steward")
		if err := stewardSwitchHook(ctx, filepath.Join(t.TempDir(), "missing-bashy"), "steward", "codex", ok, post); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-posted:
			if got[0] != "dm-zoe-steward" || !strings.Contains(got[1], "canon-codex failed") {
				t.Fatalf("posted %q to %q", got[1], got[0])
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
