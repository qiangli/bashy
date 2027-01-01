package membernotify

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/userprefs"
	"github.com/qiangli/yoke/pkg/webconsole"
)

// The person turns the notice off and on, whoever types the command, and
// replacing the routes keeps that choice. No real notice is shown: PATH holds
// only a stand-in that writes a file.
func TestWaitingNoticeSetting(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv(userprefs.DirEnv, t.TempDir())
	t.Setenv("TZ", "UTC")
	t.Setenv("BASHY_PRINCIPAL", "agent:somebody-else")
	prevNow := waitingNow
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	waitingNow = func() time.Time { return now }
	t.Cleanup(func() { waitingNow = prevNow })
	bin := t.TempDir()
	sent := filepath.Join(bin, "sent")
	for _, name := range []string{"osascript", "notify-send"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nfor last; do :; done\necho \"$last\" >> '"+sent+"'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	notice := WaitNotice()
	if notice == nil {
		t.Skip("no desktop route on this platform")
	}
	want := 0
	checkErr := func(step string, shown bool, wantErr error) {
		t.Helper()
		err := notice(context.Background(), "Ada waits for your answer")
		if wantErr == nil && err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if wantErr != nil && !errors.Is(err, wantErr) {
			t.Fatalf("%s: err=%v, want %v", step, err, wantErr)
		}
		if shown {
			want++
		}
		b, _ := os.ReadFile(sent)
		if got := strings.Count(string(b), "Ada waits for your answer\n"); got != want {
			t.Fatalf("%s: %d notices, want %d", step, got, want)
		}
	}
	check := func(step string, shown bool) {
		t.Helper()
		checkErr(step, shown, nil)
	}
	person, err := hostPerson()
	if err != nil {
		t.Fatal(err)
	}
	store, err := state.Open("notify", person)
	if err != nil {
		t.Fatal(err)
	}
	routes := func(p preferences) {
		t.Helper()
		if err := writeData(store, preferencesFile, p); err != nil {
			t.Fatal(err)
		}
	}
	check("never set", true)
	if out := runNotify(t, "waiting", "off"); !strings.Contains(out, "off; turn it on with bashy notify waiting on") {
		t.Fatal(out)
	}
	check("off", false)
	routes(preferences{Routes: []string{"desktop"}})
	check("off, routes replaced", false)
	runNotify(t, "waiting", "on")
	check("on", true)
	// Assumed default quiet time never silences waiting notices (even at 23:30).
	now = time.Date(2026, 11, 30, 23, 30, 0, 0, time.UTC)
	check("assumed quiet time at 23:30", true)
	now = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	routes(preferences{QuietHours: &quietHours{Start: now.Add(-time.Hour).Format("15:04"), End: now.Add(time.Hour).Format("15:04"), Zone: "UTC"}})
	checkErr("quiet hours", false, webconsole.ErrWaitNoticeHeld)
	if out := runNotify(t, "waiting", "--json"); !strings.Contains(out, `"on":true`) || !strings.Contains(out, `"quiet_hours_now":true`) {
		t.Fatal(out)
	}
	now = now.Add(2 * time.Hour)
	check("after quiet hours end", true)
	if err := os.Remove(filepath.Join(store.Dir(), "data", waitingFile)); err != nil {
		t.Fatal(err)
	}
	routes(preferences{Routes: []string{}})
	check("no routes chosen", false)
}
