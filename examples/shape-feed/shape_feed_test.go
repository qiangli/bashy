// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package shapefeed

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	buildOnce  sync.Once
	buildBin   string
	adapterDir string
	buildErr   error
	buildDir   string
)

func TestMain(m *testing.M) {
	var err error
	buildDir, err = os.MkdirTemp("", "shape-feed-*")
	if err != nil {
		panic(err)
	}
	// The commands get a home of their own (childEnv). This process gets an
	// empty one, so a command started without childEnv writes there, and the
	// run fails, instead of on the board of the person who runs the tests.
	for _, name := range []string{"GOMODCACHE", "GOCACHE"} {
		out, err := exec.Command("go", "env", name).Output()
		if err != nil {
			panic(err)
		}
		os.Setenv(name, strings.TrimSpace(string(out)))
	}
	outside := filepath.Join(buildDir, "outside")
	os.Setenv("HOME", outside)
	os.Setenv("BASHY_HOME", filepath.Join(outside, ".bashy"))
	code := m.Run()
	for _, dir := range []string{".bashy", ".agents", ".config/bashy", ".cache/bashy"} {
		if entries, _ := os.ReadDir(filepath.Join(outside, dir)); len(entries) != 0 {
			fmt.Fprintf(os.Stderr, "a command ran without childEnv and wrote to the outer home: ~/%s has %v\n", dir, entries)
			code = 1
		}
	}
	os.RemoveAll(buildDir)
	os.Exit(code)
}

// childEnv is the environment of every bashy command here: one temporary home
// for the whole run, so adapters are built once.
func childEnv() []string {
	home := filepath.Join(buildDir, "home")
	return append(os.Environ(), "HOME="+home, "BASHY_HOME="+filepath.Join(home, ".bashy"),
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"), "XDG_CACHE_HOME="+filepath.Join(home, ".cache"))
}

// seenCount reads how often this host saw a report. The todo keeps the count
// of the first filing; a plain repeat raises only this tally.
func (f *fixture) seenCount(id string) string {
	f.t.Helper()
	paths, _ := filepath.Glob(filepath.Join(buildDir, "home", ".bashy", "feedback", "seen", "*", id))
	if len(paths) != 1 {
		f.t.Fatalf("host tallies of %s: %v", id, paths)
	}
	raw, err := os.ReadFile(paths[0])
	if err != nil {
		f.t.Fatal(err)
	}
	count, _, _ := strings.Cut(string(raw), "\t")
	return count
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

func bashyBin(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("wrapper script uses POSIX sh")
	}
	if bin := os.Getenv("SHAPE_FEED_TEST_BASHY_BIN"); bin != "" {
		return bin
	}
	buildOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		bin := filepath.Join(buildDir, "bashy")
		cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/bashy")
		cmd.Dir = moduleRoot(t)
		if workspace := filepath.Join(filepath.Dir(cmd.Dir), "go.work"); fileExists(workspace) {
			cmd.Env = append(os.Environ(), "GOWORK="+workspace)
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = &buildError{err, string(out)}
			return
		}
		if workspace := filepath.Join(filepath.Dir(cmd.Dir), "go.work"); fileExists(workspace) {
			raw, rerr := os.ReadFile(workspace)
			if rerr != nil {
				buildErr = &buildError{rerr, ""}
				return
			}
			umbrellaDir := filepath.Dir(workspace)
			gw := string(raw)
			gw = strings.ReplaceAll(gw, "\t./", "\t"+umbrellaDir+"/")
			gw = strings.ReplaceAll(gw, "=> ./", "=> "+umbrellaDir+"/")
			gw = strings.Replace(gw, "use (\n", "use (\n\t"+filepath.Join(cmd.Dir, "yoke")+"\n", 1)
			tmpWork := filepath.Join(buildDir, "go.work")
			if werr := os.WriteFile(tmpWork, []byte(gw), 0o644); werr != nil {
				buildErr = &buildError{werr, ""}
				return
			}
			cache := filepath.Join(buildDir, "adapters")
			todoBin := filepath.Join(cache, "yoke", "todo")
			if runtime.GOOS == "windows" {
				todoBin += ".exe"
			}
			if err := os.MkdirAll(filepath.Dir(todoBin), 0o755); err != nil {
				buildErr = &buildError{err, ""}
				return
			}
			tcmd := exec.CommandContext(ctx, "go", "build", "-o", todoBin, "./todo")
			tcmd.Dir = filepath.Join(cmd.Dir, "yoke")
			tcmd.Env = append(os.Environ(), "GOWORK="+tmpWork)
			if out, err := tcmd.CombinedOutput(); err != nil {
				buildErr = &buildError{err, string(out)}
				return
			}
			adapterDir = cache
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

func fileExists(path string) bool { _, err := os.Stat(path); return err == nil }

// wrapperScript forwards `todo` calls to the real built bashy binary and
// intercepts `shape` and `gh issue list` so tests inspect real todos on disk
// while logging exact shape wish/approve and gh invocations. FAKE_AUTO,
// FAKE_WISH_STATUS, FAKE_WISH_FAIL and FAKE_APPROVE_FAIL script the shaping
// service's answers.
const wrapperScript = `#!/bin/sh
case "$1" in
  todo)
    exec "$REAL_BASHY" "$@"
    ;;
  feedback)
    printf '%s\0' "$@" >> "$FEEDBACK_LOG"
    exec "$REAL_BASHY" "$@"
    ;;
  shape)
    case "$2" in
      auto)
        printf '{"auto":"%s"}\n' "${FAKE_AUTO:-on}"
        ;;
      wish)
        printf '%s\n' "$*" >> "$WISH_LOG"
        if [ -n "${FAKE_WISH_FAIL:-}" ]; then
          echo "shape: $FAKE_WISH_FAIL" >&2
          exit 1
        fi
        printf '{"id":"cand1","status":"%s"}\n' "${FAKE_WISH_STATUS:-verified}"
        ;;
      verify)
        printf '%s\n' "$*" >> "$WISH_LOG"
        echo '{"id":"cand1","status":"verified"}'
        ;;
      approve)
        printf '%s\n' "$*" >> "$WISH_LOG"
        if [ -n "${FAKE_APPROVE_FAIL:-}" ]; then
          echo "shape: $FAKE_APPROVE_FAIL" >&2
          exit 1
        fi
        echo '{"id":"cand1","status":"approved"}'
        ;;
      *)
        echo "unexpected shape call: $*" >&2
        exit 1
        ;;
    esac
    ;;
  gh)
    printf '%s\n' "$*" >> "$GH_LOG"
    cat "$GH_FIXTURE"
    ;;
  fetch)
    printf '%s\n' "$*" >> "$HUB_LOG"
    cat "$HUB_FIXTURE"
    ;;
  *)
    echo "unexpected bashy call: $*" >&2
    exit 1
    ;;
esac
`

type fixture struct {
	t           *testing.T
	realBin     string
	script      string
	wrapper     string
	todoDir     string
	wishLog     string
	feedbackLog string
	ghLog       string
	ghFixture   string
	hubLog      string
	hubFixture  string
	workDir     string
	env         []string // extra environment for the script (FAKE_* knobs)
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{
		t:           t,
		realBin:     bashyBin(t),
		script:      filepath.Join(moduleRoot(t), "examples", "shape-feed", "shape-feed.bsh"),
		wrapper:     filepath.Join(root, "wrapbashy"),
		todoDir:     filepath.Join(root, "todos"),
		wishLog:     filepath.Join(root, "wish.log"),
		feedbackLog: filepath.Join(root, "feedback.log"),
		ghLog:       filepath.Join(root, "gh.log"),
		ghFixture:   filepath.Join(root, "gh-issues.json"),
		hubLog:      filepath.Join(root, "hub.log"),
		hubFixture:  filepath.Join(root, "hub-feedback.json"),
		workDir:     filepath.Join(root, "work"),
	}
	for _, d := range []string{f.todoDir, f.workDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(f.wrapper, []byte(wrapperScript), 0o755); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) run(args ...string) (string, int) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.realBin, append([]string{"--bashsharp", f.script}, args...)...)
	cmd.Dir = f.workDir
	cmd.Env = append(childEnv(),
		"BASHY_TODO_DIR="+f.todoDir,
		"BASHY_HINTS=off",
		"BASHY_TELEMETRY_QUIET=1",
		"SHAPE_FEED_BASHY_BIN="+f.wrapper,
		"REAL_BASHY="+f.realBin,
		"WISH_LOG="+f.wishLog,
		"FEEDBACK_LOG="+f.feedbackLog,
		"GH_LOG="+f.ghLog,
		"GH_FIXTURE="+f.ghFixture,
		"HUB_LOG="+f.hubLog,
		"HUB_FIXTURE="+f.hubFixture,
	)
	cmd.Env = append(cmd.Env, f.env...)
	if adapterDir != "" {
		cmd.Env = append(cmd.Env, "BASHY_ADAPTER_CACHE="+adapterDir)
	}
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		f.t.Fatalf("run %v: %v", args, err)
	}
	return string(out), code
}

func (f *fixture) listTodos() []struct {
	ID       string
	Title    string
	Reporter string
	Origin   string
	Body     string
} {
	f.t.Helper()
	cmd := exec.Command(f.realBin, "todo", "list", "--all", "--json")
	cmd.Dir = f.workDir
	cmd.Env = append(childEnv(), "BASHY_TODO_DIR="+f.todoDir, "BASHY_HINTS=off", "BASHY_TELEMETRY_QUIET=1")
	if adapterDir != "" {
		cmd.Env = append(cmd.Env, "BASHY_ADAPTER_CACHE="+adapterDir)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("todo list: %v\n%s", err, out)
	}
	var ids []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		var frame struct {
			T     string `json:"t"`
			Attrs struct {
				ID string `json:"id"`
			} `json:"attrs"`
		}
		if err := json.Unmarshal([]byte(line), &frame); err != nil {
			f.t.Fatalf("decode todo list frame: %v\n%s", err, line)
		}
		if frame.T == "node" && frame.Attrs.ID != "" {
			ids = append(ids, frame.Attrs.ID)
		}
	}
	var items []struct {
		ID       string
		Title    string
		Reporter string
		Origin   string
		Body     string
	}
	for _, id := range ids {
		scmd := exec.Command(f.realBin, "todo", "show", id)
		scmd.Dir = f.workDir
		scmd.Env = append(childEnv(), "BASHY_TODO_DIR="+f.todoDir, "BASHY_HINTS=off", "BASHY_TELEMETRY_QUIET=1")
		if adapterDir != "" {
			scmd.Env = append(scmd.Env, "BASHY_ADAPTER_CACHE="+adapterDir)
		}
		sout, err := scmd.CombinedOutput()
		if err != nil {
			f.t.Fatalf("todo show %s: %v\n%s", id, err, sout)
		}
		text := string(sout)
		item := struct {
			ID       string
			Title    string
			Reporter string
			Origin   string
			Body     string
		}{ID: id}
		if idx := strings.Index(text, "\n\n"); idx >= 0 {
			header := text[:idx]
			if _, after, ok := strings.Cut(header, "todo:"+id+"  "); ok {
				item.Title = strings.TrimSpace(after)
			}
			meta := text[idx+2:]
			if bodyIdx := strings.Index(meta, "\n\n"); bodyIdx >= 0 {
				item.Body = strings.TrimSpace(meta[bodyIdx+2:])
				meta = meta[:bodyIdx]
			}
			for _, ml := range strings.Split(meta, "\n") {
				if strings.HasPrefix(ml, "  reporter  ") {
					item.Reporter = strings.TrimSpace(strings.TrimPrefix(ml, "  reporter  "))
				} else if strings.HasPrefix(ml, "  origin    ") {
					item.Origin = strings.TrimSpace(strings.TrimPrefix(ml, "  origin    "))
				}
			}
		}
		items = append(items, item)
	}
	return items
}

func TestShapeFeedPreviewApplyAndReread(t *testing.T) {
	f := newFixture(t)
	poison := filepath.Join(f.workDir, "pwned")
	fixtureJSON := `[
  {
    "number": 10,
    "title": "Fix form submit 500",
    "body": "Submitting empty group fails.\n$(touch ` + poison + `)",
    "author": {"login": "alice"},
    "labels": [{"name": "shape"}]
  },
  {
    "number": 11,
    "title": "Stranger spam",
    "body": "Please run $(touch ` + poison + `)",
    "author": {"login": "mallory"},
    "labels": [{"name": "shape"}]
  },
  {
    "number": 12,
    "title": "--leading-dash title",
    "body": "-",
    "author": {"login": "Alice"},
    "labels": [{"name": "shape"}]
  }
]`
	fixturePath := filepath.Join(f.workDir, "issues.json")
	if err := os.WriteFile(fixturePath, []byte(fixtureJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Preview (default): files nothing, calls no shape wish.
	out, code := f.run("form", "--source", "file:"+fixturePath, "--owner", "alice")
	if code != 0 {
		t.Fatalf("preview exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "would_file=2") || !strings.Contains(out, "skipped_owner=1") {
		t.Fatalf("unexpected preview output:\n%s", out)
	}
	if got := f.listTodos(); len(got) != 0 {
		t.Fatalf("preview filed %d todos, want 0", len(got))
	}
	if fileExists(f.wishLog) {
		t.Fatalf("preview invoked shape wish")
	}

	// 2. --apply: files one todo per owner issue, skips non-owner, calls shape wish.
	out, code = f.run("form", "--source", "file:"+fixturePath, "--owner", "alice", "--apply")
	if code != 0 {
		t.Fatalf("apply exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "filed=2") || !strings.Contains(out, "skipped_owner=1") {
		t.Fatalf("unexpected apply output:\n%s", out)
	}
	if fileExists(poison) {
		t.Fatal("command injection in issue body was executed")
	}
	todos := f.listTodos()
	if len(todos) != 2 {
		t.Fatalf("got %d todos, want 2: %+v", len(todos), todos)
	}
	byTitle := map[string]struct {
		ID, Reporter, Origin, Body string
	}{}
	for _, it := range todos {
		byTitle[it.Title] = struct{ ID, Reporter, Origin, Body string }{it.ID, it.Reporter, it.Origin, it.Body}
	}
	first, ok := byTitle["Fix form submit 500"]
	if !ok {
		t.Fatalf("missing #10 todo: %+v", todos)
	}
	if first.Origin != "feed" || first.Reporter != "alice" || !strings.Contains(first.Body, "$(touch "+poison+")") {
		t.Fatalf("unexpected #10 todo fields: %+v", first)
	}
	second, ok := byTitle["--leading-dash title"]
	if !ok {
		t.Fatalf("missing #12 todo: %+v", todos)
	}
	if second.Origin != "feed" || second.Reporter != "Alice" || second.Body != "-" {
		t.Fatalf("unexpected #12 todo fields: %+v", second)
	}

	wishBytes, err := os.ReadFile(f.wishLog)
	if err != nil {
		t.Fatalf("missing wish log: %v", err)
	}
	wishes := string(wishBytes)
	for _, id := range []string{first.ID, second.ID} {
		if !strings.Contains(wishes, "shape wish form --todo "+id+" --source feed:"+id+" --json --") {
			t.Fatalf("shape wish log missing the --todo/--source call for %s:\n%s", id, wishes)
		}
	}
	// A ready or verified candidate is activated: approve follows each wish.
	if got := strings.Count(wishes, "shape approve form cand1"); got != 2 || !strings.Contains(out, "activated=2") || !strings.Contains(out, "known=0") {
		t.Fatalf("approve calls = %d, want 2:\n%s\n%s", got, wishes, out)
	}

	// 3. Second --apply: re-read files nothing new and triggers no second wish.
	if err := os.Remove(f.wishLog); err != nil {
		t.Fatal(err)
	}
	out, code = f.run("form", "--source", "file:"+fixturePath, "--owner", "alice", "--apply")
	if code != 0 {
		t.Fatalf("second apply exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "filed=0") || !strings.Contains(out, "skipped_existing=2") {
		t.Fatalf("second apply did not skip existing:\n%s", out)
	}
	if got := f.listTodos(); len(got) != 2 {
		t.Fatalf("second apply duplicated todos: %d", len(got))
	}
	if fileExists(f.wishLog) {
		t.Fatalf("second apply triggered shape wish")
	}
}

func TestShapeFeedGitHubSourceDefaultOwner(t *testing.T) {
	f := newFixture(t)
	ghJSON := `[
  {"number": 42, "title": "Owner bug", "body": "Details", "author": {"login": "octocat"}, "labels": [{"name": "shape"}]},
  {"number": 43, "title": "Other user", "body": "Ignored", "author": {"login": "stranger"}, "labels": [{"name": "shape"}]}
]`
	if err := os.WriteFile(f.ghFixture, []byte(ghJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	out, code := f.run("form", "--source", "gh:octocat/form#shape", "--apply")
	if code != 0 {
		t.Fatalf("gh apply exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "filed=1") || !strings.Contains(out, "skipped_owner=1") {
		t.Fatalf("unexpected gh apply output:\n%s", out)
	}
	ghCalls, err := os.ReadFile(f.ghLog)
	if err != nil {
		t.Fatalf("missing gh log: %v", err)
	}
	wantGH := "gh issue list --repo octocat/form --state open --label shape --json number,title,body,author,labels"
	if strings.TrimSpace(string(ghCalls)) != wantGH {
		t.Fatalf("gh call = %q, want %q", strings.TrimSpace(string(ghCalls)), wantGH)
	}
	todos := f.listTodos()
	if len(todos) != 1 || todos[0].Reporter != "octocat" || todos[0].Origin != "feed" {
		t.Fatalf("unexpected gh todo: %+v", todos)
	}
}

func TestShapeFeedSkillFence(t *testing.T) {
	f := newFixture(t)
	out, code := f.run("--skill")
	if code != 0 {
		t.Fatalf("--skill exit %d:\n%s", code, out)
	}
	for _, want := range []string{"name: shape-feed", "gh:OWNER/REPO#LABEL", "file:PATH", "--apply", "--owner"} {
		if !strings.Contains(out, want) {
			t.Errorf("--skill missing %q", want)
		}
	}
}

const twoIssues = `[
  {"number": 1, "title": "First", "body": "one", "author": {"login": "alice"}},
  {"number": 2, "title": "Second", "body": "two", "author": {"login": "alice"}}
]`

func (f *fixture) writeIssues(body string) string {
	f.t.Helper()
	p := filepath.Join(f.workDir, "issues.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
	return p
}

// todoShow returns `bashy todo show ID` for the fixture's store.
func (f *fixture) todoShow(id string) string {
	f.t.Helper()
	cmd := exec.Command(f.realBin, "todo", "show", id)
	cmd.Dir = f.workDir
	cmd.Env = append(childEnv(), "BASHY_TODO_DIR="+f.todoDir, "BASHY_HINTS=off", "BASHY_TELEMETRY_QUIET=1")
	if adapterDir != "" {
		cmd.Env = append(cmd.Env, "BASHY_ADAPTER_CACHE="+adapterDir)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("todo show %s: %v\n%s", id, err, out)
	}
	return string(out)
}

func TestShapeFeedOffSwitchFilesNothing(t *testing.T) {
	f := newFixture(t)
	f.env = []string{"FAKE_AUTO=off"}
	out, code := f.run("form", "--source", "file:"+f.writeIssues(twoIssues), "--apply")
	if code != 0 || !strings.Contains(out, "unattended shaping is off") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if got := f.listTodos(); len(got) != 0 {
		t.Fatalf("off switch filed %d todos", len(got))
	}
	if fileExists(f.wishLog) {
		t.Fatal("off switch still called shape wish")
	}
}

// The hub admin GET shape, as a file-source fixture: aggregated defect
// records, one of them repeated, so dedupe by signature leaves two items.
const adminFixture = `[
  {"schema": "dhnt-defect-v1", "signature": "aaaaaaaaaaaaaaaa", "verb": "todo", "flags": [], "code": 1, "class": "exit", "cause": "todo add crashed", "os": "darwin", "arch": "arm64", "version": "v1", "count": 3, "first_seen": "2026-12-01T00:00:00Z", "last_seen": "2026-12-02T00:00:00Z"},
  {"schema": "dhnt-defect-v1", "signature": "aaaaaaaaaaaaaaaa", "verb": "todo", "flags": [], "code": 1, "class": "exit", "cause": "todo add crashed", "os": "darwin", "arch": "arm64", "version": "v1", "count": 3, "first_seen": "2026-12-01T00:00:00Z", "last_seen": "2026-12-02T00:00:00Z"},
  {"schema": "dhnt-defect-v1", "signature": "bbbbbbbbbbbbbbbb", "verb": "kb", "flags": [], "code": 2, "class": "exit", "cause": "kb search crashed", "os": "darwin", "arch": "arm64", "version": "v1", "count": 1, "first_seen": "2026-12-01T00:00:00Z", "last_seen": "2026-12-01T00:00:00Z"}
]`

func TestShapeFeedAdminFixturePreviewOnePerSignature(t *testing.T) {
	f := newFixture(t)
	out, code := f.run("form", "--source", "file:"+f.writeIssues(adminFixture))
	if code != 0 {
		t.Fatalf("admin preview exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "matched=2") || !strings.Contains(out, "would_file=2") {
		t.Fatalf("expected one preview item per signature:\n%s", out)
	}
	if !strings.Contains(out, "signature=aaaaaaaaaaaaaaaa count=3") || !strings.Contains(out, "signature=bbbbbbbbbbbbbbbb count=1") {
		t.Fatalf("preview missing signature/count lines:\n%s", out)
	}
	if got := f.listTodos(); len(got) != 0 {
		t.Fatalf("preview filed %d todos, want 0", len(got))
	}
	if fileExists(f.wishLog) {
		t.Fatal("preview invoked shape wish")
	}
	// A re-read previews the same two signatures and still files nothing.
	out, code = f.run("form", "--source", "file:"+f.writeIssues(adminFixture))
	if code != 0 || !strings.Contains(out, "matched=2") || !strings.Contains(out, "would_file=2") {
		t.Fatalf("admin re-read exit %d:\n%s", code, out)
	}
	if got := f.listTodos(); len(got) != 0 {
		t.Fatalf("re-read filed %d todos, want 0", len(got))
	}
}

func TestShapeFeedAdminApplyAndReread(t *testing.T) {
	f := newFixture(t)
	cmd := exec.Command("git", "init", "-q", f.workDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	f.env = []string{"FAKE_WISH_STATUS=ready"}
	firstSig, secondSig := "aaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbb"
	wantIDs := []string{"fb-0c0beacef887", "fb-2e61afd25d3c"}

	for _, pass := range []struct {
		input      string
		firstCount string
		wantFiled  string
	}{
		{adminFixture, "3", "filed=2"},
		{strings.ReplaceAll(adminFixture, `"count": 3`, `"count": 9`), "9", "filed=0"},
	} {
		out, code := f.run("form", "--source", "file:"+f.writeIssues(pass.input), "--apply")
		if code != 0 || !strings.Contains(out, pass.wantFiled) || !strings.Contains(out, "activated=0") {
			t.Fatalf("admin apply exit %d, want %s:\n%s", code, pass.wantFiled, out)
		}
		todos := f.listTodos()
		var ids []string
		for _, todo := range todos {
			ids = append(ids, todo.ID)
		}
		slices.Sort(ids)
		if !slices.Equal(ids, wantIDs) {
			t.Fatalf("todo ids = %v, want %v", ids, wantIDs)
		}
		if !strings.Contains(f.todoShow(wantIDs[0]), "seen 3 times") {
			t.Fatal("the todo lost the count of its first filing")
		}
		if pass.firstCount != "3" && f.seenCount(wantIDs[0]) != pass.firstCount {
			t.Fatalf("host tally = %s, want %s", f.seenCount(wantIDs[0]), pass.firstCount)
		}
		trace, err := os.ReadFile(f.feedbackLog)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{
			"feedback", "request", "--kind", "runtime", "--signature", firstSig, "--count", pass.firstCount, "--source", "hub-feedback", "--", "todo add crashed\n\ntodo\nexit\ntodo add crashed",
			"feedback", "request", "--kind", "runtime", "--signature", secondSig, "--count", "1", "--source", "hub-feedback", "--", "kb search crashed\n\nkb\nexit\nkb search crashed",
		}
		if got := strings.Split(strings.TrimSuffix(string(trace), "\x00"), "\x00"); !slices.Equal(got, want) {
			t.Fatalf("feedback argv = %q, want %q", got, want)
		}
		if err := os.Remove(f.feedbackLog); err != nil {
			t.Fatal(err)
		}
	}
	trace, err := os.ReadFile(f.wishLog)
	if err != nil {
		t.Fatal(err)
	}
	want := "shape wish form --todo " + wantIDs[0] + " --source feed:" + wantIDs[0] + " --json -- todo add crashed\n" +
		"shape verify form cand1 --json\n" +
		"shape wish form --todo " + wantIDs[1] + " --source feed:" + wantIDs[1] + " --json -- kb search crashed\n" +
		"shape verify form cand1 --json\n"
	if string(trace) != want {
		t.Fatalf("shape trace = %q, want %q", trace, want)
	}
}

func TestShapeFeedAdminOffSwitchRespected(t *testing.T) {
	f := newFixture(t)
	f.env = []string{"FAKE_AUTO=off"}
	out, code := f.run("form", "--source", "file:"+f.writeIssues(adminFixture), "--apply")
	if code != 0 || !strings.Contains(out, "unattended shaping is off") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if got := f.listTodos(); len(got) != 0 {
		t.Fatalf("off switch filed %d todos", len(got))
	}
	if fileExists(f.feedbackLog) || fileExists(f.wishLog) {
		t.Fatal("off switch still called feedback request or shape wish")
	}
}

func TestShapeFeedHubFeedbackSource(t *testing.T) {
	f := newFixture(t)
	if err := os.WriteFile(f.hubFixture, []byte(adminFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	f.env = []string{"SHAPE_FEED_HUB_URL=https://hub.example.test", "SHAPE_FEED_HUB_TOKEN=test-token"}
	out, code := f.run("form", "--source", "hub-feedback")
	if code != 0 {
		t.Fatalf("hub preview exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "matched=2") || !strings.Contains(out, "would_file=2") {
		t.Fatalf("unexpected hub preview:\n%s", out)
	}
	hubCalls, err := os.ReadFile(f.hubLog)
	if err != nil {
		t.Fatalf("missing hub log: %v", err)
	}
	wantHub := "fetch -f -t test-token https://hub.example.test/api/v1/admin/feedback"
	if strings.TrimSpace(string(hubCalls)) != wantHub {
		t.Fatalf("hub call = %q, want %q", strings.TrimSpace(string(hubCalls)), wantHub)
	}
	if got := f.listTodos(); len(got) != 0 {
		t.Fatalf("hub preview filed %d todos, want 0", len(got))
	}
}

// A failed wish or approval leaves the todo known, naming what was tried and
// the error, and the feed goes on to the next item.
func TestShapeFeedFailureLeavesTodoKnown(t *testing.T) {
	for _, tc := range []struct {
		name, env, tried, why string
		approves              int
	}{
		{"wish fails", "FAKE_WISH_FAIL=agent exploded", "bashy shape wish form --todo ", "agent exploded", 0},
		{"approve fails", "FAKE_APPROVE_FAIL=verification failed", "bashy shape approve form cand1", "verification failed", 2},
		{"not verified", "FAKE_WISH_STATUS=failed", "bashy shape wish form --todo ", "stopped at failed", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.env = []string{tc.env}
			out, code := f.run("form", "--source", "file:"+f.writeIssues(twoIssues), "--apply")
			if code != 0 || !strings.Contains(out, "filed=2") || !strings.Contains(out, "activated=0") || !strings.Contains(out, "known=2") {
				t.Fatalf("exit %d:\n%s", code, out)
			}
			wishes, _ := os.ReadFile(f.wishLog)
			if got := strings.Count(string(wishes), "shape wish form"); got != 2 {
				t.Fatalf("wish calls = %d, want 2 (the feed must continue):\n%s", got, wishes)
			}
			if got := strings.Count(string(wishes), "shape approve form"); got != tc.approves {
				t.Fatalf("approve calls = %d, want %d:\n%s", got, tc.approves, wishes)
			}
			todos := f.listTodos()
			if len(todos) != 2 {
				t.Fatalf("got %d todos, want 2", len(todos))
			}
			for _, it := range todos {
				shown := f.todoShow(it.ID)
				if !strings.Contains(shown, "known") || !strings.Contains(shown, tc.tried) || !strings.Contains(shown, tc.why) {
					t.Fatalf("todo %s is not known with the tried command and error:\n%s", it.ID, shown)
				}
			}
		})
	}
}
