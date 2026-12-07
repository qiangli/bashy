// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWakeupDueNote(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv(wakeupEveryEnv, "")
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	old := wakeupNow
	wakeupNow = func() time.Time { return now }
	defer func() { wakeupNow = old }()
	if got := wakeupStatePath(); !strings.HasPrefix(got, home) {
		t.Fatalf("state path %q is not under the test home %q", got, home)
	}

	write := func(at time.Time) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(wakeupStatePath()), 0o755); err != nil {
			t.Fatal(err)
		}
		body := `{"at":"` + at.Format(time.RFC3339) + `"}`
		if err := os.WriteFile(wakeupStatePath(), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	note, cmd := wakeupDueNote("bashy")
	if !strings.Contains(note, "has not looked around") || cmd != "bashy wakeup" {
		t.Fatalf("never run: note=%q cmd=%q", note, cmd)
	}

	write(now.Add(-2 * 24 * time.Hour))
	if note, _ := wakeupDueNote("bashy"); note != "" {
		t.Fatalf("two days old should not be due: %q", note)
	}

	write(now.Add(-9 * 24 * time.Hour))
	if note, _ := wakeupDueNote("bashy"); !strings.Contains(note, "9 days ago") || !strings.Contains(note, "bashy wakeup") {
		t.Fatalf("nine days old: %q", note)
	}

	t.Setenv(wakeupEveryEnv, "1")
	write(now.Add(-2 * 24 * time.Hour))
	if note, _ := wakeupDueNote("bashy"); note == "" {
		t.Fatal("a daily interval should make a two-day-old survey due")
	}

	t.Setenv(wakeupEveryEnv, "0")
	if note, _ := wakeupDueNote("bashy"); note != "" {
		t.Fatalf("0 turns the note off: %q", note)
	}
}
