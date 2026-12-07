//go:build !windows

// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/fleet"
)

// onlyInstalled makes the status view and --all see exactly these tools as
// installed, whatever is on the test host's PATH.
func onlyInstalled(t *testing.T, names ...string) {
	t.Helper()
	old := installAgentLookPath
	t.Cleanup(func() { installAgentLookPath = old })
	installAgentLookPath = func(name string) (string, error) {
		for _, n := range names {
			if n == name {
				return "/fake/bin/" + name, nil
			}
		}
		return "", errors.New("not found")
	}
}

func statusEnvelope(t *testing.T, shell string) installAgentEnvelope {
	t.Helper()
	var buf bytes.Buffer
	if code := writeAgentStatusJSON(&buf, agentStatusRows(agentInstallers(false), shell), shell); code != 0 {
		t.Fatalf("status JSON exited %d", code)
	}
	var env installAgentEnvelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("decode status: %v\n%s", err, buf.String())
	}
	return env
}

func rowNamed(t *testing.T, env installAgentEnvelope, name string) installAgentRow {
	t.Helper()
	for _, r := range env.Agents {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no row for %s", name)
	return installAgentRow{}
}

// A tool whose shell is wired is not thereby connected: the status must say
// which parts are missing and name the command that adds them.
func TestInstallAgentStatusReportsEveryPart(t *testing.T) {
	setupAllHome(t)
	shell := fakeAllShell(t)
	onlyInstalled(t, "opencode", "muse")

	env := statusEnvelope(t, shell)
	oc := rowNamed(t, env, "opencode")
	if oc.Connected || oc.Next != "bashy install-agent opencode --all" {
		t.Fatalf("fresh opencode: connected=%v next=%q", oc.Connected, oc.Next)
	}
	for part, want := range map[string]string{"shell": "missing", "mcp": "missing", "hooks": "not supported", "skill": "missing"} {
		if oc.Parts[part] != want {
			t.Errorf("opencode %s = %q, want %q", part, oc.Parts[part], want)
		}
	}
	claude := rowNamed(t, env, "claude")
	if claude.Installed || claude.Connected || claude.Next != "" {
		t.Fatalf("a tool that is not installed has nothing to connect: %+v", claude)
	}
	if env.NextStep != "bashy install-agent --all" {
		t.Fatalf("two tools need connecting, next_step = %q", env.NextStep)
	}

	// Wire only the shell part: the old view called this "wired + check OK".
	if _, code := captureInstallAgentStdout(t, func() int { return dispatchInstallAgent([]string{"opencode"}) }); code != 0 {
		t.Fatalf("shell install exited %d", code)
	}
	oc = rowNamed(t, statusEnvelope(t, shell), "opencode")
	if !oc.Wired || oc.Connected || oc.Parts["shell"] != "wired" || oc.Parts["mcp"] != "missing" {
		t.Fatalf("shell-only opencode must be wired but not connected: %+v", oc)
	}
	var text bytes.Buffer
	printAgentStatus(&text, agentStatusRows(agentInstallers(false), shell), shell)
	for _, want := range []string{"not fully connected", "shell wired", "mcp missing", "bashy install-agent --all", "not installed"} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("text status lacks %q:\n%s", want, text.String())
		}
	}
	if strings.Contains(text.String(), "check OK") {
		t.Errorf("text status still claims check OK:\n%s", text.String())
	}
}

func TestInstallAgentAllToolsDryRunConnectCheck(t *testing.T) {
	setupAllHome(t)
	shell := fakeAllShell(t)
	onlyInstalled(t, "opencode", "muse")

	out, code := captureInstallAgentStdout(t, func() int { return dispatchInstallAgent([]string{"--all", "--dry-run"}) })
	if code != 0 {
		t.Fatalf("--all --dry-run exited %d: %s", code, out)
	}
	for _, want := range []string{"would make these changes", "  opencode\n", "  muse\n", "claude: not installed; skipped", "skill: export the bashy skill"} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run lacks %q:\n%s", want, out)
		}
	}
	if oc := rowNamed(t, statusEnvelope(t, shell), "opencode"); oc.Parts["shell"] != "missing" {
		t.Fatalf("--dry-run changed something: %+v", oc)
	}

	out, code = captureInstallAgentStdout(t, func() int { return dispatchInstallAgent([]string{"--all", "--check"}) })
	if code != 1 || !strings.Contains(out, "opencode mcp: missing") || !strings.Contains(out, "bashy install-agent --all") {
		t.Fatalf("--all --check before connecting: code=%d\n%s", code, out)
	}

	// One confirmation for the whole host; declining changes nothing.
	asked := 0
	oldConfirm := installAgentAllConfirm
	t.Cleanup(func() { installAgentAllConfirm = oldConfirm })
	installAgentAllConfirm = func() bool { asked++; return false }
	out, code = captureInstallAgentStdout(t, func() int { return dispatchInstallAgent([]string{"--all"}) })
	if code != 0 || asked != 1 || !strings.Contains(out, "nothing changed") {
		t.Fatalf("declined --all: code=%d asked=%d\n%s", code, asked, out)
	}
	installAgentAllConfirm = func() bool { asked++; return true }
	out, code = captureInstallAgentStdout(t, func() int { return dispatchInstallAgent([]string{"--all"}) })
	if code != 0 || asked != 2 {
		t.Fatalf("accepted --all: code=%d asked=%d (must ask once for the whole host)\n%s", code, asked, out)
	}

	env := statusEnvelope(t, shell)
	for _, name := range []string{"opencode", "muse"} {
		if r := rowNamed(t, env, name); !r.Connected || r.Next != "" {
			t.Errorf("%s not connected after --all: %+v", name, r)
		}
	}
	if env.NextStep != "" {
		t.Errorf("next_step after connecting = %q", env.NextStep)
	}
	out, code = captureInstallAgentStdout(t, func() int { return dispatchInstallAgent([]string{"--all", "--check"}) })
	if code != 0 {
		t.Fatalf("--all --check after connecting: code=%d\n%s", code, out)
	}
	out, code = captureInstallAgentStdout(t, func() int { return dispatchInstallAgent([]string{"--all", "--yes"}) })
	if code != 0 || !strings.Contains(out, "nothing to do") {
		t.Fatalf("second --all must be a no-op: code=%d\n%s", code, out)
	}
}

func TestInstallAgentAllToolsRefusals(t *testing.T) {
	setupAllHome(t)
	fakeAllShell(t)
	onlyInstalled(t)
	if _, code := captureInstallAgentStdout(t, func() int { return dispatchInstallAgent([]string{"--all", "--yes"}) }); code != 1 {
		t.Fatalf("no tool installed: exit %d, want 1", code)
	}
	onlyInstalled(t, "opencode")
	if _, code := captureInstallAgentStdout(t, func() int { return dispatchInstallAgent([]string{"--all", "--uninstall"}) }); code != 2 {
		t.Fatalf("--all --uninstall with no tool: exit %d, want 2", code)
	}
}

// The path an agent takes to register itself: find its own row, connect its
// own tool (after its person said yes, which --yes stands for here), confirm.
func TestInstallAgentSelfRegistrationPath(t *testing.T) {
	setupAllHome(t)
	shell := fakeAllShell(t)
	onlyInstalled(t, "opencode", "muse")
	oldDetect := installAgentDetectTool
	t.Cleanup(func() { installAgentDetectTool = oldDetect })
	installAgentDetectTool = func() (string, bool) { return "opencode", true }

	// 1. Which tool am I, and what am I missing?
	var mine *installAgentRow
	env := statusEnvelope(t, shell)
	for i, r := range env.Agents {
		if r.ThisSession {
			if mine != nil {
				t.Fatalf("two rows claim this session: %s and %s", mine.Name, r.Name)
			}
			mine = &env.Agents[i]
		}
	}
	if mine == nil || mine.Name != "opencode" || mine.Connected || mine.Next == "" {
		t.Fatalf("the session's own row must be marked and name its next step: %+v", mine)
	}
	// 2. Run that next step as printed, with the person's yes.
	args := append(strings.Fields(strings.TrimPrefix(mine.Next, "bashy install-agent ")), "--yes")
	if out, code := captureInstallAgentStdout(t, func() int { return dispatchInstallAgent(args) }); code != 0 {
		t.Fatalf("%s --yes exited %d:\n%s", mine.Next, code, out)
	}
	// 3. Confirm: my row is connected, the other tool is untouched.
	env = statusEnvelope(t, shell)
	if r := rowNamed(t, env, "opencode"); !r.Connected || !r.ThisSession || r.Next != "" {
		t.Fatalf("own tool not connected after its next step: %+v", r)
	}
	if r := rowNamed(t, env, "muse"); r.Connected || r.ThisSession {
		t.Fatalf("connecting myself must not touch another tool: %+v", r)
	}
	var text bytes.Buffer
	printAgentStatus(&text, agentStatusRows(agentInstallers(false), shell), shell)
	if !strings.Contains(text.String(), "<- this session") {
		t.Fatalf("text status does not mark this session's tool:\n%s", text.String())
	}
}

func TestInstallAgentWorkerSignIn(t *testing.T) {
	rows := []installAgentRow{{Name: "opencode"}, {Name: "codex", Installed: true}, {Name: "claude"}}
	before, err := json.Marshal(rows)
	if err != nil || bytes.Contains(before, []byte("sign_in")) {
		t.Fatalf("default rows: %s (%v)", before, err)
	}
	addWorkerSignIn(rows, []fleet.WorkerReport{{Name: "claude", State: fleet.WorkerOffline}, {Name: "codex", State: fleet.WorkerExpired}})
	for i, want := range []string{"not probed (provider-specific sign-in)", "expired", "offline"} {
		if rows[i].SignIn != want {
			t.Errorf("%s sign-in = %q, want %q", rows[i].Name, rows[i].SignIn, want)
		}
	}
}

func TestInstallAgentHooklessFallbackInStatusView(t *testing.T) {
	setupAllHome(t)
	shell := fakeAllShell(t)
	withFakeSelfExe(t)
	onlyInstalled(t, "opencode")

	// Before connecting: JSON row states fallback + limit and no pretend hook;
	// text status view writes the fallback in its next-step block.
	env := statusEnvelope(t, shell)
	oc := rowNamed(t, env, "opencode")
	if oc.Parts["hooks"] != "not supported" || oc.HookKind != "" {
		t.Fatalf("opencode must not carry a pretend hook: %+v", oc)
	}
	if !strings.Contains(oc.HookFallback, "next bashy inbox") || oc.HookLimit == "" {
		t.Fatalf("opencode row missing stated fallback/limit: %+v", oc)
	}
	var text bytes.Buffer
	printAgentStatus(&text, agentStatusRows(agentInstallers(false), shell), shell)
	for _, want := range []string{
		"connect what is missing: bashy install-agent opencode --all",
		"next step for opencode mail (no turn hook):",
		"the message is read at the tool's next bashy inbox",
	} {
		if !strings.Contains(text.String(), want) {
			t.Fatalf("unconnected status view missing %q:\n%s", want, text.String())
		}
	}

	// After connecting: next_step is empty in JSON, and text status keeps the
	// mail fallback beside "every installed tool is connected".
	if out, code := captureInstallAgentStdout(t, func() int {
		return dispatchInstallAgent([]string{"opencode", "--all", "--yes"})
	}); code != 0 {
		t.Fatalf("opencode --all --yes exited %d:\n%s", code, out)
	}
	text.Reset()
	printAgentStatus(&text, agentStatusRows(agentInstallers(false), shell), shell)
	for _, want := range []string{
		"every installed tool is connected",
		"next step for opencode mail (no turn hook):",
		"the message is read at the tool's next bashy inbox",
	} {
		if !strings.Contains(text.String(), want) {
			t.Fatalf("connected status view missing %q:\n%s", want, text.String())
		}
	}

	// When no hookless tool is installed, no fallback line clutters the status view.
	onlyInstalled(t, "agy")
	text.Reset()
	printAgentStatus(&text, agentStatusRows(agentInstallers(false), shell), shell)
	if strings.Contains(text.String(), "no turn hook") {
		t.Fatalf("hookless fallback printed when opencode is not installed:\n%s", text.String())
	}
}
