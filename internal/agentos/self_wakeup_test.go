package agentos

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSelfInstallWakeup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake executable")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_ADAPTER_CACHE", home)
	t.Setenv(wakeupEveryEnv, "7")
	target := filepath.Join(home, "fake bashy")
	fake := `#!/bin/sh
[ "$#" = 3 ] && [ "$1" = --bashsharp ] && [ -f "$2" ] && [ "$3" = --json ] && [ "$WAKEUP_BASHY_BIN" = "$0" ] || exit 9
echo '{"schema":"bashy-wakeup-v1","rows":[{"group":"tools","status":"info"},{"group":"tools","status":"ok"},{"group":"tools","status":"todo"}],"next_step":"bashy wakeup --apply"}'
`
	if err := os.WriteFile(target, []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	run := func(fresh bool) string {
		var out bytes.Buffer
		selfInstallWakeup(context.Background(), target, fresh, &out)
		return out.String()
	}
	expected := "Agent tools found: 2\nStill to connect: 1\nYour agent will offer to connect them (bashy wakeup --apply). You only answer yes or no.\n"
	if got := run(false); got != expected {
		t.Fatal(got)
	}
	if err := os.MkdirAll(filepath.Dir(wakeupStatePath()), 0700); err != nil {
		t.Fatal(err)
	}
	writeAt := func(at time.Time) {
		if err := os.WriteFile(wakeupStatePath(), []byte(`{"at":"`+at.Format(time.RFC3339)+`"}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeAt(time.Now())
	if run(false) != "" || run(true) != expected {
		t.Fatal("recent look should skip upgrades only")
	}
	writeAt(time.Now().Add(-8 * 24 * time.Hour))
	if got := run(false); got != expected {
		t.Fatal(got)
	}
	t.Setenv(wakeupEveryEnv, "0")
	if run(true) != "" || run(false) != "" {
		t.Fatal("disabled check ran")
	}
	t.Setenv(wakeupEveryEnv, "1")
	if err := os.WriteFile(target, []byte("#!/bin/sh\nexec /bin/sleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	var timeout bytes.Buffer
	start := time.Now()
	selfInstallWakeup(ctx, target, true, &timeout)
	if time.Since(start) > 2*time.Second || strings.Count(timeout.String(), "\n") != 1 || !strings.Contains(timeout.String(), "took too long") {
		t.Fatalf("timeout: %s", timeout.String())
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if got := run(true); strings.Count(got, "\n") != 1 || !strings.Contains(got, "Your next agent session will check again") {
		t.Fatal(got)
	}
}
