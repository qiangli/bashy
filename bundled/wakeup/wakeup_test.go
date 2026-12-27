// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Tests for the wakeup Bash# command (Sprint 809 story 15). Every run uses a
// throwaway home, a fake bashy (WAKEUP_BASHY_BIN) that records argv and
// answers the probes from the environment, and fake agent tools on a PATH
// that holds nothing else of the host's. No real tool's settings are read
// or changed and no model is called.
package wakeup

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
	buildDir, err = os.MkdirTemp("", "wakeup-*")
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

func bashyBin(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake bashy and tools are POSIX shell fixtures")
	}
	buildOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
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

// fakeBashy records argv and answers the probes wakeup makes.
// FAKE_CONNECTED is a space-separated list of tools reported as connected;
// FAKE_PARTIAL lists tools with one part wired and one missing (a connect was
// already tried); FAKE_SITUATION is the situation object, when the outpost was checked.
const fakeBashy = `#!/bin/sh
echo "$*" >> "$FAKE_BASHY_LOG"
case "$*" in
  "--version") echo "bashy, version test" ;;
  "install-agent --json")
    printf '{"schema_version":"bashy-install-agent-v1","agents":['
    sep=
    for t in claude codex muse agy opencode; do
      c=false
      case " $FAKE_CONNECTED " in *" $t "*) c=true ;; esac
      extra=
      case " $FAKE_PARTIAL " in *" $t "*) extra=',"parts":{"shell":"wired","mcp":"missing"},"next":"bashy install-agent '"$t"' --all"' ;; esac
      printf '%s{"name":"%s","installed":true,"wired":%s,"connected":%s%s}' "$sep" "$t" "$c" "$c" "$extra"
      sep=,
    done
    printf '], "situation":%s}\n' "${FAKE_SITUATION:-null}" ;;
  "agent list --json")
    echo '{"t":"header"}'
    echo '{"t":"node","attrs":{"tool":"claude"}}'
    echo '{"t":"node","attrs":{"tool":"claude"}}'
    echo '{"t":"node","attrs":{"tool":"codex"}}' ;;
  genie*) if [ -n "$FAKE_GENIE_FAILS" ]; then echo "genie: no model here" >&2; exit 1; fi ;;
esac
exit 0
`

const fakeTool = "#!/bin/sh\nexit 0\n"

type fixture struct {
	t                *testing.T
	bin, script      string
	home, path, blog string
	env              []string
}

// newFixture makes a home with the named tools installed and nothing else
// on the PATH but the fake bashy.
func newFixture(t *testing.T, tools ...string) *fixture {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	path := filepath.Join(root, "bin")
	for _, d := range []string{home, path} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p, body string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(path, "bashy"), fakeBashy, 0o755)
	for _, tool := range tools {
		write(filepath.Join(path, tool), fakeTool, 0o755)
	}
	// A home as a person leaves it: startup files, a tool's instruction
	// file, tool settings, and a credential file the survey must not name.
	write(filepath.Join(home, ".zshrc"), "export SECRET_IN_RC=do-not-print\n", 0o644)
	write(filepath.Join(home, ".zprofile"), "", 0o644)
	write(filepath.Join(home, ".claude", "CLAUDE.md"), "private instructions\n", 0o644)
	write(filepath.Join(home, ".gitconfig"), "[user]\n\tname = private-name\n", 0o644)
	write(filepath.Join(home, ".netrc"), "machine example.test password hunter2\n", 0o600)
	f := &fixture{t: t, bin: bashyBin(t), home: home, path: path,
		blog:   filepath.Join(root, "bashy-calls.log"),
		script: filepath.Join(moduleRoot(t), "bundled", "wakeup", "wakeup.bsh")}
	f.env = []string{"HOME=" + home, "BASHY_HOME=" + filepath.Join(home, ".bashy"),
		"WAKEUP_HOME=" + home, "SHELL=/bin/zsh", "BASHY_HINTS=off",
		"FAKE_BASHY_LOG=" + f.blog,
		"WAKEUP_BASHY_BIN=" + filepath.Join(path, "bashy"),
		"PATH=" + path}
	return f
}

func (f *fixture) run(extra []string, args ...string) (string, int) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.bin, append([]string{"--bashsharp", f.script}, args...)...)
	// Start from an empty environment: the host's agent identity and PATH
	// must not reach the script.
	cmd.Env = append(append([]string{}, f.env...), extra...)
	cmd.Dir = f.home
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		f.t.Fatalf("run %v: %v", args, err)
	}
	return string(out), code
}

func (f *fixture) bashyCalls() string {
	b, _ := os.ReadFile(f.blog)
	return string(b)
}

// verbCalls is the calls the fake bashy received whose first word is verb,
// in order, each cut to its first line (a brief spans many lines).
func (f *fixture) verbCalls(verb string) []string {
	var out []string
	for _, line := range strings.Split(f.bashyCalls(), "\n") {
		if strings.HasPrefix(line, verb+" ") {
			out = append(out, line)
		}
	}
	return out
}

type row struct {
	Group, Item, Status, Detail, Next string
}

type doc struct {
	Schema    string   `json:"schema"`
	NextStep  *string  `json:"next_step"`
	NextSteps []string `json:"next_steps"`
	Rows      []row    `json:"rows"`
	Changes   []string `json:"changes"`
	LastRun   *string  `json:"last_run"`
}

func (f *fixture) survey(extra ...string) doc {
	f.t.Helper()
	out, code := f.run(extra, "--json")
	if code != 0 {
		f.t.Fatalf("--json: exit %d\n%s", code, out)
	}
	var d doc
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		f.t.Fatalf("--json is not one JSON object: %v\n%s", err, out)
	}
	return d
}

func (d doc) row(t *testing.T, item string) row {
	t.Helper()
	for _, r := range d.Rows {
		if r.Item == item {
			return r
		}
	}
	t.Fatalf("no row %q in %+v", item, d.Rows)
	return row{}
}

func wantAll(t *testing.T, what, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("%s missing %q:\n%s", what, w, out)
		}
	}
}

// The survey names what it found: the shell's startup files, each tool with
// its state, and one next step when a found tool is not connected.
func TestSurveyFindsToolsAndSaysTheNextStep(t *testing.T) {
	f := newFixture(t, "claude", "codex")
	d := f.survey("FAKE_CONNECTED=claude")
	if d.Schema != "bashy-wakeup-v1" {
		t.Errorf("schema = %q", d.Schema)
	}
	if r := d.row(t, "login shell"); r.Detail != "zsh" {
		t.Errorf("login shell = %+v", r)
	}
	if r := d.row(t, "startup files"); r.Detail != ".zprofile, .zshrc" {
		t.Errorf("startup files = %+v", r)
	}
	if r := d.row(t, "claude"); r.Status != "ok" ||
		!strings.Contains(r.Detail, "2 agents registered") ||
		!strings.Contains(r.Detail, "instruction file ~/.claude/CLAUDE.md") {
		t.Errorf("claude = %+v", r)
	}
	if r := d.row(t, "codex"); r.Status != "todo" || r.Next != "bashy wakeup --apply" ||
		!strings.Contains(r.Detail, "1 agents registered") ||
		!strings.Contains(r.Detail, "no instruction file yet") {
		t.Errorf("codex = %+v", r)
	}
	for _, missing := range []string{"muse", "agy", "opencode"} {
		if r := d.row(t, missing); r.Detail != "not installed" || r.Status != "info" {
			t.Errorf("%s = %+v", missing, r)
		}
	}
	if d.NextStep == nil || *d.NextStep != "bashy wakeup --apply" || len(d.NextSteps) != 1 {
		t.Errorf("next_step = %v, next_steps = %v", d.NextStep, d.NextSteps)
	}
	if r := d.row(t, "settings found"); r.Detail != ".gitconfig" {
		t.Errorf("settings found = %+v", r)
	}
}

// The survey says a file exists and never what is in it, and it does not
// name credential files at all.
func TestSurveyNeverPrintsFileContentsOrCredentialFiles(t *testing.T) {
	f := newFixture(t, "claude")
	for _, args := range [][]string{nil, {"--json"}, {"--brief"}} {
		out, code := f.run(nil, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d\n%s", args, code, out)
		}
		for _, secret := range []string{"do-not-print", "private instructions", "private-name", "hunter2"} {
			if strings.Contains(out, secret) {
				t.Errorf("%v printed %q:\n%s", args, secret, out)
			}
		}
	}
	// The guide names credential files as off limits; the survey rows never do.
	for _, r := range f.survey().Rows {
		if strings.Contains(r.Detail, ".netrc") {
			t.Errorf("a survey row names a credential file: %+v", r)
		}
	}
}

// With every found tool connected there is no next step, in the table too.
func TestNothingToDoWhenAllConnected(t *testing.T) {
	f := newFixture(t, "claude", "muse")
	d := f.survey("FAKE_CONNECTED=claude muse")
	if d.NextStep != nil || len(d.NextSteps) != 0 {
		t.Errorf("next_step = %v, next_steps = %v", d.NextStep, d.NextSteps)
	}
	out, _ := f.run([]string{"FAKE_CONNECTED=claude muse"})
	wantAll(t, "table", out, "TOOLS", "[ok] claude", "[ok] muse", "Next step: none")
	out, code := f.run([]string{"FAKE_CONNECTED=claude muse"}, "--apply")
	if code != 0 || !strings.Contains(out, "nothing to connect") {
		t.Errorf("--apply with nothing to do: exit %d\n%s", code, out)
	}
	if strings.Contains(f.bashyCalls(), "install-agent --all\n") || strings.Contains(f.bashyCalls(), "--yes") {
		t.Errorf("--apply changed something with nothing to connect:\n%s", f.bashyCalls())
	}
}

// A home with no agent tool points at the free agent.
func TestNoAgentToolPointsAtTheFreeAgent(t *testing.T) {
	f := newFixture(t)
	d := f.survey()
	r := d.row(t, "an agent")
	if r.Status != "missing" || !strings.Contains(r.Next, "bashy kb show get-a-free-ai-agent") {
		t.Errorf("an agent = %+v", r)
	}
}

// --apply connects through install-agent --all: one confirmation there, or
// none with --yes. The survey itself changes nothing.
func TestApplyConnectsThroughInstallAgent(t *testing.T) {
	f := newFixture(t, "claude", "codex")
	f.survey()
	if calls := f.bashyCalls(); strings.Contains(calls, "install-agent --all\n") || strings.Contains(calls, "--yes") {
		t.Fatalf("the survey ran a changing command:\n%s", calls)
	}
	if out, code := f.run(nil, "--apply"); code != 0 {
		t.Fatalf("--apply: exit %d\n%s", code, out)
	}
	if !strings.Contains(f.bashyCalls(), "install-agent --all\n") {
		t.Errorf("--apply did not ask install-agent to confirm and connect:\n%s", f.bashyCalls())
	}
	if out, code := f.run(nil, "--apply", "--yes"); code != 0 {
		t.Fatalf("--apply --yes: exit %d\n%s", code, out)
	}
	if !strings.Contains(f.bashyCalls(), "install-agent --all --yes\n") {
		t.Errorf("--apply --yes did not pass the go on:\n%s", f.bashyCalls())
	}
}

// A rerun says what changed since the last look.
func TestRerunReportsWhatChanged(t *testing.T) {
	f := newFixture(t, "claude")
	first := f.survey()
	if first.LastRun != nil || len(first.Changes) != 0 {
		t.Fatalf("first look: last_run=%v changes=%v", first.LastRun, first.Changes)
	}
	if _, err := os.Stat(filepath.Join(f.home, ".bashy", "wakeup", "last.json")); err != nil {
		t.Fatalf("the last look was not recorded: %v", err)
	}
	// codex is installed, claude is connected, and the computer is paired.
	if err := os.WriteFile(filepath.Join(f.path, "codex"), []byte(fakeTool), 0o755); err != nil {
		t.Fatal(err)
	}
	paired := `FAKE_SITUATION={"name":"paired","detail":"paired with your account"}`
	second := f.survey("FAKE_CONNECTED=claude", paired)
	if second.LastRun == nil {
		t.Fatal("second look has no last_run")
	}
	got := strings.Join(second.Changes, "\n")
	wantAll(t, "changes", got,
		"claude: connected to bashy (was: installed, not connected to bashy)",
		"codex: installed, not connected to bashy (was: not installed)",
		"reach of agents here: paired with your account")
	if r := second.row(t, "reach of agents here"); r.Status != "ok" {
		t.Errorf("reach = %+v", r)
	}
	out, _ := f.run([]string{"FAKE_CONNECTED=claude codex", paired})
	wantAll(t, "table", out, "CHANGED since the last look", "codex: connected to bashy")
}

// An unpaired host names the command that widens its reach, after the tools.
func TestUnpairedHostNamesTheUnlock(t *testing.T) {
	f := newFixture(t, "claude")
	d := f.survey("FAKE_CONNECTED=claude",
		`FAKE_SITUATION={"name":"peer","detail":"outpost is running and not paired","unlock":"bashy onboard"}`)
	if r := d.row(t, "reach of agents here"); r.Next != "bashy onboard" {
		t.Errorf("reach = %+v", r)
	}
	if d.NextStep != nil {
		t.Errorf("pairing is the person's choice, not a required step: next_step = %q", *d.NextStep)
	}
}

// --delegate hands the guide and the survey to genie when no agent is
// named, to the named tool otherwise, and refuses a tool that is not
// installed with the fix.
func TestDelegateHandsTheBriefToOneAgent(t *testing.T) {
	f := newFixture(t, "claude", "codex")
	if out, code := f.run(nil, "--delegate"); code != 0 {
		t.Fatalf("--delegate: exit %d\n%s", code, out)
	}
	wantAll(t, "genie brief", f.bashyCalls(), "bashy wakeup --delegate NAME", "## Survey", "bashy-wakeup-v1", "each tool sets up only itself")
	if g, d := f.verbCalls("genie"), f.verbCalls("delegate"); len(g) != 1 || len(d) != 0 ||
		!strings.HasPrefix(g[0], "genie Set bashy up on this computer for its person, without asking them") {
		t.Errorf("want one genie call and no delegate call: genie=%q delegate=%q", g, d)
	}

	f = newFixture(t, "claude", "codex")
	if out, code := f.run(nil, "--delegate", "codex"); code != 0 {
		t.Fatalf("--delegate codex: exit %d\n%s", code, out)
	}
	if g, d := f.verbCalls("genie"), f.verbCalls("delegate"); len(g) != 0 || len(d) != 1 ||
		!strings.HasPrefix(d[0], "delegate codex You are codex. Set up codex, and only codex") {
		t.Errorf("want one delegate call to codex and no genie call: genie=%q delegate=%q", g, d)
	}
	wantAll(t, "codex brief", f.bashyCalls(), "bashy install-agent codex --all")

	out, code := f.run(nil, "--delegate", "muse")
	if code != 1 || !strings.Contains(out, `"muse" is not installed`) || !strings.Contains(out, "fix: ") {
		t.Errorf("--delegate to a missing tool: exit %d\n%s", code, out)
	}
}

// --delegate all hands the job to every tool found, one after another, each
// for its own tool only; a tool that is not installed gets nothing.
func TestDelegateAllGoesToEachFoundToolForItself(t *testing.T) {
	f := newFixture(t, "codex", "claude", "opencode")
	if out, code := f.run(nil, "--delegate", "all"); code != 0 {
		t.Fatalf("--delegate all: exit %d\n%s", code, out)
	}
	d := f.verbCalls("delegate")
	if len(d) != 3 {
		t.Fatalf("want three delegate calls, got %q", d)
	}
	for i, tool := range []string{"claude", "codex", "opencode"} {
		if !strings.HasPrefix(d[i], "delegate "+tool+" You are "+tool+". Set up "+tool+", and only "+tool) {
			t.Errorf("call %d = %q, want the brief for %s", i, d[i], tool)
		}
	}
	if g := f.verbCalls("genie"); len(g) != 0 {
		t.Errorf("--delegate all also called genie: %q", g)
	}

	f = newFixture(t)
	out, code := f.run(nil, "--delegate", "all")
	if code != 1 || !strings.Contains(out, "fix: ") || len(f.verbCalls("delegate")) != 0 {
		t.Errorf("--delegate all with no tool: exit %d\n%s", code, out)
	}
}

// Found on a real host on 2026-12-07: the installed bashy had no model for
// genie, so the handover to genie failed and nothing was set up. The job then
// goes to the tools the person installed, each for itself.
func TestDelegateFallsBackToTheToolsWhenGenieCannotRun(t *testing.T) {
	f := newFixture(t, "claude", "codex")
	out, code := f.run([]string{"FAKE_GENIE_FAILS=1"}, "--delegate")
	if code != 0 {
		t.Fatalf("--delegate with a genie that cannot run: exit %d\n%s", code, out)
	}
	wantAll(t, "fallback", out, "genie could not take the job here", "handing the setup of claude to claude", "handing the setup of codex to codex")
	if g, d := f.verbCalls("genie"), f.verbCalls("delegate"); len(g) != 1 || len(d) != 2 {
		t.Errorf("want one genie call and two delegate calls: genie=%d delegate=%q", len(g), d)
	}

	f = newFixture(t)
	out, code = f.run([]string{"FAKE_GENIE_FAILS=1"}, "--delegate")
	if code != 1 || !strings.Contains(out, "fix: ") {
		t.Errorf("no genie and no tool: exit %d\n%s", code, out)
	}
}

func TestBadArgumentsAreRefusedWithTheFix(t *testing.T) {
	f := newFixture(t, "claude")
	for _, args := range [][]string{{"--bogus"}, {"--yes"}} {
		out, code := f.run(nil, args...)
		if code != 2 || !strings.Contains(out, "fix: ") {
			t.Errorf("%v: exit %d\n%s", args, code, out)
		}
	}
	if out, code := f.run(nil, "--help"); code != 0 || !strings.Contains(out, "Usage: bashy wakeup") {
		t.Errorf("--help: exit %d\n%s", code, out)
	}
	if out, code := f.run(nil, "--skill"); code != 0 || !strings.Contains(out, "name: wakeup") {
		t.Errorf("--skill: exit %d\n%s", code, out)
	}
}

func TestWakeupCallingToolRecorded(t *testing.T) {
	f := newFixture(t, "codex", "claude")
	dir := filepath.Join(f.home, ".bashy", "wakeup")
	for i, tool := range []string{"codex", "claude"} {
		cmd := exec.Command(f.bin, "wakeup", "--json")
		cmd.Env = append(append([]string{}, f.env...), "AGENT="+tool)
		cmd.Dir = f.home
		if data, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s", tool, err, data)
		}
		files, err := filepath.Glob(filepath.Join(dir, "tool-*.json"))
		if err != nil || len(files) != i+1 {
			t.Fatalf("%s recorded %v (%v)", tool, files, err)
		}
		for _, p := range append(files, filepath.Join(dir, "last.json")) {
			var state struct{ At time.Time }
			data, err := os.ReadFile(p)
			if err != nil || json.Unmarshal(data, &state) != nil || state.At.IsZero() {
				t.Fatalf("invalid date in %s: %q (%v)", p, data, err)
			}
		}
	}
}

// A tool that a connect already left partly wired names its own next
// command, so a reader following next_step does not loop on --apply; and
// --apply then changes nothing and says which part is missing.
func TestPartlyConnectedToolNamesItsOwnNextStep(t *testing.T) {
	f := newFixture(t, "claude", "codex")
	env := []string{"FAKE_CONNECTED=codex", "FAKE_PARTIAL=claude"}
	d := f.survey(env...)
	r := d.row(t, "claude")
	if r.Status != "todo" || r.Next != "bashy install-agent claude --all" ||
		!strings.Contains(r.Detail, "partly connected to bashy (missing: mcp)") {
		t.Errorf("claude = %+v", r)
	}
	if d.NextStep == nil || *d.NextStep != "bashy install-agent claude --all" {
		t.Errorf("next_step = %v", d.NextStep)
	}
	out, code := f.run(env, "--apply")
	if code != 0 || !strings.Contains(out, "nothing new to connect") || !strings.Contains(out, "claude: partly connected") ||
		!strings.Contains(out, "next: bashy install-agent claude --all") {
		t.Errorf("--apply on a partly connected tool: exit %d\n%s", code, out)
	}
	if len(f.verbCalls("install-agent claude")) != 0 {
		t.Errorf("--apply without --yes changed a partly connected tool: %q", f.bashyCalls())
	}
	// With no confirmation wanted, the tool is finished with its own step,
	// once, and never the login-shell part.
	out, code = f.run(env, "--apply", "--yes")
	if code != 0 || !strings.Contains(out, "finishing claude") {
		t.Errorf("--apply --yes on a partly connected tool: exit %d\n%s", code, out)
	}
	if c := f.verbCalls("install-agent claude"); len(c) != 1 || c[0] != "install-agent claude --all --yes --skip-shell --missing-only" {
		t.Errorf("want one finishing call, got %q", c)
	}
	if len(f.verbCalls("install-agent --all")) != 0 {
		t.Errorf("--apply ran the connect again: %q", f.bashyCalls())
	}
}

// On Windows an installer changes the user's PATH in the registry; the session
// it runs in keeps the old one. What a new terminal finds is what counts.
func TestWindowsPathIsReadFromTheRegistry(t *testing.T) {
	f := newFixture(t, "claude")
	root := t.TempDir()
	installed := filepath.Join(root, "local", "outpost")
	tools := filepath.Join(root, "tools")
	for p, body := range map[string]string{
		filepath.Join(installed, "bashy.exe"): "",
		filepath.Join(tools, "reg.exe"):       "#!/bin/sh\n[ \"$*\" = 'query HKCU\\Environment' ] || exit 1\nprintf '\\nHKEY_CURRENT_USER\\\\Environment\\n    SECRET    REG_SZ    do-not-print\\n    Path    REG_EXPAND_SZ    %s\\n' \"$FAKE_USER_PATH\"\n",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	look := func(userPath string) row {
		t.Helper()
		d := f.survey("WAKEUP_OS=windows", "PATH="+tools+":/usr/bin:/bin", "FAKE_ROOT="+root, "FAKE_USER_PATH="+userPath,
			"LOOP=%LOOP%", "PING=%PONG%", "PONG=%PING%")
		return d.row(t, "bashy on the PATH")
	}
	for _, userPath := range []string{"/nowhere;" + installed, `;%FAKE_ROOT%\local\outpost\;/nowhere`} {
		if r := look(userPath); r.Status != "ok" || r.Next != "" || !strings.Contains(r.Detail, "new terminals") {
			t.Errorf("user PATH %q: %+v, want ok", userPath, r)
		}
	}
	// Windows expands a value once: a variable that names itself, or two that
	// name each other, stay as they are and never loop.
	if r := look("%LOOP%;%PING%;100%;%NOT SET%;" + `%FAKE_ROOT%\local\outpost`); r.Status != "ok" {
		t.Errorf("a self-naming variable hid bashy: %+v", r)
	}
	if r := look("%LOOP%"); r.Status != "missing" {
		t.Errorf("a self-naming variable alone: %+v, want missing", r)
	}
	if r := look("/nowhere;%NOT_SET%"); r.Status != "missing" || r.Next != "bashy self install" {
		t.Errorf("bashy is not on the user PATH: %+v, want missing", r)
	}
}
