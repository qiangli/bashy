// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Tests for the backup-pull Bash# command. A fake outpost (BACKUP_PULL_OUTPOST_BIN)
// serves a source folder, a reach answer and an elevation state; a fake bashy
// (BACKUP_PULL_BASHY_BIN) records the schedule calls. No real host, account or
// network is touched.
package backuppull

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	buildOnce sync.Once
	buildBin  string
	buildErr  error
	buildDir  string
)

func TestMain(m *testing.M) {
	var err error
	buildDir, err = os.MkdirTemp("", "backup-pull-*")
	if err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(buildDir)
	os.Exit(code)
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "cmd", "bashy")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("bashy repository root (cmd/bashy) not found above test file")
		}
		dir = parent
	}
}

// bashyBin is the bashy under test: BACKUP_PULL_TEST_BASHY when set (an
// already built candidate), else a build of ./cmd/bashy.
func bashyBin(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake outpost is a POSIX shell fixture")
	}
	if bin := os.Getenv("BACKUP_PULL_TEST_BASHY"); bin != "" {
		return bin
	}
	buildOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		bin := filepath.Join(buildDir, "bashy")
		cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/bashy")
		cmd.Dir = moduleRoot(t)
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = &buildError{err, string(out)}
			return
		}
		buildBin = bin
	})
	if buildErr != nil {
		t.Fatalf("build ./cmd/bashy: %v", buildErr)
	}
	return buildBin
}

type buildError struct {
	err error
	out string
}

func (e *buildError) Error() string { return e.err.Error() + "\n" + e.out }

// fakeOutpost answers reach from $FAKE_DIR/reach.json, lists $FAKE_DIR/src for
// ssh exec (or fails as an expired elevation when $FAKE_DIR/noelev exists) and
// copies from $FAKE_DIR/src for scp (truncating when $FAKE_DIR/short exists).
const fakeOutpost = `#!/bin/sh
D=$FAKE_DIR
echo "outpost $*" >> "$D/calls.log"
case "$1" in
reach) cat "$D/reach.json" ;;
ssh)
  if [ -f "$D/noelev" ]; then echo "client elevation expired; run outpost connect again" >&2; exit 1; fi
  cd "$D/src" && ls -l ;;
scp)
  name=$(basename "${2#*:}")
  if [ -f "$D/short" ]; then printf x > "$3"; else cp "$D/src/$name" "$3"; fi ;;
builtins) ;;
*) exit 2 ;;
esac
`

// fakeBashy records schedule calls and lists the jobs in $FAKE_DIR/jobs.json.
const fakeBashy = `#!/bin/sh
D=$FAKE_DIR
echo "bashy $*" >> "$D/calls.log"
case "$1 $2" in
"schedule list") cat "$D/jobs.json" 2>/dev/null || echo '{"jobs":[]}' ;;
"schedule add"|"schedule rm") ;;
*) exit 2 ;;
esac
`

type fixture struct {
	t              *testing.T
	dir, dst, bash string
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{t: t, dir: t.TempDir(), bash: bashyBin(t)}
	f.dst = filepath.Join(f.dir, "dst")
	must(t, os.MkdirAll(filepath.Join(f.dir, "src"), 0o755))
	must(t, os.WriteFile(filepath.Join(f.dir, "outpost"), []byte(fakeOutpost), 0o755))
	must(t, os.WriteFile(filepath.Join(f.dir, "fbashy"), []byte(fakeBashy), 0o755))
	f.src("backup-2026-12-01.zip", "first")
	f.src("backup-2026-12-02.zip", "second!")
	f.src("notes.txt", "not a backup")
	f.reach("lan")
	return f
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) src(name, body string) {
	must(f.t, os.WriteFile(filepath.Join(f.dir, "src", name), []byte(body), 0o644))
}

func (f *fixture) reach(link string) {
	route := "mesh"
	if link == "lan-route" {
		route, link = "lan", "lan"
	}
	body := `{"host":"prod","route":"` + route + `","endpoint":"mesh:peer (link=` + link + `)"}`
	must(f.t, os.WriteFile(filepath.Join(f.dir, "reach.json"), []byte(body), 0o644))
}

func (f *fixture) flag(name string, on bool) {
	p := filepath.Join(f.dir, name)
	if on {
		must(f.t, os.WriteFile(p, nil, 0o644))
	} else {
		os.Remove(p)
	}
}

func (f *fixture) run(args ...string) (string, int) {
	f.t.Helper()
	script := filepath.Join(moduleRoot(f.t), "examples", "backup-pull", "backup-pull.bsh")
	cmd := exec.Command(f.bash, append([]string{"--bashsharp", script}, args...)...)
	cmd.Env = append(os.Environ(), "FAKE_DIR="+f.dir, "BASHY_HINTS=off",
		"BACKUP_PULL_OUTPOST_BIN="+filepath.Join(f.dir, "outpost"),
		"BACKUP_PULL_BASHY_BIN="+filepath.Join(f.dir, "fbashy"))
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		f.t.Fatal(err)
	}
	return string(out), code
}

func (f *fixture) local() []string {
	entries, _ := os.ReadDir(f.dst)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

type pass struct {
	Schema, Source, State, Newest, Note string
	Copied, Failed                      int
}

func (f *fixture) status() pass {
	f.t.Helper()
	var p pass
	b, err := os.ReadFile(filepath.Join(f.dst, ".backup-pull.json"))
	must(f.t, err)
	must(f.t, json.Unmarshal(b, &p))
	return p
}

func TestNotOnLANWaitsAndTouchesNothing(t *testing.T) {
	f := newFixture(t)
	f.reach("wan")
	out, code := f.run("run", "prod:backups", f.dst)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if p := f.status(); p.State != "not-on-lan" || p.Copied != 0 {
		t.Fatalf("status %+v", p)
	}
	calls, _ := os.ReadFile(filepath.Join(f.dir, "calls.log"))
	if strings.Contains(string(calls), "ssh") || strings.Contains(string(calls), "scp") {
		t.Fatalf("contacted the peer off the LAN:\n%s", calls)
	}
}

func TestPullsOnlyMissingFilesAndNeverDeletes(t *testing.T) {
	f := newFixture(t)
	for _, link := range []string{"lan", "lan-route"} {
		f.reach(link)
		out, code := f.run("run", "prod:backups", f.dst, "--glob", "backup-*.zip")
		if code != 0 {
			t.Fatalf("%s: exit %d: %s", link, code, out)
		}
	}
	got := strings.Join(f.local(), " ")
	if got != ".backup-pull.json backup-2026-12-01.zip backup-2026-12-02.zip" {
		t.Fatalf("local copies: %s", got)
	}
	if p := f.status(); p.State != "ok" || p.Copied != 0 || p.Newest == "" {
		t.Fatalf("second pass should copy nothing: %+v", p)
	}
	// A file gone from the source stays here; a new one arrives alone.
	must(t, os.Remove(filepath.Join(f.dir, "src", "backup-2026-12-01.zip")))
	f.src("backup-2026-12-03.zip", "third")
	f.run("run", "prod:backups", f.dst, "--glob", "backup-*.zip")
	if p := f.status(); p.Copied != 1 {
		t.Fatalf("want 1 new copy: %+v", p)
	}
	if _, err := os.Stat(filepath.Join(f.dst, "backup-2026-12-01.zip")); err != nil {
		t.Fatal("a copy was deleted because the source dropped it")
	}
}

func TestShortCopyIsDiscardedAndRetried(t *testing.T) {
	f := newFixture(t)
	f.flag("short", true)
	_, code := f.run("run", "prod:backups", f.dst, "--glob", "backup-*.zip")
	if code != 5 || f.status().State != "partial" {
		t.Fatalf("exit %d, status %+v", code, f.status())
	}
	if got := strings.Join(f.local(), " "); got != ".backup-pull.json" {
		t.Fatalf("partial files kept: %s", got)
	}
	f.flag("short", false)
	if _, code := f.run("run", "prod:backups", f.dst, "--glob", "backup-*.zip"); code != 0 || f.status().Copied != 2 {
		t.Fatalf("retry: exit %d, %+v", code, f.status())
	}
}

func TestExpiredElevationIsRecorded(t *testing.T) {
	f := newFixture(t)
	f.flag("noelev", true)
	_, code := f.run("run", "prod:backups", f.dst)
	if p := f.status(); code != 4 || p.State != "needs-elevation" || !strings.Contains(p.Note, "outpost connect prod") {
		t.Fatalf("exit %d, %+v", code, p)
	}
}

func TestStatusFlagsAStaleCopy(t *testing.T) {
	f := newFixture(t)
	f.run("run", "prod:backups", f.dst)
	if _, code := f.run("status", f.dst); code != 0 {
		t.Fatalf("fresh copy: exit %d", code)
	}
	old := time.Now().Add(-48 * time.Hour)
	for _, n := range f.local() {
		must(t, os.Chtimes(filepath.Join(f.dst, n), old, old))
	}
	if out, code := f.run("status", f.dst); code != 3 || !strings.Contains(out, "limit 26h") {
		t.Fatalf("stale copy: exit %d: %s", code, out)
	}
}

func TestAddRegistersOneHourlyJobAndRmRemovesIt(t *testing.T) {
	f := newFixture(t)
	must(t, os.WriteFile(filepath.Join(f.dir, "jobs.json"),
		[]byte(`{"jobs":[{"id":"old1","name":"backup-pull prod:backups"},{"id":"other","name":"something else"}]}`), 0o644))
	out, code := f.run("add", "prod:backups", f.dst, "--glob", "backup-*.zip")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	calls, _ := os.ReadFile(filepath.Join(f.dir, "calls.log"))
	c := string(calls)
	for _, want := range []string{
		"bashy schedule rm old1",
		"bashy schedule add --every 1h --name backup-pull prod:backups -- " + filepath.Join(f.dir, "fbashy") + " backup-pull run prod:backups " + f.dst + " --glob backup-*.zip",
		"outpost builtins set --service schedule=on",
	} {
		if !strings.Contains(c, want) {
			t.Errorf("missing %q in:\n%s", want, c)
		}
	}
	if strings.Contains(c, "schedule rm other") {
		t.Errorf("removed another job:\n%s", c)
	}
	if _, code := f.run("rm", "prod:backups", f.dst); code != 0 {
		t.Fatalf("rm exit %d", code)
	}
}

func TestUsage(t *testing.T) {
	f := newFixture(t)
	for _, args := range [][]string{{}, {"run", "nohost", f.dst}, {"run", "prod:x"}, {"bogus", "a:b", "c"}} {
		if _, code := f.run(args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	if out, code := f.run("--skill"); code != 0 || !strings.Contains(out, "name: backup-pull") {
		t.Errorf("--skill: exit %d: %s", code, out)
	}
}

func TestWindowSkipsOffHoursWithoutContactingThePeer(t *testing.T) {
	f := newFixture(t)
	for _, tc := range []struct{ window, now, state string }{
		{"14:00-22:00", "13:59", "outside-window"},
		{"14:00-22:00", "14:00", "ok"},
		{"14:00-22:00", "22:00", "outside-window"},
		{"22:00-06:00", "23:30", "ok"},
		{"22:00-06:00", "05:59", "ok"},
		{"22:00-06:00", "12:00", "outside-window"},
		{"22:00-00:00", "00:00", "outside-window"},
	} {
		os.Remove(filepath.Join(f.dir, "calls.log"))
		t.Setenv("BACKUP_PULL_NOW", tc.now)
		if _, code := f.run("run", "prod:backups", f.dst, "--window", tc.window); code != 0 {
			t.Fatalf("%s at %s: exit %d", tc.window, tc.now, code)
		}
		if got := f.status().State; got != tc.state {
			t.Errorf("%s at %s: state %s, want %s", tc.window, tc.now, got, tc.state)
		}
		calls, _ := os.ReadFile(filepath.Join(f.dir, "calls.log"))
		if tc.state == "outside-window" && len(calls) > 0 {
			t.Errorf("%s at %s: contacted the peer off hours:\n%s", tc.window, tc.now, calls)
		}
	}
}

func TestAddWithWindowFiresOnlyInsideIt(t *testing.T) {
	for _, tc := range []struct{ every, window, cron string }{
		{"30m", "14:00-22:00", "*/30 14-21 * * *"},
		{"1h", "14:30-22:00", "30 14-21 * * *"},
		{"2h", "08:00-20:00", "0 8-19/2 * * *"},
		{"30m", "22:00-06:00", "*/30 22-23,0-5 * * *"},
		{"1h", "22:00-00:00", "0 22-23 * * *"},
	} {
		f := newFixture(t)
		if out, code := f.run("add", "prod:backups", f.dst, "--every", tc.every, "--window", tc.window); code != 0 {
			t.Fatalf("%v: exit %d: %s", tc, code, out)
		}
		calls, _ := os.ReadFile(filepath.Join(f.dir, "calls.log"))
		want := "bashy schedule add --cron " + tc.cron + " --name backup-pull prod:backups -- " +
			filepath.Join(f.dir, "fbashy") + " backup-pull run prod:backups " + f.dst + " --glob * --window " + tc.window
		if !strings.Contains(string(calls), want) {
			t.Errorf("%v: missing %q in:\n%s", tc, want, calls)
		}
	}
	f := newFixture(t)
	if _, code := f.run("add", "prod:backups", f.dst, "--every", "45m", "--window", "14:00-22:00"); code != 2 {
		t.Errorf("45m inside a window: exit %d, want 2", code)
	}
	if _, code := f.run("run", "prod:backups", f.dst, "--window", "25:00-01:00"); code != 2 {
		t.Errorf("bad window: exit %d, want 2", code)
	}
}
