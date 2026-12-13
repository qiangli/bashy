package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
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

// gitCommand is the git the tests drive: bashy's native git, which is what
// the gate host runs, else a host git. Both serve the poller's commands.
func gitCommand(t *testing.T) []string {
	t.Helper()
	for _, name := range []string{os.Getenv("BASHY"), "bashy"} {
		if name == "" {
			continue
		}
		if path, err := exec.LookPath(name); err == nil {
			return []string{path, "git"}
		}
	}
	if path, err := exec.LookPath("git"); err == nil {
		return []string{path}
	}
	t.Skip("neither bashy nor git is on PATH")
	return nil
}

// remotes is a fake forge: bashy and its three siblings as local repositories.
type remotes struct {
	t      *testing.T
	git    Git
	dir    string
	branch string
}

func (r *remotes) path(name string) string { return filepath.Join(r.dir, name) }

func (r *remotes) run(name string, args ...string) string {
	r.t.Helper()
	out, err := r.git(context.Background(), r.path(name), args...)
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

// commit adds or rewrites one file and commits it; it returns the commit.
func (r *remotes) commit(name, file, content string) string {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.path(name), file), []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.run(name, "add", "-A")
	r.run(name, "commit", "-m", "change "+file)
	return r.run(name, "rev-parse", "HEAD")
}

func (r *remotes) gomod() string {
	return fmt.Sprintf(`module github.com/qiangli/bashy

go 1.27.0

require (
	github.com/qiangli/bash v0.0.0-20261212225403-%s
	github.com/qiangli/yoke v0.0.0-20261213084926-%s
)

require github.com/qiangli/outpost v0.14.38-0.20261212140955-%s // indirect
`, r.run("bash", "rev-parse", "HEAD")[:12], r.run("yoke", "rev-parse", "HEAD")[:12], r.run("outpost", "rev-parse", "HEAD")[:12])
}

func newRemotes(t *testing.T) *remotes {
	t.Helper()
	r := &remotes{t: t, git: CommandGit(gitCommand(t)...), dir: t.TempDir()}
	for _, name := range []string{"bash", "outpost", "yoke", "bashy"} {
		if _, err := r.git(context.Background(), "", "init", r.path(name)); err != nil {
			t.Fatal(err)
		}
		r.run(name, "config", "user.name", "Gate Test")
		r.run(name, "config", "user.email", "gate@example.invalid")
		if name != "bashy" {
			r.commit(name, "README", name+"\n")
		}
	}
	r.commit("bashy", "go.mod", r.gomod())
	r.branch = r.run("bashy", "rev-parse", "--abbrev-ref", "HEAD")
	return r
}

// run is what the fake runner saw of one gate.
type gateRun struct {
	sha, dir string
	env      []string
	inputs   string
}

type fakeRunner struct {
	mu      sync.Mutex
	runs    []gateRun
	fail    map[string]string // sha -> log text printed before failing
	started chan struct{}     // closed at the first run, when set
	release chan struct{}     // a run waits for this, when set
	once    sync.Once
}

func (f *fakeRunner) run(ctx context.Context, dir string, env []string, log io.Writer) error {
	if f.started != nil {
		f.once.Do(func() { close(f.started) })
	}
	if f.release != nil {
		<-f.release
	}
	sha := filepath.Base(filepath.Dir(filepath.Dir(dir)))
	inputs, _ := os.ReadFile(filepath.Join(dir, "..", "dist-inputs.json"))
	f.mu.Lock()
	f.runs = append(f.runs, gateRun{sha, dir, env, string(inputs)})
	f.mu.Unlock()
	fmt.Fprintln(log, "contained-gate: step warm")
	if text, bad := f.fail[sha]; bad {
		fmt.Fprint(log, text)
		return errors.New("exit status 1")
	}
	fmt.Fprintln(log, "contained-gate: step airgap")
	return nil
}

func (f *fakeRunner) shas() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var shas []string
	for _, run := range f.runs {
		shas = append(shas, run.sha)
	}
	return shas
}

func newPoller(t *testing.T, r *remotes, runner *fakeRunner) *Poller {
	t.Helper()
	return &Poller{
		Root: filepath.Join(t.TempDir(), "gate"), Remote: r.path("bashy"), Branch: r.branch,
		SiblingURLs: map[string]string{}, Keep: 50, Backlog: 10, Timeout: time.Minute,
		Git: r.git, Run: runner.run, Out: io.Discard, Now: time.Now, Remove: os.RemoveAll,
	}
}

func poll(t *testing.T, p *Poller) []Entry {
	t.Helper()
	entries, err := p.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func shasOf(entries []Entry) []string {
	var shas []string
	for _, entry := range entries {
		shas = append(shas, entry.SHA)
	}
	return shas
}

// The first poll gates the tip only; later polls gate each new commit once,
// oldest first, in a fresh checkout of that commit with its pinned siblings.
func TestPollGatesEachNewCommitInAFreshCheckout(t *testing.T) {
	t.Parallel()
	r := newRemotes(t)
	r.commit("bashy", "a", "a\n")
	tip := r.commit("bashy", "b", "b\n")
	runner := &fakeRunner{}
	p := newPoller(t, r, runner)

	if got := shasOf(poll(t, p)); !slices.Equal(got, []string{tip}) {
		t.Fatalf("first poll gated %v, want only the tip %s", got, tip)
	}
	if got := poll(t, p); len(got) != 0 {
		t.Fatalf("a poll with nothing new gated %v", shasOf(got))
	}
	// A sibling moves on; the next bashy commit pins the new sibling commit.
	yoke := r.commit("yoke", "feature", "x\n")
	first := r.commit("bashy", "go.mod", r.gomod())
	second := r.commit("bashy", "c", "c\n")
	if got := shasOf(poll(t, p)); !slices.Equal(got, []string{first, second}) {
		t.Fatalf("second poll gated %v, want %v", got, []string{first, second})
	}
	if got := runner.shas(); !slices.Equal(got, []string{tip, first, second}) {
		t.Fatalf("runner saw %v", got)
	}

	run := runner.runs[1]
	source := filepath.Join(p.Root, "runs", first, "src")
	if run.dir != filepath.Join(source, "bashy") || !slices.Contains(run.env, "DIST_SOURCE_ROOT="+source) {
		t.Fatalf("gate ran in %s with %v, want the checkout under %s", run.dir, run.env, source)
	}
	var inputs struct {
		Tag     string
		Sources map[string]struct{ Path, Commit string }
	}
	if err := json.Unmarshal([]byte(run.inputs), &inputs); err != nil {
		t.Fatalf("dist-inputs.json: %v\n%s", err, run.inputs)
	}
	want := map[string]string{"bashy": first, "yoke": yoke, "bash": r.run("bash", "rev-parse", "HEAD"), "outpost": r.run("outpost", "rev-parse", "HEAD")}
	for role, commit := range want {
		if got := inputs.Sources[role]; got.Path != role || got.Commit != commit {
			t.Errorf("dist-inputs.json %s = %+v, want path %s at %s", role, got, role, commit)
		}
	}
	if inputs.Tag != "v0.0.0-dev" {
		t.Errorf("dist-inputs.json tag = %q", inputs.Tag)
	}
	// The tip's run pinned the older yoke commit: pins follow the candidate.
	if strings.Contains(runner.runs[0].inputs, yoke) {
		t.Errorf("the first gate used a yoke commit its go.mod does not pin:\n%s", runner.runs[0].inputs)
	}
	// A passing gate leaves no run tree behind.
	if _, err := os.Stat(filepath.Join(p.Root, "runs")); !os.IsNotExist(err) {
		t.Errorf("run trees left after passing gates: %v", err)
	}
}

// The checkout the gate runs in is the commit itself, clean, and so are the
// sibling checkouts: the preflight refuses anything else.
func TestCheckoutIsTheCommitAndClean(t *testing.T) {
	t.Parallel()
	r := newRemotes(t)
	old := r.commit("bashy", "file", "old\n")
	r.commit("bashy", "file", "new\n")
	p := newPoller(t, r, &fakeRunner{})
	var seen []string
	p.Run = func(ctx context.Context, dir string, env []string, log io.Writer) error {
		for _, name := range []string{"bashy", "bash", "outpost", "yoke"} {
			checkout := filepath.Join(dir, "..", name)
			head, err := p.Git(ctx, checkout, "rev-parse", "HEAD")
			if err != nil {
				return err
			}
			dirty, err := p.Git(ctx, checkout, "status", "--porcelain")
			if err != nil || dirty != "" {
				return fmt.Errorf("%s: dirty %q: %v", name, dirty, err)
			}
			seen = append(seen, name+"="+head)
		}
		data, err := os.ReadFile(filepath.Join(dir, "file"))
		seen = append(seen, "file="+strings.TrimSpace(string(data)))
		return err
	}
	entry, err := p.Gate(context.Background(), old)
	if err != nil || entry.Verdict != Pass {
		t.Fatalf("gate of an older commit: %v %+v", err, entry)
	}
	if !slices.Contains(seen, "bashy="+old) || !slices.Contains(seen, "file=old") || len(seen) != 5 {
		t.Fatalf("the gate saw %v, want commit %s with its own tree", seen, old)
	}
}

// One JSON entry per commit: sha, started, finished, verdict, the failing
// step read from the gate's own log, and the log path.
func TestLedgerRecordsVerdictStepAndLog(t *testing.T) {
	t.Parallel()
	r := newRemotes(t)
	good := r.commit("bashy", "a", "a\n")
	runner := &fakeRunner{fail: map[string]string{}}
	p := newPoller(t, r, runner)
	clock := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	p.Now = func() time.Time { clock = clock.Add(time.Minute); return clock }
	poll(t, p)
	bad := r.commit("bashy", "b", "b\n")
	runner.fail[bad] = "contained-gate: step preflight\nFAIL install -o\ncontained-gate: step build\ncontained-gate: step vet\nvet: boom\n"
	entries := poll(t, p)
	if len(entries) != 1 || entries[0].Verdict != Fail || entries[0].FailingStep != "vet" {
		t.Fatalf("failed gate recorded as %+v", entries)
	}

	raw, err := os.ReadFile(filepath.Join(p.Root, "ledger", bad+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(p.Root, "logs", bad+".log")
	for key, want := range map[string]any{"sha": bad, "verdict": "fail", "failing_step": "vet", "log": logPath,
		"started": "2026-12-13T10:03:00Z", "finished": "2026-12-13T10:04:00Z", "subject": "change b", "status": "off"} {
		if fields[key] != want {
			t.Errorf("ledger %s = %v, want %v\n%s", key, fields[key], want, raw)
		}
	}
	log, err := os.ReadFile(logPath)
	if err != nil || !strings.Contains(string(log), "vet: boom") || !strings.Contains(string(log), "merge-gate: commit "+bad) {
		t.Fatalf("gate log: %v\n%s", err, log)
	}
	// The failed run's tree stays for diagnosis until the next gate starts.
	if _, err := os.Stat(filepath.Join(p.Root, "runs", bad, "src", "bashy", "b")); err != nil {
		t.Errorf("failed run tree: %v", err)
	}

	var passed map[string]any
	raw, _ = os.ReadFile(filepath.Join(p.Root, "ledger", good+".json"))
	if err := json.Unmarshal(raw, &passed); err != nil || passed["verdict"] != "pass" || passed["failing_step"] != nil {
		t.Fatalf("passing entry: %v\n%s", err, raw)
	}
	all, err := p.Ledger()
	if err != nil || !slices.Equal(shasOf(all), []string{good, bad}) {
		t.Fatalf("ledger order: %v %v", err, shasOf(all))
	}
	// A commit with a verdict is not gated again, pass or fail.
	if again := poll(t, p); len(again) != 0 {
		t.Fatalf("gated again: %v", shasOf(again))
	}
}

// A gate that cannot start is an entry too, and says how to fix it.
func TestUnresolvablePinIsAnErrorEntryWithTheFix(t *testing.T) {
	t.Parallel()
	r := newRemotes(t)
	gomod := strings.Replace(r.gomod(), r.run("yoke", "rev-parse", "HEAD")[:12], "0123456789ab", 1)
	sha := r.commit("bashy", "go.mod", gomod)
	runner := &fakeRunner{}
	p := newPoller(t, r, runner)
	entries := poll(t, p)
	if len(entries) != 1 || entries[0].SHA != sha || entries[0].Verdict != Error || entries[0].FailingStep != "checkout" {
		t.Fatalf("entry = %+v", entries)
	}
	if !strings.Contains(entries[0].Detail, "0123456789ab") || len(runner.runs) != 0 {
		t.Fatalf("detail %q, runs %d", entries[0].Detail, len(runner.runs))
	}
	log, _ := os.ReadFile(entries[0].Log)
	if !strings.Contains(string(log), "fix: push the pinned yoke commit") {
		t.Fatalf("the log does not say how to fix it:\n%s", log)
	}
}

// Never two gates at once: not in one process, not across two on one root.
func TestSingleFlight(t *testing.T) {
	t.Parallel()
	r := newRemotes(t)
	r.commit("bashy", "a", "a\n")
	runner := &fakeRunner{started: make(chan struct{}), release: make(chan struct{})}
	p := newPoller(t, r, runner)
	done := make(chan []Entry, 1)
	go func() {
		entries, err := p.Poll(context.Background())
		if err != nil {
			t.Error(err)
		}
		done <- entries
	}()
	select {
	case <-runner.started:
	case entries := <-done:
		t.Fatalf("the poll ended before its gate started: %+v", entries)
	}
	if _, err := p.Poll(context.Background()); !errors.Is(err, ErrBusy) {
		t.Errorf("second poll in the same process: %v, want ErrBusy", err)
	}
	if _, err := p.Gate(context.Background(), "HEAD"); !errors.Is(err, ErrBusy) {
		t.Errorf("run during a gate: %v, want ErrBusy", err)
	}
	other := newPoller(t, r, runner)
	other.Root = p.Root
	if _, err := other.Poll(context.Background()); !errors.Is(err, ErrBusy) {
		t.Errorf("poll from a second process on the same root: %v, want ErrBusy", err)
	}
	// The entry says running while the gate runs.
	if all, _ := p.Ledger(); len(all) != 1 || all[0].Verdict != Running || all[0].Finished != nil {
		t.Errorf("ledger during the gate: %+v", all)
	}
	close(runner.release)
	if entries := <-done; len(entries) != 1 || entries[0].Verdict != Pass {
		t.Fatalf("first poll: %+v", entries)
	}
	if len(runner.runs) != 1 {
		t.Fatalf("%d gates ran, want 1", len(runner.runs))
	}
	if got := poll(t, other); len(got) != 0 {
		t.Fatalf("the lock was not released, or the commit was gated twice: %v", shasOf(got))
	}
}

// An entry left at running is an interrupted gate: the commit is gated again.
func TestInterruptedGateRunsAgain(t *testing.T) {
	t.Parallel()
	r := newRemotes(t)
	sha := r.commit("bashy", "a", "a\n")
	runner := &fakeRunner{}
	p := newPoller(t, r, runner)
	if err := p.writeEntry(Entry{SHA: sha, Started: time.Now(), Verdict: Running}); err != nil {
		t.Fatal(err)
	}
	if got := shasOf(poll(t, p)); !slices.Equal(got, []string{sha}) {
		t.Fatalf("gated %v, want the interrupted %s", got, sha)
	}
}

// The logs of the last N gates are kept; every ledger entry is.
func TestKeepsTheLastLogs(t *testing.T) {
	t.Parallel()
	r := newRemotes(t)
	runner := &fakeRunner{}
	p := newPoller(t, r, runner)
	p.Keep = 2
	clock := time.Now()
	p.Now = func() time.Time { clock = clock.Add(time.Second); return clock }
	var shas []string
	for _, name := range []string{"a", "b", "c", "d"} {
		shas = append(shas, r.commit("bashy", name, name+"\n"))
		poll(t, p)
	}
	for index, sha := range shas {
		_, err := os.Stat(filepath.Join(p.Root, "logs", sha+".log"))
		if kept := index >= 2; kept != (err == nil) {
			t.Errorf("log %d kept = %v, want %v", index, err == nil, kept)
		}
	}
	if all, _ := p.Ledger(); !slices.Equal(shasOf(all), shas) {
		t.Fatalf("ledger = %v, want all of %v", shasOf(all), shas)
	}
}

// A long outage does not queue the whole history: the newest commits are
// gated, and the skip is logged.
func TestBacklogIsBounded(t *testing.T) {
	t.Parallel()
	r := newRemotes(t)
	runner := &fakeRunner{}
	p := newPoller(t, r, runner)
	var out bytes.Buffer
	p.Out, p.Backlog = &out, 2
	poll(t, p)
	var shas []string
	for _, name := range []string{"a", "b", "c", "d"} {
		shas = append(shas, r.commit("bashy", name, name+"\n"))
	}
	if got := shasOf(poll(t, p)); !slices.Equal(got, shas[2:]) {
		t.Fatalf("gated %v, want the newest two %v", got, shas[2:])
	}
	if !strings.Contains(out.String(), "more than 2 ungated commits") {
		t.Fatalf("the skip was not logged:\n%s", out.String())
	}
}

// Only the first-parent line of the branch is gated: the commits a merge
// brings in were never the tip of main. This needs a git that can merge.
func TestMergedSideCommitsAreNotGated(t *testing.T) {
	t.Parallel()
	host, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no host git to create a merge commit")
	}
	r := newRemotes(t)
	r.git = CommandGit(host)
	runner := &fakeRunner{}
	p := newPoller(t, r, runner)
	poll(t, p)
	r.run("bashy", "checkout", "-q", "-b", "side")
	side := r.commit("bashy", "side", "s\n")
	r.run("bashy", "checkout", "-q", r.branch)
	r.run("bashy", "merge", "-q", "--no-ff", "-m", "merge side", "side")
	merge := r.run("bashy", "rev-parse", "HEAD")
	if got := shasOf(poll(t, p)); !slices.Equal(got, []string{merge}) {
		t.Fatalf("gated %v, want only the merge %s (side commit %s)", got, merge, side)
	}
}

type statusCall struct {
	path, auth, accept string
	body               map[string]string
}

func statusServer(t *testing.T, code int) (*httptest.Server, *[]statusCall) {
	t.Helper()
	var calls []statusCall
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		call := statusCall{path: req.Method + " " + req.URL.Path, auth: req.Header.Get("Authorization"), accept: req.Header.Get("Accept")}
		if err := json.NewDecoder(req.Body).Decode(&call.body); err != nil {
			t.Errorf("status body: %v", err)
		}
		calls = append(calls, call)
		w.WriteHeader(code)
		fmt.Fprint(w, `{"message":"answer"}`)
	}))
	t.Cleanup(server.Close)
	return server, &calls
}

// With a token file the verdict is posted as the commit status
// bashy/contained-gate: success, or failure naming the step.
func TestStatusIsPostedForEachVerdict(t *testing.T) {
	t.Parallel()
	r := newRemotes(t)
	good := r.commit("bashy", "a", "a\n")
	server, calls := statusServer(t, http.StatusCreated)
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{fail: map[string]string{}}
	p := newPoller(t, r, runner)
	p.Status = &StatusPoster{API: server.URL, Repo: "qiangli/bashy", TokenFile: token}
	if entries := poll(t, p); entries[0].Status != "success" {
		t.Fatalf("status of a pass = %q", entries[0].Status)
	}
	bad := r.commit("bashy", "b", "b\n")
	runner.fail[bad] = "contained-gate: step airgap\n"
	if entries := poll(t, p); entries[0].Status != "failure" {
		t.Fatalf("status of a failure = %q", entries[0].Status)
	}
	want := []statusCall{
		{"POST /repos/qiangli/bashy/statuses/" + good, "Bearer s3cret", "application/vnd.github+json",
			map[string]string{"state": "success", "context": "bashy/contained-gate", "description": "contained gate passed"}},
		{"POST /repos/qiangli/bashy/statuses/" + bad, "Bearer s3cret", "application/vnd.github+json",
			map[string]string{"state": "failure", "context": "bashy/contained-gate", "description": "contained gate failed at step airgap"}},
	}
	if len(*calls) != 2 {
		t.Fatalf("%d status posts, want 2: %+v", len(*calls), *calls)
	}
	for index, call := range *calls {
		if call.path != want[index].path || call.auth != want[index].auth || call.accept != want[index].accept ||
			fmt.Sprint(call.body) != fmt.Sprint(want[index].body) {
			t.Errorf("post %d = %+v\nwant %+v", index, call, want[index])
		}
	}
}

// A refused post does not change the verdict; the entry and the log say why
// and how to fix the token.
func TestRefusedStatusKeepsTheVerdictAndNamesTheFix(t *testing.T) {
	t.Parallel()
	r := newRemotes(t)
	r.commit("bashy", "a", "a\n")
	server, _ := statusServer(t, http.StatusForbidden)
	token := filepath.Join(t.TempDir(), "token")
	os.WriteFile(token, []byte("weak"), 0o600)
	p := newPoller(t, r, &fakeRunner{})
	var out bytes.Buffer
	p.Out = &out
	p.Status = &StatusPoster{API: server.URL, Repo: "qiangli/bashy", TokenFile: token}
	entries := poll(t, p)
	if entries[0].Verdict != Pass || !strings.HasPrefix(entries[0].Status, "not posted: ") || !strings.Contains(entries[0].Status, "403") {
		t.Fatalf("entry = %+v", entries[0])
	}
	if !strings.Contains(out.String(), "fix: the token in "+token+" needs commit-status write access to qiangli/bashy") {
		t.Fatalf("no fix in the log:\n%s", out.String())
	}

	p.Status.TokenFile = filepath.Join(t.TempDir(), "missing")
	err := p.Status.Post(context.Background(), strings.Repeat("a", 40), "success", "x")
	if err == nil || !strings.Contains(err.Error(), "fix: write a GitHub token") {
		t.Fatalf("missing token file: %v", err)
	}
}

func TestStatusDescriptionIsShort(t *testing.T) {
	server, calls := statusServer(t, http.StatusCreated)
	token := filepath.Join(t.TempDir(), "token")
	os.WriteFile(token, []byte("t"), 0o600)
	poster := &StatusPoster{API: server.URL + "/", Repo: "o/r", TokenFile: token}
	if err := poster.Post(context.Background(), strings.Repeat("b", 40), "failure", strings.Repeat("x", 300)); err != nil {
		t.Fatal(err)
	}
	if got := len((*calls)[0].body["description"]); got != 140 {
		t.Fatalf("description is %d bytes, GitHub allows 140", got)
	}
}

func TestModulePin(t *testing.T) {
	gomod := "require (\n\tgithub.com/qiangli/bash v0.0.0-20261212225403-5f1d513140a3\n\tgithub.com/qiangli/yoke v1.2.3\n\tgithub.com/qiangli/yoke/pkg/core v0.0.0-20261213024641-fecc2e242ac4\n)\nrequire github.com/qiangli/outpost v0.14.38-0.20261212140955-1a6d880189f2 // indirect\n"
	for module, want := range map[string]string{
		"github.com/qiangli/bash":    "5f1d513140a3",
		"github.com/qiangli/yoke":    "v1.2.3",
		"github.com/qiangli/outpost": "1a6d880189f2",
	} {
		if got, err := modulePin(gomod, module); err != nil || got != want {
			t.Errorf("modulePin(%s) = %q, %v; want %q", module, got, err, want)
		}
	}
	if _, err := modulePin(gomod, "github.com/qiangli/absent"); err == nil {
		t.Error("a module go.mod does not require has no pin")
	}
}

func TestSiblingURLAndStatusRepo(t *testing.T) {
	for remote, want := range map[string]string{
		"https://github.com/qiangli/bashy":      "https://github.com/qiangli/yoke",
		"https://github.com/qiangli/bashy.git/": "https://github.com/qiangli/yoke.git",
		"git@github.com:qiangli/bashy.git":      "git@github.com:qiangli/yoke.git",
		"/srv/git/bashy":                        "/srv/git/yoke",
	} {
		if got := siblingURL(remote, "yoke"); got != want {
			t.Errorf("siblingURL(%s) = %s, want %s", remote, got, want)
		}
	}
	for remote, want := range map[string]string{
		"https://github.com/qiangli/bashy":     "qiangli/bashy",
		"https://github.com/qiangli/bashy.git": "qiangli/bashy",
		"git@github.com:qiangli/bashy.git":     "qiangli/bashy",
	} {
		m := githubRemote.FindStringSubmatch(remote)
		if m == nil || m[1]+"/"+m[2] != want {
			t.Errorf("githubRemote(%s) = %v, want %s", remote, m, want)
		}
	}
	if githubRemote.MatchString("/srv/git/bashy") {
		t.Error("a local path is not a GitHub repository")
	}
}

// Without a token file the tool says statuses are off; a remote it cannot
// reach is an error that names the fix. The ledger command prints entries.
func TestCommandLine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in bashy is a shell script")
	}
	dir := t.TempDir()
	bashy := filepath.Join(dir, "bashy")
	if err := os.WriteFile(bashy, []byte("#!/bin/sh\necho 'clone failed: repository not found' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_MERGE_GATE_STATUS_TOKEN_FILE", "")
	root := filepath.Join(dir, "root")
	var stdout, stderr bytes.Buffer
	code := run([]string{"once", "-root", root, "-remote", "/nowhere/bashy", "-bashy", bashy}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "commit statuses are off: set BASHY_MERGE_GATE_STATUS_TOKEN_FILE") ||
		!strings.Contains(stderr.String(), "repository not found") || !strings.Contains(stderr.String(), "fix: check that /nowhere/bashy is reachable") {
		t.Fatalf("once = %d\n%s", code, stderr.String())
	}

	stderr.Reset()
	code = run([]string{"once", "-root", root, "-remote", "/nowhere/bashy", "-bashy", bashy, "-status-token-file", filepath.Join(dir, "token")}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "fix: set -status-repo OWNER/NAME") {
		t.Fatalf("statuses without a repository = %d\n%s", code, stderr.String())
	}

	p := &Poller{Root: root}
	finished := time.Date(2026, 12, 13, 10, 7, 0, 0, time.UTC)
	entry := Entry{SHA: strings.Repeat("c", 40), Subject: "fix tar -J", Started: finished.Add(-7 * time.Minute), Finished: &finished, Verdict: Fail, FailingStep: "preflight"}
	if err := p.writeEntry(entry); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if code := run([]string{"ledger", "-root", root}, &stdout, &stderr); code != 0 {
		t.Fatalf("ledger = %d\n%s", code, stderr.String())
	}
	if got, want := stdout.String(), "2026-12-13T10:00:00Z  cccccccccccc  fail     7m0s      preflight         fix tar -J\n"; got != want {
		t.Fatalf("ledger printed %q, want %q", got, want)
	}
	if code := run([]string{"run", "-root", root, "-bashy", bashy}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "run needs -sha COMMIT") {
		t.Fatalf("run without -sha = %d\n%s", code, stderr.String())
	}
	stderr.Reset()
	if code := run([]string{"-h"}, &stdout, &stderr); code != 0 || !strings.Contains(stderr.String(), "usage: mergegate") {
		t.Fatalf("-h = %d\n%s", code, stderr.String())
	}
}

func TestLastStepReadsTheGateLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log")
	os.WriteFile(path, []byte("merge-gate: step checkout\nmerge-gate: step gate\ncontained-gate: step warm\nnoise contained-gate: step no\ncontained-gate: step preflight-build\nFAIL\n"), 0o644)
	if got := lastStep(path); got != "preflight-build" {
		t.Fatalf("lastStep = %q", got)
	}
}

// The shipped service unit is one bashy accepts as written.
func TestServiceUnitIsValid(t *testing.T) {
	bashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy is not on PATH: nothing to validate the unit with")
	}
	for _, args := range [][]string{{"service", "add", "-f", "merge-gate.service.yaml"}, {"service", "verify", "merge-gate"}} {
		cmd := exec.Command(bashy, args...)
		cmd.Env = append(os.Environ(), "BASHY_SERVICES_DIR="+filepath.Join(t.TempDir(), "services"), "BASHY_HINTS=off", "BASHY_AGENTIC=0")
		if args[1] == "verify" {
			cmd.Env[len(os.Environ())] = "BASHY_SERVICES_DIR=" + servicesDir
		} else {
			servicesDir = strings.TrimPrefix(cmd.Env[len(os.Environ())], "BASHY_SERVICES_DIR=")
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("bashy %v: %v\n%s", args, err, out)
		}
	}
	unit, err := os.ReadFile("merge-gate.service.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"name: merge-gate\n", "  - merge-gate\n", "BASHY_MERGE_GATE_ROOT:", "enabled: false\n"} {
		if !strings.Contains(string(unit), want) {
			t.Errorf("the unit lacks %q", want)
		}
	}
}

var servicesDir string
