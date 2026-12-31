// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

//go:build e2e

// End-to-end: build the real bashy binary and confirm every command that
// `bashy commands` advertises actually dispatches — no "No such command" / "not in
// this build" / "No such file". Runs identically on macOS and Windows via
//
//	go test -tags e2e ./internal/agentos/
package agentos

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"gopkg.in/yaml.v3"
)

// unsupportedSignals are substrings that mean a command did NOT dispatch to a real
// handler (the failure modes this goal forbids). Checked on verb `--help` output
// (cobra help is clean, so any of these means a broken/absent handler) and on the
// coreutils execution smoke.
var unsupportedSignals = []string{
	"no such command",           // bashy tool dispatch, unregistered
	"not in this build",         // engine stub, old behavior
	"rebuild with -tags",        // engine stub, old behavior
	"no such file or directory", // verb fell through to exec its own name (the docker bug)
	"command not found",         // verb/tool fell through to PATH and wasn't found
}

var (
	buildOnce sync.Once
	builtBin  string
	buildErr  error
)

func bashyBinary(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		// Escape hatch: a prebuilt binary (e.g. cross-compiled bashy.exe shipped
		// to a Windows host that has no Go toolchain/source tree). Lets the same
		// dispatch e2e run on macOS and Windows identically. The tests that
		// answer as the person need it built with -tags bashy_ask_fake.
		if p := strings.TrimSpace(os.Getenv("BASHY_E2E_BIN")); p != "" {
			builtBin = p
			return
		}
		root, ok := findBashySourceRoot(mustGetwd())
		if !ok {
			buildErr = os.ErrNotExist
			return
		}
		out := filepath.Join(os.TempDir(), "bashy-e2e-cmds")
		if runtime.GOOS == "windows" {
			out += ".exe"
		}
		cmd := exec.Command("go", "build", "-tags", "bashy_ask_fake", "-o", out, "./cmd/bashy")
		cmd.Dir = root
		if b, err := cmd.CombinedOutput(); err != nil {
			buildErr = err
			t.Logf("build output:\n%s", b)
			return
		}
		builtBin = out
	})
	if buildErr != nil {
		t.Fatalf("build bashy: %v", buildErr)
	}
	return builtBin
}

func runBashy(bin string, args ...string) (string, int) {
	return runBashyEnv(bin, nil, args...)
}

func runBashyEnv(bin string, env []string, args ...string) (string, int) {
	cmd := exec.Command(bin, args...)
	cmd.Env = append(append(os.Environ(), "BASHY_AGENTIC=1"), env...)
	cmd.Stdin = strings.NewReader("") // empty stdin so stdin-reading tools never hang
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	}
	return string(out), code
}

func unsupportedSignal(out string) string {
	lo := strings.ToLower(out)
	for _, s := range unsupportedSignals {
		if strings.Contains(lo, s) {
			return s
		}
	}
	return ""
}

func firstLineOf(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func featureAvailable(bin, name string) (bool, string) {
	o, _, _ := runBashyStd(bin, "commands", name, "--features", "--json")
	var info map[string]any
	if err := json.Unmarshal([]byte(o), &info); err != nil {
		return false, "no feature report"
	}
	class, _ := info["class"].(string)
	return info["available"] == true && class != "not-found", class
}

// TestE2EDoctor is the first e2e: build the real binary and run `bashy doctor`,
// the environment self-diagnostic. It must emit its JSON envelope, sweep the
// coreutils userland + every managed external, and exit 0 (warnings are allowed —
// doctor is advisory). This is the fast canary before the fuller dispatch sweep.
func TestE2EDoctor(t *testing.T) {
	bin := bashyBinary(t)

	// JSON envelope: schema + a non-empty check list including the tool-surface sweep.
	out, stderr, code := runBashyStd(bin, "doctor", "--json")
	if code != 0 {
		t.Fatalf("`bashy doctor --json` exited %d:\nstdout=%s\nstderr=%s", code, out, stderr)
	}
	var env struct {
		Schema string `json:"schema_version"`
		Checks []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
			Detail string `json:"detail"`
		} `json:"checks"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("decode doctor json: %v\n%s", err, out)
	}
	if env.Schema != "bashy-doctor-v1" {
		t.Errorf("doctor schema_version = %q, want bashy-doctor-v1", env.Schema)
	}
	if len(env.Checks) == 0 {
		t.Fatal("doctor emitted no checks")
	}

	byName := map[string]string{} // name -> status
	for _, c := range env.Checks {
		byName[c.Name] = c.Status
		if c.Status != "ok" && c.Status != "warn" && c.Status != "info" {
			t.Errorf("doctor check %q has invalid status %q", c.Name, c.Status)
		}
	}
	// The command-surface sweep must be present and healthy.
	if s, ok := byName["coreutils userland"]; !ok {
		t.Error("doctor is missing the 'coreutils userland' check")
	} else if s != "ok" {
		t.Errorf("'coreutils userland' status = %q, want ok", s)
	}
	if _, ok := byName["front-door verbs"]; !ok {
		t.Error("doctor is missing the 'front-door verbs' check")
	}
	// Every managed external must be reported (each 'ext: <name>').
	for _, ext := range []string{"podman", "ollama", "gh", "loom", "go"} {
		if _, ok := byName["ext: "+ext]; !ok {
			t.Errorf("doctor is missing the 'ext: %s' check", ext)
		}
	}

	// Plain (human) form must also render and exit 0.
	plain, code := runBashy(bin, "doctor")
	if code != 0 {
		t.Fatalf("`bashy doctor` exited %d:\n%s", code, plain)
	}
	if !strings.Contains(plain, "coreutils userland") || !strings.Contains(plain, "ext: ollama") {
		t.Errorf("plain doctor output missing tool-surface sweep:\n%s", plain)
	}
}

// TestE2EAllListedCommandsDispatch runs the real binary and checks every command
// `bashy commands` prints:
//   - coreutils tools: recognized+available per the binary (all of them), plus a
//     live execution smoke proves the in-process userland actually runs;
//   - native + engine front-door verbs: really invoked (`--help`), asserting no
//     unsupported signal (the docker/podman regression class);
//   - download/passthrough verbs: dispatch recognition (so we don't pull hundreds
//     of MB of upstream tools).
func TestE2EAllListedCommandsDispatch(t *testing.T) {
	bin := bashyBinary(t)

	out, stderr, code := runBashyStd(bin, "commands", "--json")
	if code != 0 {
		t.Fatalf("`bashy commands --json` exited %d:\nstdout=%s\nstderr=%s", code, out, stderr)
	}
	var cat struct {
		Builtins  []string `json:"builtins"`
		Coreutils []string `json:"coreutils"`
		Verbs     []string `json:"verbs"`
	}
	if err := json.Unmarshal([]byte(out), &cat); err != nil {
		t.Fatalf("decode commands json: %v\n%s", err, out)
	}
	if len(cat.Coreutils) == 0 || len(cat.Verbs) == 0 {
		t.Fatalf("empty catalog: %d coreutils, %d verbs", len(cat.Coreutils), len(cat.Verbs))
	}

	if !contains(cat.Verbs, "feedback") {
		t.Fatal("feedback missing from the front-door catalog")
	}

	// Builtins: a sample resolves as a builtin.
	for _, b := range []string{"cd", "export", "echo", "read"} {
		if !contains(cat.Builtins, b) {
			continue
		}
		if o, _, _ := runBashyStd(bin, "-c", "type -t "+b); strings.TrimSpace(o) != "builtin" {
			t.Errorf("builtin %q did not resolve as a builtin: %q", b, strings.TrimSpace(o))
		}
	}

	// coreutils: every listed tool is recognized+available per the binary. (--help
	// is not universal across tools, and stdin-readers would hang, so per-tool we
	// check dispatch recognition, not execution.)
	for _, tool := range cat.Coreutils {
		if ok, class := featureAvailable(bin, tool); !ok {
			t.Errorf("coreutils %q is listed but not available per dispatch (class=%s)", tool, class)
		}
	}
	// ...and a live smoke proves the in-process userland actually runs.
	smoke, code := runBashy(bin, "-c", `printf 'a\nb\n' | grep b | tr a-z A-Z | wc -l`)
	if s := unsupportedSignal(smoke); s != "" || code != 0 {
		t.Errorf("coreutils execution smoke failed (%q, exit %d): %s", s, code, firstLineOf(smoke))
	}

	// The retired `supervisord DAG.md TARGET` form is refused with the unit
	// that replaces it, never run (Sprint 418 S19).
	if o, code := runBashy(bin, "supervisord", "DAG.md", "svc"); code != 2 ||
		!strings.Contains(o, "exec: [bashy, dag, DAG.md, svc]") || !strings.Contains(o, "bashy service add") {
		t.Errorf("supervisord DAG.md TARGET: exit %d, want 2 with the unit form: %s", code, firstLineOf(o))
	}

	// Native front-door verbs (safe, side-effect-free `--help`) + engine verbs
	// (docker/podman/ollama — the regression class) are really invoked.
	native := set("install-agent", "weave", "sprint", "claim", "chat", "agent", "model", "tool", "person", "sdlc", "web", "dag",
		"schedule", "secret", "ask", "feedback", "bus", "skill", "app", "run", "commands", "inspect", "context", "doctor",
		"self", "src", "transcribe", "check", "verify", "git", "dhnt", "release", "awd", "supervisord", "service", "limit", "mod", "linux",
		// hidden number aliases: byte-identical to their singular, and the only
		// thing that proves the `case` arm exists is invoking them.
		"agents", "models", "tools", "people", "skills", "secrets", "apps", "messages", "issue", "todo")
	engine := set("podman", "ollama", "docker")

	for _, v := range cat.Verbs {
		switch {
		case engine[v], native[v]:
			o, _ := runBashy(bin, v, "--help")
			if s := unsupportedSignal(o); s != "" {
				t.Errorf("verb %q is listed but unsupported (%q): %s", v, s, firstLineOf(o))
			}
			if v == "sprint" {
				// Assert against the CONSTANT the help is built from, never a
				// copy of its prose. Two parallel workers each wrote an owner-
				// accountability contract on 2026-08-30; the surviving wording
				// is ownerAccountabilityHelp, and the sentences pinned here
				// were the other one's. This gate then failed on all three
				// OSes for two days over wording, while the guarantee it
				// exists to protect was present the whole time. Comparing
				// against the source of truth cannot drift that way.
				normalized := strings.Join(strings.Fields(o), " ")
				want := strings.Join(strings.Fields(ownerAccountabilityHelp), " ")
				if !strings.Contains(normalized, want) {
					t.Errorf("sprint help does not carry the owner-accountability contract\nwant it to contain: %q\ngot: %q", want, normalized)
				}
			}
		default:
			// Download/passthrough verb (gh/act/rclone/loom/zot/seaweedfs/kopia/
			// mirror/go/cmake/clang): confirm dispatch recognition without pulling
			// the upstream tool.
			if ok, class := featureAvailable(bin, v); !ok {
				t.Errorf("verb %q is listed but dispatch does not recognize it (class=%s)", v, class)
			}
		}
	}

	// Hidden verbs are reachable as `bashy <name>` even though the default
	// catalog omits them, so they are gated the same way. An atlas alias row
	// is metadata; only the dispatch switch makes the spelling work, and a
	// forgotten arm would otherwise ship silently under --all.
	out, stderr, code = runBashyStd(bin, "commands", "--json", "--all")
	if code != 0 {
		t.Fatalf("`bashy commands --json --all` exited %d:\nstdout=%s\nstderr=%s", code, out, stderr)
	}
	var all struct {
		Hidden []string `json:"hidden_verbs"`
	}
	if err := json.Unmarshal([]byte(out), &all); err != nil {
		t.Fatalf("decode commands --all json: %v\n%s", err, out)
	}
	if len(all.Hidden) == 0 {
		t.Fatalf("`commands --json --all` lists no hidden_verbs; expected the alias spellings")
	}
	for _, v := range all.Hidden {
		if !native[v] {
			if ok, class := featureAvailable(bin, v); !ok {
				t.Errorf("hidden verb %q is listed but dispatch does not recognize it (class=%s)", v, class)
			}
			continue
		}
		o, _ := runBashy(bin, v, "--help")
		if s := unsupportedSignal(o); s != "" {
			t.Errorf("hidden verb %q is listed but unsupported (%q): %s", v, s, firstLineOf(o))
		}
	}
}

// TestE2EWhyRejectsUnpinnedVersionOffline proves both AgentOS entry paths
// reach the embedded managed-external wrapper without consulting its cache or
// GitHub. An invalid version is rejected before either operation.
func TestE2EWhyRejectsUnpinnedVersionOffline(t *testing.T) {
	bin := bashyBinary(t)
	env := []string{
		"BASHY_BIN_CACHE=" + t.TempDir(),
		"WHY_VERSION=v0.0.0",
	}
	want := `why: unsupported version override "v0.0.0": only v0.3.3 is pinned and supported`

	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "front door", args: []string{"why"}},
		{name: "shell userland", args: []string{"-c", "why"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, code := runBashyStdEnv(bin, env, tc.args...)
			if code != 1 {
				t.Fatalf("exit = %d, want 1; stdout=%q stderr=%q", code, stdout, stderr)
			}
			if stdout != "" {
				t.Fatalf("stdout = %q, want empty", stdout)
			}
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr missing offline version rejection %q: %q", want, stderr)
			}
			if strings.Contains(stderr, "resolve witr") || strings.Contains(stderr, "ensure witr") {
				t.Fatalf("version rejection reached network/install path: %q", stderr)
			}
		})
	}
}

func TestE2EClaimDispatches(t *testing.T) {
	bin := bashyBinary(t)
	env := []string{"BASHY_COORD_DIR=" + t.TempDir(), "BASHY_EPISODE=test-claim-dispatch"}

	for _, args := range [][]string{
		{"claim"},
		{"claim", "list"},
		{"claim", "release"},
	} {
		out, code := runBashyEnv(bin, env, args...)
		if code != 0 {
			t.Fatalf("`bashy %s` exited %d:\n%s", strings.Join(args, " "), code, out)
		}
		if s := unsupportedSignal(out); s != "" {
			t.Fatalf("`bashy %s` hit unsupported signal %q:\n%s", strings.Join(args, " "), s, out)
		}
	}
}

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// runBashyStd is runBashy with stdout and stderr separated. Machine-readable
// output must never be decoded from CombinedOutput: diagnostics belong to stderr.
func runBashyStd(bin string, args ...string) (stdout, stderr string, code int) {
	return runBashyStdEnv(bin, nil, args...)
}

func runBashyStdEnv(bin string, env []string, args ...string) (stdout, stderr string, code int) {
	cmd := exec.Command(bin, args...)
	cmd.Env = append(append(os.Environ(), "BASHY_AGENTIC=1"), env...)
	cmd.Stdin = strings.NewReader("")
	var out, errb strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	}
	return out.String(), errb.String(), code
}

// TestE2EMachineOutputKeepsTelemetryOnStderr pins the CLI stream contract:
// structured stdout remains directly parseable while operational notices stay
// visible to humans on stderr. Telemetry remains enabled in both modes.
func TestE2EMachineOutputKeepsTelemetryOnStderr(t *testing.T) {
	bin := bashyBinary(t)
	scratch := scratchKBE2EEnv(t)
	env := append([]string{}, scratch.vars...)
	env = append(env,
		"OTEL_TRACES_EXPORTER=file",
		"BASHY_TELEMETRY_QUIET=",
		// Captured agent stderr is intentionally quiet by default. This test is
		// about stream placement, so request the notice explicitly instead of
		// letting the invoker's CI/agent markers decide the verdict.
		"BASHY_TELEMETRY_NOTICE=1",
		"BASHY_OTEL_SPOOL="+filepath.Join(t.TempDir(), "spans.jsonl"),
	)

	stdout, stderr, code := runBashyStdEnv(bin, env, "commands", "--json")
	if code != 0 {
		t.Fatalf("commands --json exited %d:\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}
	if !json.Valid([]byte(stdout)) {
		t.Fatalf("commands --json stdout is not clean JSON: %q", stdout)
	}
	if strings.Contains(stdout, "telemetry on") {
		t.Fatalf("telemetry notice leaked into JSON stdout: %q", stdout)
	}
	if !strings.Contains(stderr, "bashy: telemetry on") {
		t.Fatalf("telemetry notice missing from JSON-mode stderr: %q", stderr)
	}

	stdout, stderr, code = runBashyStdEnv(bin, env, "commands")
	if code != 0 || strings.TrimSpace(stdout) == "" {
		t.Fatalf("human commands output failed (exit %d): %q", code, stdout)
	}
	if !strings.Contains(stderr, "bashy: telemetry on") {
		t.Fatalf("human-mode telemetry notice missing from stderr: %q", stderr)
	}
}

// TestSkillsE2E drives the env-gated skills catalog end to end: list shows
// the embedded conductor (ungated → applicable everywhere), probe emits a
// parseable coordinate, and show keeps skill content on stdout with the
// verdict annotation on stderr.
func TestSkillsE2E(t *testing.T) {
	bin := bashyBinary(t)

	stdout, _, code := runBashyStd(bin, "skills", "list")
	if code != 0 || !contains(strings.Fields(stdout), "conductor") {
		t.Fatalf("skills list (exit %d):\n%s", code, stdout)
	}

	stdout, _, code = runBashyStd(bin, "skills", "probe", "--json")
	if code != 0 {
		t.Fatalf("skills probe --json exit %d:\n%s", code, stdout)
	}
	var probe struct {
		Probes     map[string]string `json:"probes"`
		ContextKey string            `json:"context_key"`
	}
	if err := json.Unmarshal([]byte(stdout), &probe); err != nil {
		t.Fatalf("probe json: %v\n%s", err, stdout)
	}
	if probe.Probes["os"] == "" || probe.Probes["arch"] == "" || !strings.HasPrefix(probe.ContextKey, "c") {
		t.Fatalf("probe = %+v", probe)
	}

	stdout, stderr, code := runBashyStd(bin, "skills", "show", "conductor")
	if code != 0 || !strings.HasPrefix(stdout, "---\n") || strings.Contains(stdout, "ring=") {
		t.Fatalf("skills show stdout not byte-clean (exit %d): %.120q", code, stdout)
	}
	if !strings.Contains(stderr, "ring=embedded") {
		t.Fatalf("skills show stderr missing verdict: %q", stderr)
	}

	if _, _, code := runBashyStd(bin, "skills", "show", "no-such-skill"); code == 0 {
		t.Fatal("skills show no-such-skill exited 0")
	}

	stdout, stderr, code = runBashyStd(bin, "conductor")
	if code != 0 || !strings.Contains(stdout, "name: conductor") {
		t.Fatalf("skill-name fallthrough stdout (exit %d): %.120q", code, stdout)
	}
	if !strings.Contains(stderr, "ring=embedded") {
		t.Fatalf("skill-name fallthrough stderr missing verdict: %q", stderr)
	}

	stdout, stderr, code = runBashyStd(bin, "definitely-not-a-skill")
	if code != 127 || stdout != "" || !strings.Contains(stderr, "command not found") {
		t.Fatalf("missing skill fallthrough = code %d stdout %.80q stderr %.120q", code, stdout, stderr)
	}
}

// TestSeatAuthorityInvariantsE2E pins the governance contract as it reaches an
// agent: the EMBEDDED skill text, read back out of the built binary, not the
// source tree. The invariant is that the steward appoints and qualifies
// conductor seats and a conductor never self-selects its seat or its successor
// — with worker-fleet sizing still exclusively the conductor's. Each clause is
// asserted positively (the rule is stated) and negatively (the wording that
// used to contradict it is gone), because a skill that merely dropped the old
// text would read as governed while saying nothing.
func TestSeatAuthorityInvariantsE2E(t *testing.T) {
	bin := bashyBinary(t)

	// Wording removed in the governance correction. Present in either skill it
	// re-opens self-selection, so both bodies are checked against the same set.
	forbidden := []string{
		"Staffing — pick the conductor",
		"Backup conductor + self-handoff",
		"self-handoff",
	}

	for _, tc := range []struct {
		skill string
		// require: substrings the embedded body must carry, each keyed by the
		// invariant it encodes so a failure names the rule, not a string.
		require map[string]string
	}{
		{
			skill: "conductor",
			require: map[string]string{
				"appointed, not self-selected":   "you are APPOINTED, you are not self-selected",
				"steward appoints seats":         "The steward appoints and qualifies conductor seats",
				"no self-named successor":        "never names its own successor",
				"conductor still owns its fleet": "worker fleet",
				"sub-hub adds no steward layer":  "no steward-facing ownership layer",
				"standby notifies the steward":   "checkpoints and notifies the steward",
				"scope routes via the steward":   "Scope moves only through the steward",
				// Wrap-safe: the source line breaks after "cannot hand scope".
				"no lateral scope transfer":       "laterally to another conductor",
				"seats are not held concurrently": "must not hold a steward seat and a conductor seat at the same time",
				"ownership sentence":              "The sprint manager is always responsible for the sprint's delivery from beginning to end, even when work is delegated.",
				"delegation contract":             "Delegation transfers execution, not accountability: owner retains lease, integration sequencing, independent final verification, continuity, and cleanup responsibility.",
			},
		},
		{
			skill: "steward",
			require: map[string]string{
				"steward appoints and qualifies":  "You appoint and qualify conductor seats",
				"conductor never self-selects":    "a conductor never selects its own seat",
				"conductor sizes its own fleet":   "Each conductor decides **how many workers**",
				"foreman stays the conductor's":   "still that conductor's worker",
				"standby is not a transfer":       "not a lateral transfer",
				"steward records the boundary":    "Record the old and the new boundary before the receiving conductor",
				"seats are not held concurrently": "never hold a steward seat and a conductor seat at the same",
			},
		},
	} {
		t.Run(tc.skill, func(t *testing.T) {
			stdout, _, code := runBashyStd(bin, "skills", "show", tc.skill)
			if code != 0 {
				t.Fatalf("skills show %s exit %d:\n%s", tc.skill, code, stdout)
			}
			normalized := strings.Join(strings.Fields(stdout), " ")
			for rule, want := range tc.require {
				if !strings.Contains(normalized, strings.Join(strings.Fields(want), " ")) {
					t.Errorf("embedded %s skill does not state %q (missing %q)", tc.skill, rule, want)
				}
			}
			for _, bad := range forbidden {
				if strings.Contains(stdout, bad) {
					t.Errorf("embedded %s skill still carries contradictory wording %q", tc.skill, bad)
				}
			}
		})
	}
}

// TestSupervisoryTurnOrderE2E pins the first decision an embedded supervising
// skill asks an agent to make. User direction must be applied before any
// task-specific plan or worker inspection; the remainder is intentionally
// derived rather than a Sprint-specific fixed checklist.
func TestSupervisoryTurnOrderE2E(t *testing.T) {
	bin := bashyBinary(t)

	for _, skill := range []string{"steward", "conductor"} {
		t.Run(skill, func(t *testing.T) {
			stdout, _, code := runBashyStd(bin, "skills", "show", skill)
			if code != 0 {
				t.Fatalf("skills show %s exit %d:\n%s", skill, code, stdout)
			}
			human := strings.Index(stdout, "Before consulting dashboards, queues, plans, or workers")
			if human < 0 {
				human = strings.Index(stdout, "At the start of every conductor or foreman turn")
			}
			planning := strings.Index(stdout, "derive the remaining TODO")
			if planning < 0 {
				planning = strings.Index(stdout, "Derive the rest of the TODO")
			}
			if human < 0 || planning < 0 || human >= planning {
				t.Fatalf("embedded %s skill does not put new human instructions before the derived TODO", skill)
			}
			if !strings.Contains(stdout, "not a fixed Sprint or Scrum checklist") &&
				!strings.Contains(stdout, "not impose those examples as a universal Sprint/Scrum sequence") {
				t.Errorf("embedded %s skill does not keep the remaining TODO task-specific", skill)
			}
		})
	}
}

// TestSkillsAddVerifyE2E drives the P1 verified-admission loop end to end
// against an isolated store ($BASHY_SKILLS_DIR): author a dual-bundle
// skill, add it, see it env-gated in list, verify it, and confirm the
// admission gate refuses a broken canonical face.
func TestSkillsAddVerifyE2E(t *testing.T) {
	bin := bashyBinary(t)
	store := t.TempDir()
	env := "BASHY_SKILLS_DIR=" + store

	run := func(args ...string) (string, string, int) {
		cmd := exec.Command(bin, args...)
		cmd.Env = append(os.Environ(), "BASHY_AGENTIC=1", env)
		cmd.Stdin = strings.NewReader("")
		var out, errb strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		return out.String(), errb.String(), code
	}

	src := t.TempDir()
	dir := filepath.Join(src, "port-check")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	frontmatter := "---\nname: port-check\ndescription: example dual-bundle skill\nmetadata:\n  requires: \"os=linux,darwin,windows\"\n  check-tests: \"true\"\n---\n# port-check\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(frontmatter), 0o644); err != nil {
		t.Fatal(err)
	}
	canon := "sokilili demo efefecato reada wurite fini enisure gereeni fini fini\n"
	if err := os.WriteFile(filepath.Join(dir, "skill.dhnt"), []byte(canon), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, _, code := run("skills", "add", dir)
	if code != 0 || !strings.Contains(stdout, "identity: h") {
		t.Fatalf("add (exit %d):\n%s", code, stdout)
	}

	stdout, _, code = run("skills", "list")
	if code != 0 || !contains(strings.Fields(stdout), "port-check") {
		t.Fatalf("list after add (exit %d):\n%s", code, stdout)
	}

	stdout, _, code = run("skills", "verify", "port-check")
	if code != 0 || !strings.Contains(stdout, "valid: true") {
		t.Fatalf("verify (exit %d):\n%s", code, stdout)
	}

	// P2: run the skill — contract binds to metadata check-tests, the
	// attestation is stored in the isolated store, exit 0 iff Valid.
	stdout, _, code = run("skills", "run", "port-check")
	if code != 0 || !strings.Contains(stdout, "valid: true") || !strings.Contains(stdout, "passed: gereeni") {
		t.Fatalf("run (exit %d):\n%s", code, stdout)
	}
	if _, err := os.Stat(filepath.Join(store, "attest", "port-check.jsonl")); err != nil {
		t.Fatalf("attestation not stored: %v", err)
	}

	// Broken canonical face: loud refusal, nothing installed.
	bad := filepath.Join(src, "bad-face")
	if err := os.MkdirAll(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "SKILL.md"), []byte("---\nname: bad-face\ndescription: x\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "skill.dhnt"), []byte("NOT canonical\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, code := run("skills", "add", bad); code == 0 {
		t.Fatal("bad-face admitted")
	}
	if _, err := os.Stat(filepath.Join(store, "bad-face")); err == nil {
		t.Fatal("bad-face installed despite gate failure")
	}
}

// TestSkillsAdaptE2E drives the P3 contribution loop through the real
// binary with a fake script repair agent: baseline fails, the agent
// proposes a fixing step, the fix is verified/folded/saved, and a plain
// re-run heals via the overlay after drift.
func TestSkillsAdaptE2E(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake repair agent is a shell script")
	}
	bin := bashyBinary(t)
	store, work, src := t.TempDir(), t.TempDir(), t.TempDir()
	flag := filepath.Join(work, "flag.txt")

	dir := filepath.Join(src, "demo-heal")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	fm := "---\nname: demo-heal\ndescription: self-healing example\nmetadata:\n  check-tests: \"test -f " + flag + "\"\n---\n# demo-heal\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(fm), 0o644); err != nil {
		t.Fatal(err)
	}
	canon := "sokilili demo efefecato reada wurite fini enisure gereeni fini fini\n"
	if err := os.WriteFile(filepath.Join(dir, "skill.dhnt"), []byte(canon), 0o644); err != nil {
		t.Fatal(err)
	}

	agent := filepath.Join(src, "fake-agent.sh")
	reply := "<dhnt>sokilili demo efefecato reada wurite fini sotepo one faceto fini enisure gereeni fini fini</dhnt>\n" +
		"<meta>\nstep-faceto: echo healed > " + flag + "\n</meta>\n"
	if err := os.WriteFile(agent, []byte("#!/bin/sh\nprintf '%s' '"+strings.ReplaceAll(reply, "'", "'\\''")+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) (string, string, int) {
		cmd := exec.Command(bin, args...)
		cmd.Dir = work
		cmd.Env = append(os.Environ(), "BASHY_AGENTIC=1", "BASHY_SKILLS_DIR="+store)
		cmd.Stdin = strings.NewReader("")
		var out, errb strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		return out.String(), errb.String(), code
	}

	if _, _, code := run("skills", "add", dir); code != 0 {
		t.Fatal("add failed")
	}
	stdout, stderr, code := run("skills", "run", "demo-heal", "--adapt", "--repair-agent", agent)
	if code != 0 || !strings.Contains(stdout, "outcome: repaired") {
		t.Fatalf("adapt (exit %d):\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}
	// Drift: remove the artifact; a PLAIN run heals via the overlay.
	if err := os.Remove(flag); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code = run("skills", "run", "demo-heal")
	if code != 0 || !strings.Contains(stdout, "valid: true") || !strings.Contains(stderr, "learned version") {
		t.Fatalf("overlay rerun (exit %d):\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}
	// Promote renders the review bundle from the learned version.
	out := filepath.Join(work, "bundle")
	if stdout, _, code = run("skills", "promote", "demo-heal", "--out", out); code != 0 {
		t.Fatalf("promote (exit %d): %s", code, stdout)
	}
	promo, err := os.ReadFile(filepath.Join(out, "PROMOTION.md"))
	if err != nil || !strings.Contains(string(promo), "preserved from base: **true**") {
		t.Fatalf("PROMOTION.md: %v", err)
	}
}

// TestSkillsStandaloneSurfacesE2E: the standalone-first surfaces — the
// embedded general-purpose skills ship with the binary, a shared catalog dir
// ($BASHY_SKILLS_PATH — a cloned skills repo) is a read-only ring, and `bashy
// context` advertises applicable skills first-hop.
func TestSkillsStandaloneSurfacesE2E(t *testing.T) {
	bin := bashyBinary(t)
	store, shared := t.TempDir(), t.TempDir()

	sdir := filepath.Join(shared, "team-tip")
	if err := os.MkdirAll(sdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sdir, "SKILL.md"),
		[]byte("---\nname: team-tip\ndescription: from the shared catalog\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) (string, int) {
		stdout, _, code := runBashyStdEnv(bin, []string{
			"BASHY_SKILLS_DIR=" + store,
			"BASHY_SKILLS_PATH=" + shared,
		}, args...)
		return stdout, code
	}

	out, code := run("skills", "list", "--json", "--all")
	if code != 0 {
		t.Fatalf("list: %s", out)
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	found := map[string]map[string]any{}
	for _, r := range rows {
		found[r["name"].(string)] = r
	}
	if r := found["team-tip"]; r == nil || r["ring"] != "shared" {
		t.Fatalf("team-tip row: %+v", found["team-tip"])
	}

	// context advertises applicable skills (L1 progressive disclosure).
	out, code = run("context", "--json")
	if code != 0 {
		t.Fatalf("context: %s", out)
	}
	var report struct {
		Skills []struct {
			Name     string `json:"name"`
			Verified bool   `json:"verified"`
			Ring     string `json:"ring"`
		} `json:"skills"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("context json: %v", err)
	}
	names := map[string]bool{}
	verified := map[string]bool{}
	for _, s := range report.Skills {
		names[s.Name] = true
		verified[s.Name] = s.Verified
	}
	if !names["conductor"] || !names["team-tip"] || !names["bashy"] {
		t.Fatalf("context skills: %+v", report.Skills)
	}
	if verified["team-tip"] {
		t.Fatalf("verified flags: %+v", report.Skills)
	}
}

// TestSkillsAdvertisementLadderE2E drives the ladder through the real
// binary: the L1 once-per-repo hint (agent detected + agent-naive repo),
// its suppression in configured repos, the L2 export verb with the
// ownership marker, and the shell→agent manifest env from the preamble.
func TestSkillsAdvertisementLadderE2E(t *testing.T) {
	bin := bashyBinary(t)
	store := t.TempDir()

	// Neutralize every agent marker inherited from THIS harness (the e2e
	// itself may run under an agentic tool), then add back per case.
	neutral := []string{
		"CLAUDECODE=", "CLAUDE_CODE_ENTRYPOINT=", "CODEX_SANDBOX=", "CODEX_THREAD_ID=",
		"GEMINI_CLI=", "CURSOR_AGENT=", "CURSOR_TRACE_ID=", "GOOSE_TERMINAL=",
		"OPENCODE_CLIENT=", "CLINE_ACTIVE=", "AGENT=", "AI_AGENT=",
	}
	run := func(dir string, extraEnv []string, args ...string) (string, string, int) {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		env := append(os.Environ(), neutral...)
		cmd.Env = append(append(env, "BASHY_SKILLS_DIR="+store), extraEnv...)
		cmd.Stdin = strings.NewReader("")
		var out, errb strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		return out.String(), errb.String(), code
	}

	// L1: agent-naive repo → one hint, then silence.
	naive := t.TempDir()
	if err := exec.Command("git", "-C", naive, "init", "-q").Run(); err != nil {
		t.Skip("git unavailable")
	}
	agentEnv := []string{"CLAUDECODE=1"}
	_, stderr, _ := run(naive, agentEnv, "skills", "list")
	if !strings.Contains(stderr, "bashy skill show bashy") {
		t.Fatalf("no L1 hint:\n%s", stderr)
	}
	_, stderr, _ = run(naive, agentEnv, "skills", "list")
	if strings.Contains(stderr, "bashy skill show bashy") {
		t.Fatalf("hint repeated:\n%s", stderr)
	}

	// The documented hint kill-switch also suppresses the L1 advertisement on
	// its first invocation; it must not write agent-dependent stderr or consume
	// the once-per-repo marker.
	disabled := t.TempDir()
	if err := exec.Command("git", "-C", disabled, "init", "-q").Run(); err != nil {
		t.Skip("git unavailable")
	}
	_, stderr, _ = run(disabled, append(agentEnv, "BASHY_HINTS=off"), "skills", "list")
	if strings.Contains(stderr, "bashy skill show bashy") || strings.Contains(stderr, "detected") {
		t.Fatalf("BASHY_HINTS=off emitted L1 hint:\n%s", stderr)
	}

	// Configured repo → never hints.
	configured := t.TempDir()
	if err := exec.Command("git", "-C", configured, "init", "-q").Run(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configured, "AGENTS.md"), []byte("# agents\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, _ = run(configured, agentEnv, "skills", "list")
	if strings.Contains(stderr, "bashy skill show bashy") {
		t.Fatalf("hinted in a configured repo:\n%s", stderr)
	}

	// No agent driving → never hints.
	quiet := t.TempDir()
	if err := exec.Command("git", "-C", quiet, "init", "-q").Run(); err != nil {
		t.Fatal(err)
	}
	_, stderr, _ = run(quiet, nil, "skills", "list")
	if strings.Contains(stderr, "bashy skill show bashy") {
		t.Fatalf("hinted without an agent:\n%s", stderr)
	}

	// L2: export the bashy skill to a directory, with ownership marker.
	out := filepath.Join(t.TempDir(), "skills")
	stdout, _, code := run(t.TempDir(), nil, "skills", "export", "bashy", "--to", out)
	if code != 0 || !strings.Contains(stdout, "exported: ") {
		t.Fatalf("export (exit %d): %s", code, stdout)
	}
	for _, f := range []string{"SKILL.md", ".bashy-export.json"} {
		if _, err := os.Stat(filepath.Join(out, "bashy", f)); err != nil {
			t.Fatalf("export missing %s", f)
		}
	}

	// L3 seed: the preamble exports the shell→agent manifest.
	stdout, _, code = run(t.TempDir(), nil, "-c", `printf %s "$BASHY_AGENT_MANIFEST"`)
	if code != 0 || !strings.Contains(stdout, "first-hop") {
		t.Fatalf("manifest (exit %d): %q", code, stdout)
	}
}

// scratchStoreEnv relocates every store the CRUD verbs can write — skills,
// fleet, and the whole bashy home — into t.TempDir(). A test that reaches
// the operator's real store is a defect, so every case below sets all six.
func scratchStoreEnv(t *testing.T) []string {
	t.Helper()
	root := t.TempDir()
	return []string{
		"BASHY_HOME=" + filepath.Join(root, "home"),
		"BASHY_FLEET_DIR=" + filepath.Join(root, "fleet"),
		"BASHY_SKILLS_DIR=" + filepath.Join(root, "skills"),
		"BASHY_TOOLS_DIR=" + filepath.Join(root, "tools"),
		"BASHY_MODELS_DIR=" + filepath.Join(root, "models"),
		"BASHY_AGENTS_DIR=" + filepath.Join(root, "agents"),
		"BASHY_COMMANDS_DIR=" + filepath.Join(root, "commands"),
		"BASHY_COMMANDS_PATH=",
		"BASHY_HINTS=off",
	}
}

// TestE2ESkillShowYAMLRecord: `skill show <name> --yaml` prints the skill's
// record — the lossless projection of its folder — as YAML with `kind: skill`
// and a files map carrying SKILL.md verbatim.
func TestE2ESkillShowYAMLRecord(t *testing.T) {
	bin := bashyBinary(t)
	stdout, stderr, code := runBashyStdEnv(bin, scratchStoreEnv(t), "skill", "show", "conductor", "--yaml")
	if code != 0 {
		t.Fatalf("skill show --yaml (exit %d): %s", code, stderr)
	}
	var rec struct {
		Name  string            `yaml:"name"`
		Kind  string            `yaml:"kind"`
		Files map[string]string `yaml:"files"`
	}
	if err := yaml.Unmarshal([]byte(stdout), &rec); err != nil {
		t.Fatalf("record is not YAML: %v\n%s", err, firstLineOf(stdout))
	}
	if rec.Kind != "skill" || rec.Name != "conductor" {
		t.Fatalf("record kind/name = %q/%q, want skill/conductor", rec.Kind, rec.Name)
	}
	body, ok := rec.Files["SKILL.md"]
	if !ok || !strings.Contains(body, "name: conductor") {
		t.Fatalf("record files map lacks SKILL.md; keys = %v", rec.Files)
	}
}

// TestE2ESkillAddRmRoundTrip: `skill add <name> --description` mints a
// minimal skill into the scratch store, `skill list` admits it, and
// `skill rm` takes it back out.
func TestE2ESkillAddRmRoundTrip(t *testing.T) {
	bin := bashyBinary(t)
	env := scratchStoreEnv(t)
	const name = "e2e-scratch-skill"

	stdout, stderr, code := runBashyStdEnv(bin, env, "skill", "add", name, "--description", "x")
	if code != 0 || !strings.Contains(stdout, "ring: local") {
		t.Fatalf("skill add (exit %d): %s%s", code, stdout, stderr)
	}
	stdout, _, code = runBashyStdEnv(bin, env, "skill", "list")
	if code != 0 || !contains(strings.Fields(stdout), name) {
		t.Fatalf("skill list after add (exit %d):\n%s", code, stdout)
	}
	stdout, stderr, code = runBashyStdEnv(bin, env, "skill", "rm", name)
	if code != 0 || !strings.Contains(stdout, "removed skill "+name) {
		t.Fatalf("skill rm (exit %d): %s%s", code, stdout, stderr)
	}
	stdout, _, code = runBashyStdEnv(bin, env, "skill", "list")
	if code != 0 || contains(strings.Fields(stdout), name) {
		t.Fatalf("skill list after rm still carries %s (exit %d):\n%s", name, code, stdout)
	}
}

// TestE2EToolSetPathRoundTrip: `tool add <name> --set path=value` mints a
// tool from dotted paths, `tool set --set` edits one, and `tool show --field`
// reads it back — the generic CRUD contract every fleet noun shares.
func TestE2EToolSetPathRoundTrip(t *testing.T) {
	bin := bashyBinary(t)
	env := scratchStoreEnv(t)

	stdout, stderr, code := runBashyStdEnv(bin, env, "tool", "add", "t1", "--set", "kind=cli", "--set", "cli.launch.exec=echo {prompt}")
	if code != 0 || !strings.Contains(stdout, "t1 (cli)") {
		t.Fatalf("tool add (exit %d): %s%s", code, stdout, stderr)
	}
	stdout, stderr, code = runBashyStdEnv(bin, env, "tool", "set", "t1", "--set", "display=T1")
	if code != 0 {
		t.Fatalf("tool set (exit %d): %s%s", code, stdout, stderr)
	}
	stdout, stderr, code = runBashyStdEnv(bin, env, "tool", "show", "t1", "--field", "display")
	if code != 0 || strings.TrimSpace(stdout) != "T1" {
		t.Fatalf("tool show --field display = %q (exit %d): %s", stdout, code, stderr)
	}
	// An unknown path fails loudly and prints the schema so the caller can
	// self-correct in one round trip.
	_, stderr, code = runBashyStdEnv(bin, env, "tool", "set", "t1", "--set", "no.such.path=1")
	if code == 0 || !strings.Contains(stderr, "cli.launch.exec") {
		t.Fatalf("tool set with an unknown path: exit %d, stderr lacks the schema:\n%s", code, stderr)
	}
}

// TestE2EComposedSatelliteOperationsWorkflow verifies the composed daily operations
// workflow (Sprint 598 Story 44d88adca4a5) with the built CLI against HTTP fixtures:
// 1. Account discovery (account list --json)
// 2. Satellite discovery and show (satellite list/show --json)
// 3. Paired-host inspection (paired-host ls --json; verify host-to-satellite gap refusal)
// 4. Explicit operations:
//   - satellite invite --json contains pairing code even when written to file
//   - satellite transfer with explicit confirmation (--yes)
//
// Verifies reads issue zero mutations, mutations occur only on explicit operations,
// and all identities and endpoints are synthetic without mutating the host.
func TestE2EComposedSatelliteOperationsWorkflow(t *testing.T) {
	bin := bashyBinary(t)
	env := scratchStoreEnv(t)

	var (
		masterMutations atomic.Int32
		satMutations    atomic.Int32
	)

	var satSrv *httptest.Server
	satSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tokens/exchange":
			satMutations.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":      "synth-invite-token",
				"expires_at": "2026-11-09T00:00:00Z",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/hosts/invites":
			satMutations.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":       "inv-synth-pair-9876",
				"expires_at": "2026-11-08T19:00:00Z",
			})
		default:
			http.Error(w, "unexpected satellite path "+r.URL.Path, http.StatusNotFound)
		}
	}))
	t.Cleanup(satSrv.Close)

	masterSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/satellites":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"satellites": []map[string]any{
					{
						"id":       "sat-synth-1",
						"name":     "sat-alpha",
						"endpoint": satSrv.URL,
						"state":    "active",
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/hosts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hosts": []map[string]any{
					{
						"host":   "host-synth-alpha",
						"online": true,
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/peers":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"peers": []map[string]any{
					{
						"host":   "host-synth-alpha",
						"owned":  true,
						"online": true,
					},
				},
			})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v1/satellites/sat-synth-1/transfer"):
			masterMutations.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"satellite_id":   "sat-synth-1",
				"from":           "owner@example.internal",
				"to":             "new-owner@example.internal",
				"transferred_at": "2026-11-08T18:00:00Z",
				"note":           "transferred successfully",
			})
		default:
			http.Error(w, "unexpected master path "+r.URL.Path, http.StatusNotFound)
		}
	}))
	t.Cleanup(masterSrv.Close)

	// Step 1: Account discovery
	stdout, stderr, code := runBashyStdEnv(bin, env, "account", "list", "--json")
	if code != 0 {
		t.Fatalf("account list (exit %d): %s\n%s", code, stdout, stderr)
	}

	// Step 2: Satellite list and show
	stdout, stderr, code = runBashyStdEnv(bin, env, "satellite", "list", "--json", "--master", masterSrv.URL, "--token", "fake-token")
	if code != 0 {
		t.Fatalf("satellite list (exit %d): %s\n%s", code, stdout, stderr)
	}
	var listEnvelope struct {
		Satellites []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Endpoint string `json:"endpoint"`
			State    string `json:"state"`
		} `json:"satellites"`
	}
	if err := json.Unmarshal([]byte(stdout), &listEnvelope); err != nil {
		t.Fatalf("unmarshal satellite list JSON: %v\n%s", err, stdout)
	}
	if len(listEnvelope.Satellites) != 1 || listEnvelope.Satellites[0].ID != "sat-synth-1" {
		t.Fatalf("unexpected satellites list: %+v", listEnvelope.Satellites)
	}

	stdout, stderr, code = runBashyStdEnv(bin, env, "satellite", "show", "sat-alpha", "--json", "--master", masterSrv.URL, "--token", "fake-token")
	if code != 0 {
		t.Fatalf("satellite show (exit %d): %s\n%s", code, stdout, stderr)
	}
	var showEnvelope struct {
		Satellite struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Endpoint string `json:"endpoint"`
			State    string `json:"state"`
		} `json:"satellite"`
	}
	if err := json.Unmarshal([]byte(stdout), &showEnvelope); err != nil {
		t.Fatalf("unmarshal satellite show JSON: %v\n%s", err, stdout)
	}
	if showEnvelope.Satellite.ID != "sat-synth-1" || showEnvelope.Satellite.Name != "sat-alpha" {
		t.Fatalf("unexpected satellite show: %+v", showEnvelope.Satellite)
	}

	// Step 3: Paired-host inspection
	stdout, stderr, code = runBashyStdEnv(bin, env, "paired-host", "ls", "--json", "--master", masterSrv.URL, "--token", "fake-token")
	if code != 0 {
		t.Fatalf("paired-host ls (exit %d): %s\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "host-synth-alpha") {
		t.Fatalf("paired-host ls output missing host-synth-alpha: %s", stdout)
	}

	// Verify genuine architectural gap: --satellite filter is explicitly refused
	stdout, stderr, code = runBashyStdEnv(bin, env, "paired-host", "ls", "--satellite", "sat-synth-1", "--master", masterSrv.URL, "--token", "fake-token")
	if code == 0 || !strings.Contains(stderr, "GET /api/v1/satellites/assignment") {
		t.Fatalf("expected missing mapping refusal on paired-host ls --satellite (exit %d):\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}

	// Ensure zero mutations have been issued during discovery/reads
	if m := masterMutations.Load(); m != 0 {
		t.Fatalf("expected 0 master mutations during reads, got %d", m)
	}
	if s := satMutations.Load(); s != 0 {
		t.Fatalf("expected 0 satellite mutations during reads, got %d", s)
	}

	// Step 4: Explicit invite mutation
	inviteFile := filepath.Join(t.TempDir(), "host.invite")
	stdout, stderr, code = runBashyStdEnv(bin, env, "satellite", "invite", "--satellite", satSrv.URL, "--token", "fake-token", "--name", "host-synth-alpha", "--to-file", inviteFile, "--json")
	if code != 0 {
		t.Fatalf("satellite invite (exit %d): %s\n%s", code, stdout, stderr)
	}
	var inviteJSON map[string]any
	if err := json.Unmarshal([]byte(stdout), &inviteJSON); err != nil {
		t.Fatalf("unmarshal invite JSON: %v\n%s", err, stdout)
	}
	if codeVal, _ := inviteJSON["code"].(string); codeVal != "inv-synth-pair-9876" {
		t.Fatalf("invite JSON missing pairing code: %v", inviteJSON)
	}
	if file, _ := inviteJSON["file"].(string); file != inviteFile {
		t.Fatalf("invite JSON missing target file: %v", inviteJSON)
	}
	fileBytes, err := os.ReadFile(inviteFile)
	if err != nil || strings.TrimSpace(string(fileBytes)) != "inv-synth-pair-9876" {
		t.Fatalf("written invite file mismatch: %s, err: %v", string(fileBytes), err)
	}

	// Explicit transfer mutation
	stdout, stderr, code = runBashyStdEnv(bin, env, "satellite", "transfer", "sat-alpha", "--to", "new-owner@example.internal", "--yes", "--master", masterSrv.URL, "--token", "fake-token")
	if code != 0 {
		t.Fatalf("satellite transfer (exit %d): %s\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "satellite: sat-synth-1") || !strings.Contains(stdout, "to: new-owner@example.internal") {
		t.Fatalf("unexpected transfer output: %s", stdout)
	}

	// Assert mutations occurred exactly as planned
	if m := masterMutations.Load(); m != 1 {
		t.Fatalf("expected exactly 1 master transfer mutation, got %d", m)
	}
	if s := satMutations.Load(); s != 2 { // exchange + mint
		t.Fatalf("expected exactly 2 satellite mutations (exchange+mint), got %d", s)
	}
}
