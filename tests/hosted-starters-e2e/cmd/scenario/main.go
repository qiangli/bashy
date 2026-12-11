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
	owner, member, outsider         = "o@example.invalid", "m1@example.invalid", "m2@example.invalid"
	token                           = "fixture-" + fmt.Sprint(time.Now().UnixNano())
	granted                         atomic.Bool
	home                            = os.Getenv("HOME")
	mcpPorts                        = map[string]string{}
	scenarioContext, cancelScenario = context.WithTimeout(context.Background(), 5*time.Minute)
)

func check(ok bool, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if !ok {
		panic(msg)
	}
	fmt.Println("ok -", msg)
}

func run(args ...string) string {
	fmt.Println("+", strings.Join(args, " "))
	ctx, cancel := context.WithTimeout(scenarioContext, 80*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	out, err := cmd.CombinedOutput()
	fmt.Print(string(out))
	check(err == nil, "%s succeeded", strings.Join(args, " "))
	return string(out)
}

func start(args ...string) *exec.Cmd {
	fmt.Println("+ (background)", strings.Join(args, " "))
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	check(cmd.Start() == nil, "started %s", args[0])
	return cmd
}

func ready(addr string) {
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		check(scenarioContext.Err() == nil, "scenario deadline while waiting for %s", addr)
		if c, err := net.DialTimeout("tcp", addr, 500*time.Millisecond); err == nil {
			c.Close()
			return
		}
	}
	check(false, "listener %s ready", addr)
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
			"members": []map[string]string{{"email": member, "circle": "company"}, {"email": outsider, "circle": "company"}},
			"groups":  map[string][]string{"support": {member}}, "apps": apps})
	})
	go func() { _ = http.ListenAndServe(origin, mux) }()
}

// as sends a request through the outpost front as user (empty: anonymous),
// the synthetic identity a vendor assistant's connector carries.
func as(user, method, path, ctype string, body []byte) (int, []byte) {
	req, _ := http.NewRequestWithContext(scenarioContext, method, front+path, bytes.NewReader(body))
	if user != "" {
		req.Header.Set("X-Periscope-User", user)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	parts := strings.SplitN(strings.TrimPrefix(path, "/app/"), "/", 2)
	req.Header.Set("X-Forwarded-Prefix", "/app/"+parts[0])
	resp, err := http.DefaultClient.Do(req)
	check(err == nil, "%s %s %s reached the front", user, method, path)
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
	check(err == nil, "%s %s reached the site MCP", user, tool)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	check(err == nil, "read MCP response: %v", err)
	fmt.Printf("%s mcp %s %s -> %d %s\n", user, app, tool, resp.StatusCode, firstLine(raw))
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
var bindings = map[string]string{"codex": "codex:gpt6-sol", "claude": "claude:opus5", "agy": "agy:gemini3.1"}

func setup() {
	for k, v := range map[string]string{"PATH": "/tools:/go/bin:/usr/bin:/bin", "BASHY_HOME": filepath.Join(home, ".bashy"),
		"BASHY_HINTS": "off", "GIT_TERMINAL_PROMPT": "0", "USER": "bashy", "LOGNAME": "bashy", "GOMAXPROCS": "4",
		"GOTOOLCHAIN": "local", "GOPROXY": "off", "GOWORK": "off", "GOFLAGS": "-mod=mod",
		"OUTPOST_ADMIN_ADDR": "127.0.0.1:18882", "OUTPOST_INGRESS_TRUST_LOOPBACK": "1"} {
		os.Setenv(k, v)
	}
	// A bashy install keeps its Go toolchain in the managed cache, which the
	// shape verifier hands to a candidate's checks; the base image ships
	// none and the run is offline, so the mounted toolchain (the gate's
	// go1.27.4, gotoolchain.DefaultVersion) takes that place.
	gocache := filepath.Join(os.Getenv("BASHY_BIN_CACHE"), "go", "1.27.4")
	check(os.Getenv("BASHY_BIN_CACHE") != "" && os.MkdirAll(gocache, 0o755) == nil &&
		os.Symlink("/go", filepath.Join(gocache, "go")) == nil &&
		os.WriteFile(filepath.Join(gocache, ".binmgr-tree-complete"), []byte("ok\n"), 0o644) == nil,
		"the Go toolchain is in bashy's managed cache")
	// The delegate adapter is prebuilt at the default cache path, and the
	// Codex recipe runs the stub found on PATH.
	cache := filepath.Join(home, ".cache/bashy/adapters/yoke")
	check(os.MkdirAll(cache, 0o755) == nil, "adapter cache")
	raw, err := os.ReadFile("/tools/delegate")
	check(err == nil && os.WriteFile(filepath.Join(cache, "delegate"), raw, 0o755) == nil, "delegate adapter in place")
	for dest, src := range map[string]string{"optional/jq": "/adapters/jq", "optional/sha256sum": "/adapters/sha256sum", "yoke/fetch": "/adapters/fetch"} {
		raw, err := os.ReadFile(src)
		p := filepath.Join(home, ".cache/bashy/adapters", dest)
		check(err == nil && os.MkdirAll(filepath.Dir(p), 0o755) == nil && os.WriteFile(p, raw, 0o755) == nil, "%s adapter in place", dest)
	}

	for _, vendor := range fixtures.Vendors {
		run("bashy", "tools", "set", vendor, "--set", "cli.binary=/tools/"+vendor)
	}

}

func infrastructure() {
	setup()
	cfg := filepath.Join(home, ".config/matrix/agent.json")
	check(os.MkdirAll(filepath.Dir(cfg), 0o700) == nil, "config dir")
	raw, _ := json.Marshal(map[string]any{"agent_name": "test-host", "oauth2_email": owner, "portal_url": "http://" + origin,
		"access_token": token, "token": token + "-agent", "server_addr": "127.0.0.1", "server_port": 18885 + 100,
		"remote_port": 18886 + 100, "local_addr": "127.0.0.1:18880", "apps": []any{}})
	check(os.WriteFile(cfg, raw, 0o600) == nil, "outpost config written")
	run("git", "config", "--global", "user.name", "Fixture")
	run("git", "config", "--global", "user.email", owner)

	satellite()
	start("outpost", "start")
	ready("127.0.0.1:18880")
	for i := 0; i < 150 && !granted.Load(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	check(granted.Load(), "the real outpost fetched the fake grant copy")

	// The console is one outpost app, "apps": the console trusts the stamps
	// outpost signs for it, so each caller reaches an app as its facet. Each
	// app's site MCP is its own mount.
	run("outpost", "apps", "add", "apps", "--url", "http://"+console, "--require-login", "--trust-cloud-identity")
	start("bashy", "app", "serve", "--port", "22749")
	ready(console)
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

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}
