// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Command scenario is the hosted-starters end-to-end scenario (Sprint 824
// S11). It runs only inside the disposable gate container (networking off)
// that cmd/runner starts. An owner hosts the club and professional starters
// on the bashy console behind the real outpost front; a fake satellite serves
// the host grant copy. Synthetic vendor assistants act through the front:
//   - a browser-based assistant (the owner's) reads each app as data;
//   - a member's assistant from another host books, reports and shapes;
//   - a non-member and an anonymous caller are refused.
//
// The owner's decision on a booking goes through the console decisions
// bridge and the approval queue, answered by the owner.
package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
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
	mcpPorts                = map[string]string{"club": "18884", "professional": "18885"}
)

func check(ok bool, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if !ok {
		fmt.Println("FAIL -", msg)
		os.Exit(1)
	}
	fmt.Println("ok -", msg)
}

func run(args ...string) string {
	fmt.Println("+", strings.Join(args, " "))
	cmd := exec.Command(args[0], args[1:]...)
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
		for _, app := range []string{"apps", "club", "professional", "echo"} {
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
	req, _ := http.NewRequest(method, front+path, bytes.NewReader(body))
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
	raw, _ := io.ReadAll(resp.Body)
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
	req, _ := http.NewRequest("POST", front+"/app/"+app+"/mcp", bytes.NewReader(body))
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
	raw, _ := io.ReadAll(resp.Body)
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

// binding is the member's vendor agent: a Codex stub on PATH.
const binding = "codex:gpt6-sol"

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
	run("bashy", "tools", "set", "codex", "--set", "cli.binary=/tools/codex")
	cmd := exec.Command("bashy", "delegate", "--dry-run", "--json", "--agent", binding, "binding preflight")
	cmd.Env = append(os.Environ(), "BASHY_DELEGATE_CALLER=genie", "BASHY_DELEGATE_ALLOW="+binding)
	out, err := cmd.Output()
	check(err == nil && strings.Contains(string(out), "/tools/codex"), "%s resolves to the Codex stub", binding)
}

func main() {
	setup()
	src := "/bashy-src"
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

	// The owner hosts two starters on the console (app-wide data).
	for app := range mcpPorts {
		run("bashy", "--bashsharp", filepath.Join(src, "examples", app, app+".bsh"), "install")
	}
	// The console is one outpost app, "apps": the console trusts the stamps
	// outpost signs for it, so each caller reaches an app as its facet. Each
	// app's site MCP is its own mount.
	run("outpost", "apps", "add", "apps", "--url", "http://"+console, "--require-login", "--trust-cloud-identity")
	start("bashy", "app", "serve", "--port", "22749")
	ready(console)
	for app, port := range mcpPorts {
		run("outpost", "apps", "add", app, "--url", "http://"+console+"/"+app, "--require-login",
			"--trust-cloud-identity", "--mcp-port", port)
		start("bashy", "mcp", "serve", "--transport", "http", "--tools", "site", "--outpost",
			"--site-app", app, "--listen", "127.0.0.1:"+port)
		ready("127.0.0.1:" + port)
	}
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
	directStamp(secret, owner, "owner")

	// Diagnostics: where the console reads trust from, and the secrets there.
	fmt.Printf("XDG_CONFIG_HOME=%q HOME=%q\n", os.Getenv("XDG_CONFIG_HOME"), home)
	if raw, err := os.ReadFile(cfg); err == nil {
		var c struct {
			ServiceSSO map[string]string `json:"service_sso"`
		}
		_ = json.Unmarshal(raw, &c)
		var full map[string]any
		_ = json.Unmarshal(raw, &full)
		apps, _ := full["apps"].([]any)
		for _, a := range apps {
			m, _ := a.(map[string]any)
			s, _ := m["sso_secret"].(string)
			if len(s) > 6 {
				s = s[:6]
			}
			fmt.Printf("outpost app %v sso_secret=%s… enabled=%v trust=%v\n", m["name"], s, m["enabled"], m["trust_cloud_identity"])
		}
		s := c.ServiceSSO["apps"]
		if len(s) > 6 {
			s = s[:6]
		}
		fmt.Printf("service_sso.apps=%s…\n", s)
	}
	// Diagnostics: the identity headers outpost forwards, seen by an echo app.
	echoMux := http.NewServeMux()
	echoMux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		for k, v := range r.Header {
			if strings.HasPrefix(k, "X-Outpost") || strings.HasPrefix(k, "Remote-") || strings.HasPrefix(k, "X-Periscope") || k == "X-Forwarded-Prefix" {
				fmt.Fprintf(w, "%s=%s\n", k, strings.Join(v, ","))
			}
		}
	})
	go func() { _ = http.ListenAndServe("127.0.0.1:18890", echoMux) }()
	run("outpost", "apps", "add", "echo", "--url", "http://127.0.0.1:18890", "--require-login", "--trust-cloud-identity")
	for _, u := range []string{owner, member} {
		_, b := as(u, "GET", "/app/echo/", "", nil)
		fmt.Printf("echo headers for %s:\n%s", u, b)
	}
	// Diagnostics: who the console thinks each caller is.
	for _, u := range []string{owner, member} {
		as(u, "GET", "/app/apps/club/_shaping/api/me", "", nil)
	}
	// A browser-based assistant (the owner's) reads each app as data.
	code, body := as(owner, "GET", "/app/apps/club/club.json", "", nil)
	clubDoc := doc(body)
	facet, side := you(clubDoc)
	check(code == 200 && clubDoc["schema"] == "dhnt.club/v1" && facet == "owner" && side == "producer",
		"the owner's assistant reads the club as data, on the producer side (got %d %s %s)", code, facet, side)
	// The member's assistant, another vendor, from another host.
	code, body = as(member, "GET", "/app/apps/club/club.json", "", nil)
	facet, side = you(doc(body))
	check(code == 200 && facet == "member" && side == "consumer", "the member's assistant reads the club as a consumer (got %d %s %s)", code, facet, side)
	code, _ = as(outsider, "GET", "/app/apps/club/club.json", "", nil)
	check(code == 401 || code == 403, "a non-member is refused by the mount's grant gate")
	code, _ = as("", "GET", "/app/apps/club/club.json", "", nil)
	check(code == 401 || code == 403, "an anonymous caller is refused")

	// The member books a professional slot; the owner decides through the
	// decisions bridge and their approval queue.
	_, body = as(member, "GET", "/app/apps/professional/pro.json", "", nil)
	slots, _ := doc(body)["open_slots"].([]any)
	check(len(slots) > 0, "the member's assistant sees open slots")
	slot, _ := slots[len(slots)-1].(string)
	day, at, _ := strings.Cut(slot, " ")
	form := url.Values{"id": {strings.Repeat("e", 64)}, "name": {"Mia"}, "contact": {member},
		"service": {"intro-call"}, "date": {day}, "time": {at}, "max_cents": {"0"}}
	code, body = as(member, "POST", "/app/apps/professional/api/bookings", "application/x-www-form-urlencoded", []byte(form.Encode()))
	check(code/100 == 2 && doc(body)["status"] == "open", "the member booked and holds an open receipt")
	decision := ""
	for i := 0; i < 100 && decision == ""; i++ {
		out, _ := exec.Command("bashy", "approve", "list", "--json").Output()
		var list struct{ Approvals []map[string]any }
		_ = json.Unmarshal(out, &list)
		for _, a := range list.Approvals {
			need, _ := a["need"].(map[string]any)
			if k, _ := need["key"].(string); strings.HasPrefix(k, "app:professional/") {
				decision, _ = a["id"].(string)
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	check(decision != "", "the booking reached the owner's approval queue as a decision")
	run("bashy", "approve", "allow", decision, "--option", "confirm", "--reason", "owner confirms")
	confirmed := false
	for i := 0; i < 100 && !confirmed; i++ {
		_, body = as(owner, "GET", "/app/apps/professional/api/bookings", "", nil)
		confirmed = strings.Contains(string(body), `"status":"confirmed"`)
		time.Sleep(200 * time.Millisecond)
	}
	check(confirmed, "the owner's answer confirmed the booking")

	// The member reports a problem from their host: site_request. The club's
	// site.json opts in, so the report passes that gate and stops where the
	// sandbox ends: delivery to an admin needs the owner's paired hub profile
	// and circle store, which this network-off sandbox does not emulate
	// (delivery and filing: internal/agentos/mcp_site_test.go).
	res, code := mcp(member, "club", "site_request", map[string]any{"question": "RSVP page is slow", "kind": "bug", "page": "/"})
	text := fmt.Sprint(res["content"])
	check(code == 200 && !strings.Contains(text, "does not take visitor questions") && strings.Contains(text, "not taking requests right now"),
		"the member's report passed the site's opt-in and reached delivery: %s", text)

	// The member shapes the club through their assistant (stub delegate).
	_, code = mcp(outsider, "club", "shape_wish", map[string]any{"request": "Rename the club", "agent": binding})
	check(code == 401 || code == 403, "a non-member cannot shape")
	// Without shape scope a member's wish is only a request on the owner's
	// queue; the owner lets the support group shape the club.
	run("bashy", "shape", "scope", "set", "shape", "--app", "club", "--circle", "company", "--group", "support")
	res, code = mcp(member, "club", "shape_wish", map[string]any{"request": "Rename the club to Riverside Runners", "agent": binding})
	cand, _ := structured(res)["result"].(map[string]any)
	id, _ := cand["id"].(string)
	check(code == 200 && id != "" && cand["kind"] != "request", "the member's wish produced a candidate: %v", res)
	res, _ = mcp(owner, "club", "shape_approve", map[string]any{"id": id})
	approved, _ := structured(res)["result"].(map[string]any)
	if approved == nil {
		v, _ := mcp(member, "club", "shape_verify", map[string]any{"id": id})
		fmt.Printf("shape verify (diagnostic): %v\n", v)
		ev, _ := exec.Command("sh", "-c", `f=$(ls -t $(find "$HOME" -path '*evidence*' -name '*.json' 2>/dev/null) 2>/dev/null | head -1); echo "$f"; cat "$f"`).CombinedOutput()
		fmt.Printf("verifier evidence (diagnostic): %s\n", ev)
	}
	check(approved["status"] == "approved" || approved["status"] == "active", "the owner approved the member's candidate: %v", res)
	renamed := false
	for i := 0; i < 100 && !renamed; i++ {
		_, body = as(member, "GET", "/app/apps/club/club.json", "", nil)
		renamed = doc(body)["name"] == "Riverside Runners"
		time.Sleep(300 * time.Millisecond)
	}
	if !renamed {
		_, ob := as(owner, "GET", "/app/apps/club/club.json", "", nil)
		fmt.Printf("names (diagnostic): member=%v owner=%v\n", doc(body)["name"], doc(ob)["name"])
	}
	check(renamed, "the shaped club serves the new name to the member")
	fmt.Println(pass)
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

// directStamp asks the console directly, signed like outpost does with the
// console mount's secret, which facet the club then reports.
func directStamp(secret, user, kind string) {
	prefix, ts := "/app/apps", fmt.Sprint(time.Now().Unix())
	sign := func(payload string) string {
		m := hmac.New(sha256.New, []byte(secret))
		m.Write([]byte(payload))
		return hex.EncodeToString(m.Sum(nil))
	}
	req, _ := http.NewRequest("GET", "http://"+console+"/club/club.json", nil)
	req.Header.Set("X-Forwarded-Prefix", prefix)
	req.Header.Set("Remote-User", user)
	req.Header.Set("Remote-Email", user)
	req.Header.Set("X-Outpost-Identity-Ts", ts)
	req.Header.Set("X-Outpost-Identity-Sig", sign(user+"\n\n"+prefix+"\n"+ts))
	req.Header.Set("X-Outpost-Relationship", kind)
	req.Header.Set("X-Outpost-Relationship-Sig", sign("v2\n"+kind+"\n\n\n\n"+user+"\n"+prefix+"\n"+ts))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Println("direct stamp:", err)
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	f, s := you(doc(raw))
	fmt.Printf("direct stamp %s (%s) -> %d facet=%s side=%s %s\n", user, kind, resp.StatusCode, f, s, firstLine(raw))
}
