package membernotify

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/userprefs"
)

func TestAlertQuietTimeTableRoutesAndWaiting(t *testing.T) {
	t.Setenv("TZ", "UTC")
	owner, err := userprefs.HostPerson()
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name      string
		tz        string
		quiet     string
		nowUTC    time.Time
		wantQuiet bool
	}{
		{"(a) quiet in saved NY zone, awake in UTC", "America/New_York", "22:00-07:00", time.Date(2027, 1, 5, 11, 30, 0, 0, time.UTC), true},
		{"(a) awake in saved NY zone, quiet in UTC", "America/New_York", "22:00-07:00", time.Date(2027, 1, 5, 23, 30, 0, 0, time.UTC), false},
		{"(b) excluded Wednesday evening", "America/New_York", "Mon,Tue 22:00-07:00", time.Date(2027, 1, 7, 4, 0, 0, 0, time.UTC), false},
		{"(c) Fri 23:00 NY with Mon-Fri", "America/New_York", "Mon-Fri 22:00-07:00", time.Date(2027, 1, 9, 4, 0, 0, 0, time.UTC), true},
		{"(c) Sat 03:00 NY with Mon-Fri", "America/New_York", "Mon-Fri 22:00-07:00", time.Date(2027, 1, 9, 8, 0, 0, 0, time.UTC), true},
		{"(c) Sat 23:00 NY with Mon-Fri", "America/New_York", "Mon-Fri 22:00-07:00", time.Date(2027, 1, 10, 4, 0, 0, 0, time.UTC), false},
		{"(c) Sun 03:00 NY with Mon-Fri", "America/New_York", "Mon-Fri 22:00-07:00", time.Date(2027, 1, 10, 8, 0, 0, 0, time.UTC), false},
		{"(d) quiet off", "America/New_York", "off", time.Date(2027, 1, 6, 4, 30, 0, 0, time.UTC), false},
		{"(e) no setting never holds alerts", "", "", time.Date(2027, 1, 5, 23, 30, 0, 0, time.UTC), false},
		{"dst spring forward no panic", "America/New_York", "Mon-Fri 22:00-07:00", time.Date(2026, 3, 8, 7, 30, 0, 0, time.UTC), false},
		{"dst fall back no panic", "America/New_York", "Mon-Fri 22:00-07:00", time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BASHY_HOME", t.TempDir())
			t.Setenv(userprefs.DirEnv, filepath.Join(t.TempDir(), "prefs"))
			if tc.tz != "" {
				if _, err := userprefs.Set(userprefs.SetOptions{Name: userprefs.KeyTimeZone, Value: tc.tz, CallerHuman: owner}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.quiet != "" {
				if _, err := userprefs.Set(userprefs.SetOptions{Name: userprefs.KeyQuietTime, Value: tc.quiet, CallerHuman: owner}); err != nil {
					t.Fatal(err)
				}
			}

			// Path 2: membernotify routes (deliver).
			store, err := state.OpenAt(t.TempDir(), "notify", member)
			if err != nil {
				t.Fatal(err)
			}
			var sent bool
			routes := map[string]route{
				"desktop": {available: true, send: func(_ context.Context, _ Item) error { sent = true; return nil }},
			}
			pending := []Item{{Kind: "room", Ref: "r1", Room: "r1", State: "unread", Subject: "Activity"}}
			if err := deliver(t.Context(), store, preferences{Routes: []string{"desktop"}}, routes, pending, tc.nowUTC, false); err != nil {
				t.Fatal(err)
			}
			if gotRoutes := !sent; gotRoutes != tc.wantQuiet {
				t.Fatalf("routes quiet=%v, want %v (now=%s)", gotRoutes, tc.wantQuiet, tc.nowUTC)
			}

			// Path 3: waiting notices.
			on := true
			w := waitingSetting{On: &on, routes: preferences{Routes: []string{"desktop"}}}
			if gotWait := w.quiet(tc.nowUTC); gotWait != tc.wantQuiet {
				t.Fatalf("waiting quiet=%v, want %v (now=%s)", gotWait, tc.wantQuiet, tc.nowUTC)
			}
		})
	}
}
