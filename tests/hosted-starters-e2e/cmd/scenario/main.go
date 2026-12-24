// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Command scenario runs the six shipped starters through named lifecycle
// rows inside cmd/runner's offline container. The real console and outpost
// serve fake accounts; codex, claude and agy are deterministic vendor stubs.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/qiangli/bashy/tests/hosted-starters-e2e/internal/fixtures"
)

const (
	front   = "http://127.0.0.1:18880"
	origin  = "127.0.0.1:18881"
	console = "127.0.0.1:22749"
	pass    = "PASS hosted starters across vendors"
)

var (
	owner, member, outsider = "o@example.invalid", "m1@example.invalid", "m2@example.invalid"
	token                   = "fixture-" + fmt.Sprint(time.Now().UnixNano())
	granted                 atomic.Bool
	home                    = os.Getenv("HOME")
	mcpPorts                = map[string]string{}
	scenarioContext         context.Context
	ownerConsole            *exec.Cmd
)

const teamMember = "m3@example.invalid"

func check(ok bool, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if !ok {
		panic("expected " + msg + "; received assertion=false")
	}
	fmt.Println("ok -", msg)
}

func run(args ...string) string {
	return runContext(scenarioContext, args...)
}

func runContext(parent context.Context, args ...string) string {
	return runObserved(parent, nil, args...)
}

func runObserved(parent context.Context, observe func(output string, exitCode int), args ...string) string {
	defer logDuration("command " + strings.Join(args, " "))()
	fmt.Println("+", strings.Join(args, " "))
	ctx, cancel := context.WithTimeout(parent, 80*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if observe != nil {
		observe(string(out), cmd.ProcessState.ExitCode())
	}
	fmt.Print(string(out))
	if err != nil {
		panic(fmt.Sprintf("%s failed: %v (context: %v); output: %s", strings.Join(args, " "), err, ctx.Err(), strings.TrimSpace(string(out))))
	}
	fmt.Println("ok -", strings.Join(args, " "), "succeeded")
	return string(out)
}

func start(args ...string) *exec.Cmd {
	defer logDuration("start " + strings.Join(args, " "))()
	fmt.Println("+ (background)", strings.Join(args, " "))
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	err := cmd.Start()
	check(err == nil, "start %s: %v", strings.Join(args, " "), err)
	return cmd
}

// waitFor reports success only after a probe succeeds within both deadlines.
// The probe receives the local deadline too, so a slow HTTP call cannot turn
// a fifteen-second poll into an eighty-second wait.
func waitFor(parent context.Context, timeout time.Duration, what string, probe func(context.Context) error) error {
	defer logDuration("wait " + what)()
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	var last error
	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("waiting for %s: %w; last probe: %v", what, err, last)
		}
		if failure := attempt(func() { last = probe(ctx) }); failure != "" {
			last = fmt.Errorf("%s", failure)
		}
		if last == nil && ctx.Err() == nil {
			fmt.Println("ok -", what)
			return nil
		}
		var refusal *httpRefusal
		if errors.As(last, &refusal) {
			return fmt.Errorf("waiting for %s: %w", what, last)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for %s: %w; last probe: %v", what, ctx.Err(), last)
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func ready(addr string) {
	err := waitFor(scenarioContext, 60*time.Second, "listener "+addr+" ready", func(ctx context.Context) error {
		c, err := (&net.Dialer{Timeout: 500 * time.Millisecond}).DialContext(ctx, "tcp", addr)
		if err == nil {
			c.Close()
		}
		return err
	})
	if err != nil {
		panic(err)
	}
}

// satellite is the fake hosted plane: the host's grant copy only.
func satellite() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/hosts/self/grants", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		granted.Store(true)
		apps := map[string]any{}
		for _, app := range append([]string{"apps"}, appNames()...) {
			apps[app] = []map[string]any{{"groups": []string{"support"}}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"host": "test-host", "owner": owner, "revision": 1,
			"members": []map[string]string{{"email": member, "circle": "company"}, {"email": outsider, "circle": "company"}, {"email": teamMember, "circle": "company"}},
			"groups":  map[string][]string{"support": {member, teamMember}}, "apps": apps})
	})
	go func() { _ = http.ListenAndServe(origin, mux) }()
}

// as sends a request through the outpost front as user (empty: anonymous),
// the synthetic identity a vendor assistant's connector carries.
func as(user, method, path, ctype string, body []byte) (int, []byte) {
	return asContext(scenarioContext, user, method, path, ctype, body)
}

func asContext(ctx context.Context, user, method, path, ctype string, body []byte) (int, []byte) {
	defer logDuration(method + " " + path)()
	req, _ := http.NewRequestWithContext(ctx, method, front+path, bytes.NewReader(body))
	if user != "" {
		req.Header.Set("X-Periscope-User", user)
	}
	if strings.HasSuffix(strings.SplitN(path, "?", 2)[0], ".json") {
		req.Header.Set("Accept", "application/json")
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	parts := strings.SplitN(strings.TrimPrefix(path, "/app/"), "/", 2)
	req.Header.Set("X-Forwarded-Prefix", "/app/"+parts[0])
	resp, err := http.DefaultClient.Do(req)
	check(err == nil, "%s %s %s front request: %v", user, method, path, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	check(err == nil, "read front response: %v", err)
	fmt.Printf("%s %s %s -> %d %s\n", user, method, path, resp.StatusCode, firstLine(raw))
	return resp.StatusCode, raw
}

func firstLine(b []byte) string {
	s, _, _ := strings.Cut(string(b), "\n")
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

// mcp calls a site MCP tool on app as user and returns the result.
func mcp(user, app, tool string, args map[string]any) (map[string]any, int) {
	defer logDuration("MCP " + app + "/" + tool)()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": tool, "arguments": args}})
	req, _ := http.NewRequestWithContext(scenarioContext, "POST", front+"/app/"+app+"/mcp", bytes.NewReader(body))
	if user != "" {
		req.Header.Set("X-Periscope-User", user)
	}
	req.Header.Set("X-Forwarded-Prefix", "/app/"+app)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	resp, err := http.DefaultClient.Do(req)
	check(err == nil, "%s %s site MCP request: %v", user, tool, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	check(err == nil, "read MCP response: %v", err)
	fmt.Printf("%s mcp %s %s -> %d %s\n", user, app, tool, resp.StatusCode, firstLine(raw))
	if tool == "shape_verify" || tool == "shape_show" {
		fmt.Printf("RAW MCP %s/%s HTTP %d: %s\n", app, tool, resp.StatusCode, raw)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode
	}
	text := string(raw)
	for _, line := range strings.Split(text, "\n") {
		if d, ok := strings.CutPrefix(line, "data: "); ok {
			text = d
		}
	}
	var reply struct{ Result map[string]any }
	_ = json.Unmarshal([]byte(text), &reply)
	return reply.Result, resp.StatusCode
}

func structured(r map[string]any) map[string]any {
	m, _ := r["structuredContent"].(map[string]any)
	return m
}

func doc(raw []byte) map[string]any {
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}

func you(m map[string]any) (facet, side string) {
	y, _ := m["you"].(map[string]any)
	facet, _ = y["facet"].(string)
	side, _ = y["perspective"].(string)
	return
}

// Bindings use real delegate recipes with only their executable replaced.
var bindingFailures = map[string]string{}

var bindings = map[string]string{"codex": "codex:gpt6-sol", "claude": "claude:opus5", "agy": "agy:gemini3.8-flash"}

func setup() {
	for k, v := range map[string]string{"PATH": "/tools:/go/bin:/usr/bin:/bin:/opt/bashy/bin", "BASHY_HOME": filepath.Join(home, ".bashy"),
		"BASHY_HINTS": "off", "GIT_TERMINAL_PROMPT": "0", "USER": "bashy", "LOGNAME": "bashy", "GOMAXPROCS": "4",
		"GOTOOLCHAIN": "local", "GOPROXY": "off", "GOWORK": "off", "GOFLAGS": "-mod=mod",
		"OUTPOST_ADMIN_ADDR": "127.0.0.1:18882", "OUTPOST_INGRESS_TRUST_LOOPBACK": "1"} {
		os.Setenv(k, v)
	}
	// A bashy install keeps its Go toolchain in the managed cache; the base
	// image ships none and the run is offline, so the mounted toolchain (the
	// gate's go1.27.5, gotoolchain.DefaultVersion) takes that place. The cache
	// is where an installed host has it by default (<home>/.cache/bashy/bin)
	// AND at $BASHY_BIN_CACHE when the image names one: the console starts
	// shaped servers with a scrubbed environment that carries neither
	// BASHY_BIN_CACHE nor the image's XDG settings, so those servers (the
	// today server runs `bashy today --json`, whose engine has a Go fence)
	// find the toolchain only at the default location, as on a real install.
	caches := []string{filepath.Join(home, ".cache", "bashy", "bin")}
	if custom := os.Getenv("BASHY_BIN_CACHE"); custom != "" {
		caches = append(caches, custom)
	}
	for _, cache := range caches {
		gocache := filepath.Join(cache, "go", "1.27.5")
		linkErr := os.MkdirAll(gocache, 0o755)
		if linkErr == nil {
			if linkErr = os.Symlink("/go", filepath.Join(gocache, "go")); os.IsExist(linkErr) {
				linkErr = nil
			}
		}
		check(linkErr == nil &&
			os.WriteFile(filepath.Join(gocache, ".binmgr-tree-complete"), []byte("ok\n"), 0o644) == nil,
			"the Go toolchain is in bashy's managed cache %s", cache)
	}
	// A stream recorder at the delegate cache path executes /tools/delegate
	// unchanged. The vendor recipes point to the mounted fixture binaries.
	cache := filepath.Join(home, ".cache/bashy/adapters/yoke")
	check(os.MkdirAll(cache, 0o755) == nil, "adapter cache")
	raw, err := os.ReadFile("/tools/codex")
	check(err == nil && os.WriteFile(filepath.Join(cache, "delegate"), raw, 0o755) == nil, "delegate adapter in place")
	for name, namespace := range fixtures.Adapters {
		raw, err := os.ReadFile("/adapters/" + name)
		p := filepath.Join(home, ".cache/bashy/adapters", namespace, name)
		check(err == nil && os.MkdirAll(filepath.Dir(p), 0755) == nil && os.WriteFile(p, raw, 0755) == nil, "%s adapter in place", name)
	}

	for _, vendor := range fixtures.Vendors {
		run("bashy", "tools", "set", vendor, "--set", "cli.binary=/tools/"+vendor)
		bindingFailures[vendor] = attempt(func() {
			defer logDuration("binding probes " + vendor)()
			for _, dry := range []bool{true, false} {
				args := []string{"delegate", "--json", "--agent", bindings[vendor], "--timeout", "10s"}
				if dry {
					args = append(args, "--dry-run")
				}
				args = append(args, "HSE_PROBE "+vendor)
				ctx, cancel := context.WithTimeout(scenarioContext, 15*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, "bashy", args...)
				cmd.WaitDelay = time.Second
				cmd.Env = append(os.Environ(), "BASHY_DELEGATE_CALLER=genie", "BASHY_DELEGATE_ALLOW="+bindings[vendor])
				before, _ := os.ReadFile(fixtures.Diagnostics)
				out, err := cmd.CombinedOutput()
				after, _ := os.ReadFile(fixtures.Diagnostics)
				if len(after) > len(before) {
					out = append(out, after[len(before):]...)
				}
				fmt.Printf("BINDING %s dry=%t: %s\n", bindings[vendor], dry, out)
				expected := "HSE_READY " + vendor
				if dry {
					expected = "/tools/" + vendor
				}
				if err != nil || !strings.Contains(string(out), expected) {
					panic(fmt.Sprintf("expected %s delegate probe %q; received %v: %s", bindings[vendor], expected, err, out))
				}
			}
		})
	}

}

func infrastructure() {
	setup()
	defaults()
	cfg := filepath.Join(home, ".config/matrix/agent.json")
	check(os.MkdirAll(filepath.Dir(cfg), 0o700) == nil, "config dir")
	raw, _ := json.Marshal(map[string]any{"agent_name": "test-host", "oauth2_email": owner, "portal_url": "http://" + origin,
		"access_token": token, "token": token + "-agent", "server_addr": "127.0.0.1", "server_port": 18885 + 100,
		"remote_port": 18886 + 100, "local_addr": "127.0.0.1:18880", "apps": []any{}})
	check(os.WriteFile(cfg, raw, 0o600) == nil, "outpost config written")
	run("git", "config", "--global", "user.name", "Fixture")
	run("git", "config", "--global", "user.email", owner)

	satellite()
	ready(origin)
	start("outpost", "start")
	ready("127.0.0.1:18880")
	ready("127.0.0.1:18882")
	if err := waitFor(scenarioContext, 15*time.Second, "outpost fetched the fake grant copy", func(context.Context) error {
		if !granted.Load() {
			return fmt.Errorf("fake satellite has not received a grant request")
		}
		return nil
	}); err != nil {
		panic(err)
	}

	// Match the original setup order: install before starting the console.
	// Keep each install's failure on its own start row, not on every starter.
	for _, s := range fixtures.Starters {
		installFailures[s.Name] = attempt(func() { starterCommand(s.Name, "install") })
	}

	// The console is one outpost app, "apps": the console trusts the stamps
	// outpost signs for it, so each caller reaches an app as its facet. Each
	// app's site MCP is its own mount.
	startOwnerConsole()
	// Register after console startup, then read the persisted mount immediately.
	// A listening console alone is not proof that outpost knows the apps mount.
	run("outpost", "apps", "add", "apps", "--url", "http://"+console, "--require-login", "--trust-cloud-identity")
	// The console reads the secret outpost signs its mount with from
	// service_sso, as when the console is installed as the outpost service.
	secret := strings.TrimSpace(lastLine(run("outpost", "apps", "secret", "apps")))
	var conf map[string]any
	raw, _ = os.ReadFile(cfg)
	check(json.Unmarshal(raw, &conf) == nil && secret != "", "outpost config and the console mount's secret read")
	conf["service_sso"] = map[string]string{"apps": secret}
	raw, _ = json.Marshal(conf)
	check(os.WriteFile(cfg, raw, 0o600) == nil, "the console's mount secret recorded as service_sso")
	after, _ := os.ReadFile(cfg)
	check(strings.Contains(string(after), "service_sso"), "service_sso survives in the outpost config")

}

func startOwnerConsole() {
	ownerConsole = start("bashy", "app", "serve", "--port", "22749")
	ready(console)
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

// Exercise the binary's offline defaults bootstrap in the fresh home. Neither
// seed a source fetch nor use /bashy-src to run the defaults script.
func defaults() {
	rowStarted = time.Now()
	defaultsAttempted = true
	var summary string
	defaultsFailure = attempt(func() {
		output := run("bashy", "bashy-defaults", "apply")
		for _, line := range strings.Split(output, "\n") {
			if strings.Contains(line, " registered, ") && strings.Contains(line, " skipped") {
				summary = strings.TrimSpace(line)
			}
		}
		for _, s := range fixtures.Starters {
			run("bashy", "commands", "show", s.Name)
		}
	})
	if defaultsFailure != "" {
		detail := "binary-only first-install defaults unavailable offline: " + defaultsFailure
		if summary != "" {
			detail += "; " + summary
		}
		record("all", "defaults", "FAIL", detail)
	} else {
		record("all", "defaults", "PASS", "binary-only offline defaults applied; six commands registered; "+summary)
	}
}

func starterCommand(name string, args ...string) string {
	return run(append([]string{"bashy"}, starterArgs(name, args...)...)...)
}

func starterArgs(name string, args ...string) []string {
	argv := []string{name}
	if defaultsFailure != "" {
		argv = []string{"--bashsharp", "/bashy-src/examples/" + name + "/" + name + ".bsh"}
	}
	return append(argv, args...)
}

// Timings are deferred so failures retain their elapsed time too.
func logDuration(step string) func() {
	started := time.Now()
	return func() { fmt.Printf("TIMING dur=%.3fs step=%s\n", time.Since(started).Seconds(), step) }
}

// Direct loopback without cloud/forwarding headers is the console's local
// operator session, selecting the same OS-owner line as owner site MCP.
func localOwnerGet(address string) (int, []byte) {
	defer logDuration("GET " + address)()
	req, err := http.NewRequestWithContext(scenarioContext, "GET", address, nil)
	check(err == nil, "local preview request: %v", err)
	req.Header.Set("Origin", "http://"+console)
	client := *http.DefaultClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	check(err == nil, "local preview GET %s: %v", address, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	check(err == nil, "local preview response: %v", err)
	return resp.StatusCode, body
}

type httpRefusal struct {
	code int
	body string
}

func (e *httpRefusal) Error() string { return fmt.Sprintf("HTTP %d: %s", e.code, e.body) }
func probeError(code int, body []byte) error {
	if code >= 400 && code < 500 {
		return &httpRefusal{code, firstLine(body)}
	}
	return fmt.Errorf("HTTP %d: %s", code, firstLine(body))
}
