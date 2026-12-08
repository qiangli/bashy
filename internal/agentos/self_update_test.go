// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/binmgr"
)

// updateFixture isolates one test from the host: its own BASHY_HOME, no
// network, no child process, no terminal, and a release build of the given
// version installed in a temp directory.
type updateFixture struct {
	dir     string
	spawns  int
	fetches []string
	latest  string
	lookErr error
}

func newUpdateFixture(t *testing.T, current string) *updateFixture {
	t.Helper()
	f := &updateFixture{dir: t.TempDir(), latest: "v1.2.0"}
	t.Setenv("BASHY_HOME", filepath.Join(f.dir, "home"))
	for _, name := range []string{"CI", "GITHUB_ACTIONS", "BASHY_RELEASE_BASE", updateCheckEnv, updateCheckChildEnv, "BASHY_HINTS", "VSC_PROFILE"} {
		t.Setenv(name, "")
	}
	exe := filepath.Join(f.dir, "bin", releaseBinaryName())
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("old bashy"), 0o755); err != nil {
		t.Fatal(err)
	}
	saved := []any{updateCurrentVersion, updateLatestTag, updateSpawnCheck, updateStderrIsTTY, updateAgentDriven, updateExecutable, updateFetchMembers, updateSealedOrOffline}
	t.Cleanup(func() {
		updateCurrentVersion = saved[0].(func() string)
		updateLatestTag = saved[1].(func(context.Context) (string, error))
		updateSpawnCheck = saved[2].(func() error)
		updateStderrIsTTY = saved[3].(func() bool)
		updateAgentDriven = saved[4].(func() bool)
		updateExecutable = saved[5].(func() (string, error))
		updateFetchMembers = saved[6].(func(context.Context, string) (map[string]string, error))
		updateSealedOrOffline = saved[7].(func() bool)
	})
	updateCurrentVersion = func() string { return current }
	updateLatestTag = func(context.Context) (string, error) { return f.latest, f.lookErr }
	updateSpawnCheck = func() error { f.spawns++; return nil }
	updateStderrIsTTY = func() bool { return false }
	updateAgentDriven = func() bool { return true }
	updateExecutable = func() (string, error) { return exe, nil }
	updateSealedOrOffline = func() bool { return false }
	updateFetchMembers = func(_ context.Context, tag string) (map[string]string, error) {
		f.fetches = append(f.fetches, tag)
		members := map[string]string{}
		for _, name := range shellMemberNames() {
			p := filepath.Join(f.dir, "cache", tag, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(p, []byte(name+" "+tag), 0o755); err != nil {
				return nil, err
			}
			members[name] = p
		}
		return members, nil
	}
	return f
}

func (f *updateFixture) exe() string { return filepath.Join(f.dir, "bin", releaseBinaryName()) }

func TestNewerRelease(t *testing.T) {
	for _, tc := range []struct {
		current, latest string
		want            bool
	}{
		{"v1.0.0-rc.47", "v1.0.0-rc.48", true},
		{"v1.0.0-rc.9", "v1.0.0-rc.10", true},
		{"v1.0.0-rc.47", "v1.0.0", true},
		{"v1.0.0-rc.47", "v1.0.0-rc.47", false},
		{"v1.0.0", "v1.0.0-rc.47", false},
		{"v1.1.0", "v1.0.9", false},
		{"", "v1.0.0", false},
		{"v1.0.0", "", false},
		{"v1.0.0", "main", false},
	} {
		if got := newerRelease(tc.current, tc.latest); got != tc.want {
			t.Errorf("newerRelease(%q, %q) = %v, want %v", tc.current, tc.latest, got, tc.want)
		}
	}
}

func TestUpdateModePrecedence(t *testing.T) {
	newUpdateFixture(t, "v1.0.0")
	if got := updateMode(updateState{}); got != updateModeFetch {
		t.Errorf("default mode = %q, want fetch", got)
	}
	if got := updateMode(updateState{Mode: "fetch"}); got != updateModeFetch {
		t.Errorf("stored mode = %q, want fetch", got)
	}
	t.Setenv(updateCheckEnv, "OFF")
	if got := updateMode(updateState{Mode: "fetch"}); got != updateModeOff {
		t.Errorf("env override = %q, want off", got)
	}
	t.Setenv(updateCheckEnv, "always")
	if got := updateMode(updateState{Mode: "fetch"}); got != updateModeFetch {
		t.Errorf("unknown env value must fall back to the stored mode, got %q", got)
	}
}

// Outpost versions are rolled out by the hosted plane: an update never
// carries one.
func TestShellMembersExcludeOutpost(t *testing.T) {
	names := shellMemberNames()
	for _, n := range names {
		if strings.Contains(n, "outpost") {
			t.Fatalf("shell members contain outpost: %v", names)
		}
	}
	for _, want := range []string{binmgr.BinaryName("bashy"), binmgr.BinaryName("bash"), binmgr.BinaryName("sh")} {
		found := false
		for _, n := range names {
			found = found || n == want
		}
		if !found {
			t.Errorf("shell members %v lack %s", names, want)
		}
	}
	all := productMemberNames()
	if all[len(all)-1] != binmgr.BinaryName("outpost") {
		t.Fatalf("the paired install must still carry outpost: %v", all)
	}
}

func TestReminderStartsOneCheckADay(t *testing.T) {
	f := newUpdateFixture(t, "v1.0.0")
	now := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	var buf bytes.Buffer
	maybeUpdateReminder([]string{"bashy", "todo", "list"}, &buf, now)
	maybeUpdateReminder([]string{"bashy", "todo", "list"}, &buf, now.Add(time.Minute))
	maybeUpdateReminder([]string{"bashy", "todo", "list"}, &buf, now.Add(23*time.Hour))
	if f.spawns != 1 {
		t.Fatalf("checks started = %d, want 1 within a day", f.spawns)
	}
	if buf.Len() != 0 {
		t.Fatalf("no release is known yet, yet a reminder was printed: %s", buf.String())
	}
	maybeUpdateReminder([]string{"bashy", "todo", "list"}, &buf, now.Add(25*time.Hour))
	if f.spawns != 2 {
		t.Fatalf("checks started = %d, want 2 after a day", f.spawns)
	}
}

func TestReminderOncePerDayForAgent(t *testing.T) {
	newUpdateFixture(t, "v1.0.0")
	now := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	if err := saveUpdateState(updateState{CheckedAt: now, Latest: "v1.2.0"}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	maybeUpdateReminder([]string{"bashy", "todo"}, &buf, now.Add(time.Minute))
	var line nudgeLine
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &line); err != nil {
		t.Fatalf("agent reminder is not one JSON line: %v\n%s", err, buf.String())
	}
	if line.Schema != nudgeSchemaVersion || line.Kind != "hint" {
		t.Errorf("reminder is not a %s hint: %+v", nudgeSchemaVersion, line)
	}
	for _, want := range []string{"v1.2.0", "v1.0.0", "bashy self update", "outpost is not changed", "--mode off"} {
		if !strings.Contains(line.Suggest, want) {
			t.Errorf("reminder lacks %q: %s", want, line.Suggest)
		}
	}
	buf.Reset()
	maybeUpdateReminder([]string{"bashy", "todo"}, &buf, now.Add(2*time.Hour))
	if buf.Len() != 0 {
		t.Fatalf("second reminder within a day: %s", buf.String())
	}
	maybeUpdateReminder([]string{"bashy", "todo"}, &buf, now.Add(26*time.Hour))
	if buf.Len() == 0 {
		t.Fatal("no reminder on the next day")
	}
}

func TestReminderAudience(t *testing.T) {
	now := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	seed := func(t *testing.T) {
		t.Helper()
		if err := saveUpdateState(updateState{CheckedAt: now, Latest: "v1.2.0", Fetched: "v1.2.0"}); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("person at a terminal gets a plain line", func(t *testing.T) {
		newUpdateFixture(t, "v1.0.0")
		seed(t)
		updateAgentDriven = func() bool { return false }
		updateStderrIsTTY = func() bool { return true }
		var buf bytes.Buffer
		maybeUpdateReminder([]string{"bashy", "todo"}, &buf, now)
		out := buf.String()
		if strings.HasPrefix(out, "{") || !strings.Contains(out, "bashy self update") || !strings.Contains(out, "already downloaded and verified") {
			t.Fatalf("plain reminder wrong: %q", out)
		}
	})
	t.Run("a script gets nothing and the reminder is kept", func(t *testing.T) {
		newUpdateFixture(t, "v1.0.0")
		seed(t)
		updateAgentDriven = func() bool { return false }
		var buf bytes.Buffer
		maybeUpdateReminder([]string{"bashy", "todo"}, &buf, now)
		if buf.Len() != 0 {
			t.Fatalf("script run printed: %q", buf.String())
		}
		if !loadUpdateState().NotifiedAt.IsZero() {
			t.Fatal("a reminder nobody read was counted as shown")
		}
	})
}

func TestReminderSilentCases(t *testing.T) {
	now := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	cases := map[string]func(t *testing.T, f *updateFixture) []string{
		"development build": func(t *testing.T, f *updateFixture) []string {
			updateCurrentVersion = func() string { return "" }
			return nil
		},
		"mode off": func(t *testing.T, f *updateFixture) []string {
			t.Setenv(updateCheckEnv, "off")
			return nil
		},
		"hints off": func(t *testing.T, f *updateFixture) []string {
			t.Setenv("BASHY_HINTS", "off")
			return nil
		},
		"CI": func(t *testing.T, f *updateFixture) []string {
			t.Setenv("CI", "true")
			return nil
		},
		"sealed": func(t *testing.T, f *updateFixture) []string {
			updateSealedOrOffline = func() bool { return true }
			return nil
		},
		"certification profile": func(t *testing.T, f *updateFixture) []string {
			t.Setenv("VSC_PROFILE", "cert")
			return nil
		},
		"release mirror": func(t *testing.T, f *updateFixture) []string {
			t.Setenv("BASHY_RELEASE_BASE", "https://mirror.example.invalid")
			return nil
		},
		"package manager install": func(t *testing.T, f *updateFixture) []string {
			if err := os.WriteFile(filepath.Join(filepath.Dir(f.exe()), ".outpost-installed-via"), []byte("brew\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			return nil
		},
		"the detached check itself": func(t *testing.T, f *updateFixture) []string {
			t.Setenv(updateCheckChildEnv, "1")
			return nil
		},
		"bashy self": func(t *testing.T, f *updateFixture) []string {
			return []string{"bashy", "self", "status"}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			f := newUpdateFixture(t, "v1.0.0")
			if err := saveUpdateState(updateState{CheckedAt: now, Latest: "v1.2.0"}); err != nil {
				t.Fatal(err)
			}
			args := setup(t, f)
			if args == nil {
				args = []string{"bashy", "todo", "list"}
			}
			var buf bytes.Buffer
			maybeUpdateReminder(args, &buf, now.Add(time.Hour))
			if buf.Len() != 0 {
				t.Fatalf("reminder printed: %s", buf.String())
			}
		})
	}
}

func TestRefreshFetchesOnlyInFetchMode(t *testing.T) {
	now := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	t.Run("notify", func(t *testing.T) {
		f := newUpdateFixture(t, "v1.0.0")
		t.Setenv(updateCheckEnv, updateModeNotify)
		st, err := refreshUpdateState(context.Background(), now)
		if err != nil || st.Latest != "v1.2.0" || st.Fetched != "" || len(f.fetches) != 0 {
			t.Fatalf("notify refresh: st=%+v fetches=%v err=%v", st, f.fetches, err)
		}
	})
	t.Run("fetch", func(t *testing.T) {
		f := newUpdateFixture(t, "v1.0.0")
		if err := saveUpdateState(updateState{Mode: updateModeFetch}); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			st, err := refreshUpdateState(context.Background(), now)
			if err != nil || st.Fetched != "v1.2.0" || st.Mode != updateModeFetch {
				t.Fatalf("fetch refresh %d: st=%+v err=%v", i, st, err)
			}
		}
		if len(f.fetches) != 1 {
			t.Fatalf("downloads = %v, want one for the same tag", f.fetches)
		}
	})
	t.Run("lookup failure names the retry", func(t *testing.T) {
		f := newUpdateFixture(t, "v1.0.0")
		f.lookErr = errors.New("dial tcp: no route")
		_, err := refreshUpdateState(context.Background(), now)
		if err == nil || !strings.Contains(err.Error(), "bashy self update --check --refresh") {
			t.Fatalf("error lacks the retry command: %v", err)
		}
		if loadUpdateState().CheckedAt.IsZero() {
			t.Fatal("a failed lookup must still stamp the day, or every command retries")
		}
	})
}

func TestSelfUpdateCheckReport(t *testing.T) {
	now := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	t.Run("newer release", func(t *testing.T) {
		newUpdateFixture(t, "v1.0.0")
		var buf bytes.Buffer
		if err := runSelfUpdateCheck(context.Background(), &buf, now, true, false); err != nil {
			t.Fatal(err)
		}
		var r updateReport
		if err := json.Unmarshal(buf.Bytes(), &r); err != nil {
			t.Fatalf("%v\n%s", err, buf.String())
		}
		if r.Schema != updateSchema || !r.Applies || !r.Available || r.Current != "v1.0.0" || r.Latest != "v1.2.0" || r.Command != "bashy self update" || r.Mode != updateModeFetch || !r.Fetched {
			t.Fatalf("report: %+v", r)
		}
	})
	t.Run("development build", func(t *testing.T) {
		f := newUpdateFixture(t, "")
		f.lookErr = errors.New("must not be called")
		var buf bytes.Buffer
		if err := runSelfUpdateCheck(context.Background(), &buf, now, true, true); err != nil {
			t.Fatal(err)
		}
		var r updateReport
		_ = json.Unmarshal(buf.Bytes(), &r)
		if r.Applies || r.Available || !strings.Contains(r.Reason, "development build") {
			t.Fatalf("report: %+v", r)
		}
	})
}

func TestSelfUpdateInstallsShellOnly(t *testing.T) {
	f := newUpdateFixture(t, "v1.0.0")
	bin := filepath.Dir(f.exe())
	outpost := filepath.Join(bin, binmgr.BinaryName("outpost"))
	if err := os.WriteFile(outpost, []byte("outpost as rolled out"), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)

	var dry bytes.Buffer
	if err := runSelfUpdate(context.Background(), &dry, now, "", true); err != nil {
		t.Fatal(err)
	}
	if len(f.fetches) != 0 || !strings.Contains(dry.String(), "would update bashy v1.0.0 -> v1.2.0") {
		t.Fatalf("dry run changed or said the wrong thing: fetches=%v out=%s", f.fetches, dry.String())
	}

	var out bytes.Buffer
	if err := runSelfUpdate(context.Background(), &out, now, "", false); err != nil {
		t.Fatal(err)
	}
	for _, name := range shellMemberNames() {
		got, err := os.ReadFile(filepath.Join(bin, name))
		if err != nil || string(got) != name+" v1.2.0" {
			t.Errorf("%s = %q, %v; want the v1.2.0 member", name, got, err)
		}
	}
	if got, _ := os.ReadFile(outpost); string(got) != "outpost as rolled out" {
		t.Fatalf("outpost was changed: %q", got)
	}
	if !strings.Contains(out.String(), "outpost was not changed") {
		t.Errorf("summary does not say outpost is untouched: %s", out.String())
	}
	if st := loadUpdateState(); st.Latest != "v1.2.0" {
		t.Errorf("state after update: %+v", st)
	}
}

func TestSelfUpdateRefusals(t *testing.T) {
	now := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	t.Run("development build names the two routes", func(t *testing.T) {
		newUpdateFixture(t, "")
		err := runSelfUpdate(context.Background(), &bytes.Buffer{}, now, "", false)
		if err == nil || !strings.Contains(err.Error(), "bashy update") || !strings.Contains(err.Error(), "bashy self install --version latest") {
			t.Fatalf("error: %v", err)
		}
	})
	t.Run("up to date installs nothing", func(t *testing.T) {
		f := newUpdateFixture(t, "v1.2.0")
		var out bytes.Buffer
		if err := runSelfUpdate(context.Background(), &out, now, "", false); err != nil {
			t.Fatal(err)
		}
		if len(f.fetches) != 0 || !strings.Contains(out.String(), "up to date") {
			t.Fatalf("fetches=%v out=%s", f.fetches, out.String())
		}
	})
	t.Run("package manager install", func(t *testing.T) {
		f := newUpdateFixture(t, "v1.0.0")
		if err := os.WriteFile(filepath.Join(filepath.Dir(f.exe()), ".outpost-installed-via"), []byte("brew\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		err := runSelfUpdate(context.Background(), &bytes.Buffer{}, now, "", false)
		if err == nil || !strings.Contains(err.Error(), "installed via brew") || len(f.fetches) != 0 {
			t.Fatalf("err=%v fetches=%v", err, f.fetches)
		}
	})
}
