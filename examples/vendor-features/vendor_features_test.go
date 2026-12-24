// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// The unattended path of vendor-features (Sprint 969): an agent scans a
// vendor CLI, probes a record and adds it, then runs the new command through
// every door. The vendor is a fake managed CLI in scratch stores.
package vendorfeatures

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const fakeHelp = `Usage: fakevendor [options] [command] [prompt]

Options:
  -p, --print            Print and exit
  --resume [id]          Resume a session
  --tone <word>          Unknown to bashy

Commands:
  review [options]       Review the current change
                         and more words
  ultrareview            Review in the vendor cloud
  frobnicate|frob        Something new
`

type host struct {
	t      *testing.T
	ctx    context.Context
	bin    string
	script string
	env    []string
	dir    string
	calls  string // the fake vendor logs one line per real run
}

func newHost(t *testing.T) *host {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake vendor is a POSIX shell script")
	}
	_, file, _, _ := runtime.Caller(0)
	here := filepath.Dir(file)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)
	dir := t.TempDir()
	h := &host{t: t, ctx: ctx, dir: dir, bin: os.Getenv("BASHY_E2E_BIN"),
		script: filepath.Join(here, "vendor-features.bsh"), calls: filepath.Join(dir, "calls")}
	if h.bin == "" {
		h.bin = filepath.Join(dir, "bashy")
		cmd := exec.CommandContext(ctx, "go", "build", "-buildvcs=false", "-o", h.bin, "./cmd/bashy")
		cmd.Dir = filepath.Join(here, "..", "..")
		cmd.Env = append(os.Environ(), "GOWORK=off")
		if work := filepath.Join(cmd.Dir, "..", "go.work"); exists(work) {
			cmd.Env = append(os.Environ(), "GOWORK="+work)
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build bashy: %v\n%s", err, out)
		}
	}
	h.env = append(os.Environ(), "VENDOR_FEATURES_BASHY_BIN="+h.bin, "BASHY_HINTS=off", "BASHY_COMMANDS_PATH=", "FAKE_CALLS="+h.calls,
		// No test opens a dialog on a person's screen or waits for an answer.
		"VENDOR_FEATURES_ASK_CHANNEL=rendezvous", "VENDOR_FEATURES_ASK_TIMEOUT=1s", "WEAVE_AGENT=test-agent")
	for _, k := range []string{"HOME", "BIN_CACHE", "FLEET_DIR", "TOOLS_DIR", "MODELS_DIR", "AGENTS_DIR", "SKILLS_DIR", "COMMANDS_DIR"} {
		h.env = append(h.env, "BASHY_"+k+"="+filepath.Join(dir, strings.ToLower(k)))
	}
	h.vendor("1.0.0")
	return h
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func (h *host) write(name, body string, mode os.FileMode) string {
	h.t.Helper()
	p := name
	if !filepath.IsAbs(p) {
		p = filepath.Join(h.dir, name)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), mode); err != nil {
		h.t.Fatal(err)
	}
	return p
}

// vendor declares the fake tool at a version and installs its managed binary.
func (h *host) vendor(version string) {
	h.t.Helper()
	tool := h.write("fakevendor.yaml", fmt.Sprintf(`name: fakevendor
kind: cli
cli:
  binary: fakevendor
  launch:
    exec: fakevendor -p {prompt}
  managed:
    version: %s
    license: MIT
    env: [FAKE_MANAGED=1]
    assets:
      %s/%s: {url: "https://vendor.invalid/{version}/fakevendor", sha256: %s}
`, version, runtime.GOOS, runtime.GOARCH, strings.Repeat("a", 64)), 0o644)
	if out, code := h.bashy("tool", "add", tool, "--force"); code != 0 {
		if out, code = h.bashy("tool", "set", "fakevendor", "--set", "cli.managed.version="+version); code != 0 {
			h.t.Fatalf("declare the fake tool: %s", out)
		}
	}
	bin := h.write(filepath.Join(h.dir, "bin_cache", "fakevendor", version, "fakevendor"), `#!/bin/sh
for a in "$@"; do
  if [ "$a" = --help ]; then cat <<'HELP'
`+fakeHelp+`HELP
    exit 0
  fi
done
echo run >> "$FAKE_CALLS"
case "$*" in *break*) echo "vendor is down" >&2; exit 7 ;; esac
case "$*" in *where*) echo "in $(pwd -P)"; exit 0 ;; esac
for a in "$@"; do last=$a; done
echo "3 items for: $last"
`, 0o755)
	_ = bin
}

func (h *host) exec(name string, args ...string) (string, int) {
	h.t.Helper()
	cmd := exec.CommandContext(h.ctx, name, args...)
	cmd.Env, cmd.Dir = h.env, h.dir
	out, err := cmd.CombinedOutput()
	if err != nil && cmd.ProcessState == nil {
		h.t.Fatal(err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}
func (h *host) bashy(args ...string) (string, int) { return h.exec(h.bin, args...) }
func (h *host) features(args ...string) (string, int) {
	return h.exec(h.bin, append([]string{"--bashsharp", h.script}, args...)...)
}
func (h *host) runs() int {
	b, _ := os.ReadFile(h.calls)
	return strings.Count(string(b), "run")
}

func (h *host) record(name, effects string) string {
	return h.write(name+".yaml", fmt.Sprintf(`name: %s
kind: command
synopsis: Count items with the fake vendor
tool: fakevendor
exec: [fakevendor, -p, "{args}"]
provides: [fakecount]
route: vendor
effects: [%s]
`, name, effects), 0o644)
}

func TestScanProbeAddAndRun(t *testing.T) {
	h := newHost(t)
	type feature struct {
		Name, Kind, Class string
		Registered        bool
	}
	scan := func() map[string]feature {
		out, code := h.features("scan", "fakevendor", "--json")
		var doc struct {
			Version  string
			Features []feature
		}
		if code != 0 || json.Unmarshal([]byte(out), &doc) != nil || doc.Version != "1.0.0" {
			t.Fatalf("scan (exit %d):\n%s", code, out)
		}
		got := map[string]feature{}
		for _, f := range doc.Features {
			got[f.Name] = f
		}
		return got
	}
	got := scan()
	for _, want := range []feature{
		{"review", "command", "service", false}, {"ultrareview", "command", "cloud", false},
		{"frobnicate", "command", "other", false}, {"resume", "flag", "session", false},
	} {
		if got[want.Name] != want {
			t.Errorf("scan %s = %+v, want %+v", want.Name, got[want.Name], want)
		}
	}
	if _, ok := got["tone"]; ok || len(got["and"].Name) > 0 {
		t.Errorf("scan listed an unknown flag or a wrapped line: %+v", got)
	}
	if h.runs() != 0 {
		t.Fatal("scan ran the vendor")
	}

	rec := h.record("fake-count", "read, net")
	if out, code := h.features("add", rec); code == 0 || !strings.Contains(out, "never probed") {
		t.Fatalf("an unprobed record was added (exit %d):\n%s", code, out)
	}
	out, code := h.features("probe", rec, "--expect", "^[0-9]+ items", "--", "private words")
	if code != 0 || h.runs() != 1 {
		t.Fatalf("probe (exit %d, %d runs):\n%s", code, h.runs(), out)
	}
	saved, err := os.ReadFile(filepath.Join(h.dir, "home", "vendor-features", "fake-count.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"private words", "items for"} {
		if strings.Contains(string(saved), s) || strings.Contains(out, s) {
			t.Errorf("the probe kept content %q:\n%s", s, saved)
		}
	}
	for _, s := range []string{`"outcome": "success"`, `"version": "1.0.0"`, `"at": "20`, `"duration": "`} {
		if !strings.Contains(string(saved), s) {
			t.Errorf("the probe result lacks %s:\n%s", s, saved)
		}
	}
	if out, code := h.bashy("fake-count", "x"); code == 0 {
		t.Fatalf("a probe registered the record:\n%s", out)
	}
	if out, code := h.features("add", rec); code != 0 {
		t.Fatalf("add (exit %d):\n%s", code, out)
	}

	const want = "3 items for: hello there"
	if out, code := h.bashy("-c", "fake-count hello there"); code != 0 || !strings.Contains(out, want) {
		t.Fatalf("shell (exit %d):\n%s", code, out)
	}
	if out, code := h.bashy("providers", "select", "fakecount", "--json"); code != 0 || !strings.Contains(out, `"fake-count"`) {
		t.Fatalf("providers (exit %d):\n%s", code, out)
	}
	if out := h.mcp("fake-count", "hello there"); !strings.Contains(out, want) {
		t.Fatalf("mcp serve:\n%s", out)
	}
}

func TestFailedProbeRefusesTheAdd(t *testing.T) {
	h := newHost(t)
	rec := h.record("fake-count", "read, net")
	refused := func(why string) {
		t.Helper()
		if out, code := h.features("add", rec); code == 0 || !strings.Contains(out, why) || !strings.Contains(out, "bashy vendor-features probe") {
			t.Fatalf("add (exit %d), want a refusal with %q and the fix:\n%s", code, why, out)
		}
	}
	if out, code := h.features("probe", rec, "--", "break"); code != 1 || !strings.Contains(out, "failed its probe") {
		t.Fatalf("failing vendor (exit %d):\n%s", code, out)
	}
	refused("failed its last probe")
	if out, code := h.features("probe", rec, "--expect", "nothing like this", "--", "x"); code != 1 || !strings.Contains(out, "unexpected") {
		t.Fatalf("unexpected answer (exit %d):\n%s", code, out)
	}
	refused("failed its last probe")

	if out, code := h.features("probe", rec, "--", "x"); code != 0 {
		t.Fatalf("probe (exit %d):\n%s", code, out)
	}
	h.record("fake-count", "read")
	refused("changed since its probe")
	h.record("fake-count", "read, net")
	h.vendor("1.1.0")
	refused("1.1.0 is in use now")
	if out, code := h.bashy("commands", "show", "fake-count"); code == 0 {
		t.Fatalf("a refused record is registered:\n%s", out)
	}
}

// A record that commands add would refuse never reaches the vendor, and spend
// needs a person's yes, which --yes carries.
func TestProbeGuards(t *testing.T) {
	h := newHost(t)
	bad := h.write("bad.yaml", strings.Replace(mustRead(t, h.record("fake-bad", "read")), `[fakevendor, -p, "{args}"]`, `[/bin/sh, -p, "{args}"]`, 1), 0o644)
	if out, code := h.features("probe", bad, "--", "x"); code == 0 || !strings.Contains(out, "exec.0") {
		t.Fatalf("bad record (exit %d):\n%s", code, out)
	}
	spend := h.record("fake-spend", "net, spend")
	if out, code := h.features("probe", spend, "--", "x"); code != 3 || !strings.Contains(out, "--yes") {
		t.Fatalf("spend without a yes (exit %d):\n%s", code, out)
	}
	out, _ := h.features("probe", spend, "--", "make one thing")
	for _, want := range []string{"test-agent on this computer asks", `"fake-spend"`, "spend money or credits on your fakevendor account", `"make one thing"`, "Type yes"} {
		if !strings.Contains(out, want) {
			t.Errorf("the question lacks %q:\n%s", want, out)
		}
	}
	// write with remote changes data in the person's vendor account.
	account := h.record("fake-account", "write, net, remote")
	if out, code := h.features("probe", account, "--", "x"); code != 3 || !strings.Contains(out, "change data in your fakevendor account") || !strings.Contains(out, "no cost beyond") || h.runs() != 0 {
		t.Fatalf("write+remote without a yes (exit %d, %d runs):\n%s", code, h.runs(), out)
	}
	for _, args := range [][]string{{"--help"}, {"-h"}, {"probe", spend, "--yes", "--help"}, {"add", spend, "-h"}, {"scan", "fakevendor", "--help"}} {
		if out, code := h.features(args...); code != 0 || !strings.HasPrefix(out, "Usage:") {
			t.Fatalf("%q (exit %d):\n%s", args, code, out)
		}
	}
	if n := h.runs(); n != 0 {
		t.Fatalf("the vendor ran %d times", n)
	}
	if out, code := h.features("probe", spend, "--yes", "--", "x"); code != 0 || h.runs() != 1 {
		t.Fatalf("spend with a yes (exit %d):\n%s", code, out)
	}
	if out, code := h.features("probe", account, "--yes", "--", "x"); code != 0 || h.runs() != 2 {
		t.Fatalf("write+remote with a yes (exit %d):\n%s", code, out)
	}
	if out, code := h.features("probe", h.record("fake-local", "write, net"), "--", "x"); code != 0 || h.runs() != 3 {
		t.Fatalf("a local write alone (exit %d):\n%s", code, out)
	}
}

// A review reads the caller's change, so its door runs the vendor in the
// caller's folder; every other role keeps its own empty output folder.
func TestReviewDoorRunsInTheCallersFolder(t *testing.T) {
	h := newHost(t)
	door := filepath.Join(filepath.Dir(h.script), "..", "service-door", "service-door.bsh")
	h.env = append(h.env, "BASHY_SVC_BASHY_BIN="+h.bin)
	here, err := filepath.EvalSymlinks(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		role string
		same bool
	}{{"review", true}, {"calendar.read", false}} {
		rec := h.record("fake-review", "read, net")
		h.write(rec, strings.Replace(mustRead(t, rec), "fakecount", tc.role, 1), 0o644)
		if out, code := h.bashy("commands", "add", rec, "--force"); code != 0 {
			t.Fatalf("add: %s", out)
		}
		out, code := h.bashy("--bashsharp", door, tc.role, "--provider", "fake-review", "where")
		if code != 0 || strings.Contains(out, "in "+here+"\"") != tc.same {
			t.Errorf("%s ran in the caller's folder = %v, want %v (exit %d)\n%s", tc.role, !tc.same, tc.same, code, out)
		}
	}
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// mcp calls one tool over `bashy mcp serve` on stdio and returns the reply.
func (h *host) mcp(tool, text string) string {
	h.t.Helper()
	cmd := exec.CommandContext(h.ctx, h.bin, "mcp", "serve", "--transport", "stdio", "--tools", tool)
	cmd.Env, cmd.Dir = h.env, h.dir
	in, err := cmd.StdinPipe()
	if err != nil {
		h.t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		h.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		h.t.Fatal(err)
	}
	defer func() { in.Close(); _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	args, _ := json.Marshal(map[string]any{"name": tool, "arguments": map[string]any{"args": []string{text}}})
	fmt.Fprintln(in, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"fixture","version":"1"}}}`)
	r := bufio.NewReader(out)
	reply := func(id string) string {
		for {
			line, err := r.ReadString('\n')
			if strings.Contains(line, `"id":`+id) {
				return line
			}
			if err != nil {
				if err != io.EOF {
					h.t.Fatal(err)
				}
				h.t.Fatalf("mcp serve ended before reply %s", id)
			}
		}
	}
	reply("1")
	fmt.Fprintln(in, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	fmt.Fprintf(in, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":%s}`+"\n", args)
	return reply("2")
}
