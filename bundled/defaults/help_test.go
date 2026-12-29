package bashydefaults

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// An agent explores a command with --help, so --help must never act. Every
// command the defaults register prints usage, exits 0 and calls nothing: no
// vendor CLI, no network, no screen.
func TestEveryDefaultVerbHelpPrintsUsageAndCallsNothing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the recording stubs are sh scripts")
	}
	root := moduleRoot(t)
	bin := bashyBin(t)
	source, err := os.ReadFile(filepath.Join(root, "bundled", "defaults", "bashy-defaults.bsh"))
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(string(source), "DEFAULT_COMMANDS=\"")
	body, _, _ = strings.Cut(body, "\"\n")

	only := os.Getenv("DEFAULTS_HELP_ONLY") // one verb, to see it fail safely
	seen := 0
	for _, line := range strings.Split(body, "\n") {
		f := append(strings.Split(strings.TrimPrefix(line, "+"), "|"), "", "") // the role column is optional
		if len(f) < 4 || f[0] == "" || (only != "" && f[0] != only) {
			continue
		}
		seen++
		t.Run(f[0], func(t *testing.T) {
			t.Parallel()
			checkVerbHelp(t, bin, f[0], filepath.Join(root, f[1]), f[3])
		})
	}
	if seen == 0 {
		t.Fatal("no default command was read")
	}
}

// checkVerbHelp registers one verb in its own home, where every program and
// proxy it could call records the call.
func checkVerbHelp(t *testing.T, bin, name, script, role string) {
	home := t.TempDir()
	stubs, calls := filepath.Join(home, "stubs"), filepath.Join(home, "calls")
	if err := os.MkdirAll(stubs, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"curl", "wget", "ssh", "scp", "git", "gh", "claude", "codex", "agy", "gemini", "muse", "opencode", "ollama", "docker", "podman", "ffmpeg", "say", "open", "xdg-open", "osascript"} {
		stub := "#!/bin/sh\necho \"" + tool + " $*\" >> '" + calls + "'\nexit 1\n"
		if err := os.WriteFile(filepath.Join(stubs, tool), []byte(stub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	var requests []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.Method+" "+r.Host)
		mu.Unlock()
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()
	env := []string{
		"HOME=" + home, "TMPDIR=" + home, "BASHY_HOME=" + filepath.Join(home, ".bashy"),
		"BASHY_COMMANDS_DIR=" + filepath.Join(home, "commands"), "BASHY_FLEET_DIR=" + filepath.Join(home, "fleet"),
		"BASHY_TOOLS_DIR=" + filepath.Join(home, "fleet", "tools"), "BASHY_TOOLS_PATH=", "BASHY_FLEET_SEEDS=off", "BASHY_HINTS=off",
		"PATH=" + stubs + ":/usr/bin:/bin",
		"HTTP_PROXY=" + proxy.URL, "HTTPS_PROXY=" + proxy.URL, "http_proxy=" + proxy.URL, "https_proxy=" + proxy.URL, "NO_PROXY=", "no_proxy=",
	}
	run := func(args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Env, cmd.Dir, cmd.WaitDelay = env, home, time.Second
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	add := []string{"commands", "add", name, "--set", "exec.0=bashy", "--set", "exec.1=--bashsharp", "--set", "exec.2=" + script}
	if role != "" {
		add = append(add, "--set", "exec.3="+role)
	}
	if out, err := run(add...); err != nil {
		t.Fatalf("register: %v\n%s", err, out)
	}
	_ = os.Remove(calls)
	for _, args := range [][]string{{name, "--help"}, {name, "-h"}, {"-c", name + " --help"}} {
		out, err := run(args...)
		if err != nil || !strings.Contains(strings.ToLower(out), "usage") {
			t.Errorf("bashy %s: %v, want usage and exit 0; got:\n%.600s", strings.Join(args, " "), err, out)
		}
	}
	if data, err := os.ReadFile(calls); err == nil {
		t.Errorf("help called:\n%s", data)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requests) > 0 {
		t.Errorf("help reached the network: %q", requests)
	}
}

// A door verb without a synopsis reaches an assistant as a tool with no
// description.
func TestEveryDoorVerbHasASynopsis(t *testing.T) {
	source, err := os.ReadFile(filepath.Join(moduleRoot(t), "bundled", "defaults", "bashy-defaults.bsh"))
	if err != nil {
		t.Fatal(err)
	}
	verbs := map[string]bool{}
	for _, line := range strings.Split(string(source), "\n") {
		f := strings.Split(line, "|")
		if len(f) < 4 || f[1] != "examples/service-door/service-door.bsh" {
			continue
		}
		verbs[f[0]] = true
		if len(f) != 9 || f[8] == "" {
			t.Errorf("%s has no synopsis (the ninth column)", f[0])
		}
	}
	for _, name := range []string{"calendar", "review"} {
		if !verbs[name] {
			t.Errorf("no door row for %s", name)
		}
	}
}
