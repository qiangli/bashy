// Tests for the bashy-shapeware package (Sprint 767 V5): the skill, the
// plugin manifest and the connect script.
//
// The artifact tests restate the rules of the published formats the files
// claim: the Agent Skills specification (agentskills.io/specification), the
// plugin manifest schema the manifest names in "$schema", and the discovery
// index 0.2.0 entry shape. The script tests run connect.bsh under the bashy
// on PATH (or BASHY_BIN) against a loopback fake of the gateway's public wire
// contract; they skip when bashy or curl is missing.
package vendorgateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
)

const skillPath = "plugin/skills/bashy-shapeware/SKILL.md"

var shapeTools = []string{"shape_list", "shape_show", "shape_diff", "shape_wish", "shape_verify", "shape_preview", "shape_approve", "shape_undo"}

func readFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.FromSlash(rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// frontmatter returns the top-level scalar fields, the metadata map and the
// body. The skill's frontmatter is plain "key: value" lines plus one
// two-space-indented metadata map, which is all this reads; anything else in
// the block fails the test rather than being skipped.
func frontmatter(t *testing.T, doc string) (fields, metadata map[string]string, body string) {
	t.Helper()
	rest, ok := strings.CutPrefix(doc, "---\n")
	if !ok {
		t.Fatal("SKILL.md must start with a YAML frontmatter block")
	}
	block, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		t.Fatal("SKILL.md frontmatter is not closed")
	}
	fields, metadata = map[string]string{}, map[string]string{}
	inMetadata := false
	for _, line := range strings.Split(block, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			t.Fatalf("frontmatter line is not key: value: %q", line)
		}
		value = strings.Trim(strings.TrimSpace(value), `"`)
		switch {
		case strings.HasPrefix(line, "  "):
			if !inMetadata {
				t.Fatalf("indented line outside metadata: %q", line)
			}
			metadata[key] = value
		case key == "metadata" && value == "":
			inMetadata = true
		default:
			inMetadata = false
			fields[key] = value
		}
	}
	return fields, metadata, body
}

func TestSkillFollowsTheAgentSkillsSpecification(t *testing.T) {
	fields, metadata, body := frontmatter(t, readFile(t, skillPath))

	allowed := map[string]bool{"name": true, "description": true, "license": true, "compatibility": true, "allowed-tools": true}
	for key := range fields {
		if !allowed[key] {
			t.Errorf("frontmatter field %q is not in the specification", key)
		}
	}
	name := fields["name"]
	if !regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`).MatchString(name) || len(name) > 64 {
		t.Errorf("name %q: want 1-64 lowercase letters, digits and single hyphens", name)
	}
	if dir := filepath.Base(filepath.Dir(filepath.FromSlash(skillPath))); name != dir {
		t.Errorf("name %q must match its parent directory %q", name, dir)
	}
	if n := len(fields["description"]); n == 0 || n > 1024 {
		t.Errorf("description is %d characters, want 1-1024", n)
	}
	if !strings.Contains(fields["description"], "Use when") {
		t.Error("description must say when to use the skill")
	}
	if n := len(fields["compatibility"]); n == 0 || n > 500 {
		t.Errorf("compatibility is %d characters, want 1-500", n)
	}
	if len(metadata) == 0 {
		t.Error("metadata must be a map of string keys to string values")
	}
	if lines := strings.Count(body, "\n"); lines > 500 {
		t.Errorf("body is %d lines; the specification recommends under 500", lines)
	}

	// What the story asks the skill to teach.
	for _, want := range append([]string{"## What shaping is", "wish", "verify", "preview", "approve", "undo", "/mcp", "approval_id", "digest"}, shapeTools...) {
		if !strings.Contains(body, want) {
			t.Errorf("skill body does not mention %q", want)
		}
	}
}

func TestPluginManifestFollowsItsSchema(t *testing.T) {
	raw := readFile(t, "plugin/.claude-plugin/plugin.json")
	var m struct {
		Schema     string                `json:"$schema"`
		Name       string                `json:"name"`
		Version    string                `json:"version"`
		Desc       string                `json:"description"`
		Author     struct{ Name string } `json:"author"`
		Homepage   string                `json:"homepage"`
		MCPServers map[string]struct {
			Type string `json:"type"`
			URL  string `json:"url"`
		} `json:"mcpServers"`
		UserConfig map[string]map[string]any `json:"userConfig"`
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	if err := dec.Decode(&m); err != nil {
		t.Fatalf("plugin.json: %v", err)
	}
	if m.Schema != "https://json.schemastore.org/claude-code-plugin-manifest.json" {
		t.Errorf("$schema = %q", m.Schema)
	}
	if m.Name != "bashy-shapeware" {
		t.Errorf("name = %q", m.Name)
	}
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(m.Version) {
		t.Errorf("version %q is not a semantic version", m.Version)
	}
	if m.Desc == "" || m.Author.Name == "" || !strings.HasPrefix(m.Homepage, "https://") {
		t.Error("description, author.name and an https homepage are expected")
	}
	server, ok := m.MCPServers["bashy-gateway"]
	if !ok || len(m.MCPServers) != 1 {
		t.Fatalf("mcpServers must declare exactly bashy-gateway: %v", m.MCPServers)
	}
	// The schema's remote server form: type http with a url.
	if server.Type != "http" || server.URL != "https://ai.dhnt.io/mcp/shape" {
		t.Errorf("bashy-gateway = %+v, want the public gateway MCP URL", server)
	}
	// Every ${user_config.KEY} must be declared, with the fields the schema requires.
	for _, ref := range regexp.MustCompile(`\$\{user_config\.([A-Za-z_]\w*)\}`).FindAllStringSubmatch(raw, -1) {
		opt, ok := m.UserConfig[ref[1]]
		if !ok {
			t.Errorf("userConfig does not declare %s", ref[1])
			continue
		}
		for _, key := range []string{"type", "title", "description"} {
			if s, _ := opt[key].(string); s == "" {
				t.Errorf("userConfig.%s.%s is required by the schema", ref[1], key)
			}
		}
		if opt["type"] != "string" || opt["required"] != true {
			t.Errorf("userConfig.%s must be a required string", ref[1])
		}
	}
	// The plugin's skills are found in the default skills/ directory.
	if _, err := os.Stat(filepath.FromSlash(skillPath)); err != nil {
		t.Error(err)
	}

}

// ------------------------------------------------------------ the script ---

func bashy(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("connect.bsh is exercised on POSIX hosts")
	}
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl is not on PATH")
	}
	if bin := os.Getenv("BASHY_BIN"); bin != "" {
		return bin
	}
	bin, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy is not on PATH and BASHY_BIN is not set")
	}
	return bin
}

// connect runs the script with a clean token environment.
func connect(t *testing.T, env []string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(bashy(t), append([]string{"--bashsharp", "connect.bsh"}, args...)...)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "BASHY_GATEWAY_TOKEN=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "BASHY_HINTS=off")
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	exit, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("connect %v: %v\n%s", args, err, out)
	}
	return string(out), exit.ExitCode()
}

func TestChecklistGivesEveryVendorTheSameURL(t *testing.T) {
	out, code := connect(t, nil, "checklist", "--origin", "https://gateway.example/")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if n := strings.Count(out, "https://gateway.example/mcp"); n != 4 {
		t.Errorf("the MCP URL appears %d times, want once per vendor section (4)\n%s", n, out)
	}
	for _, want := range []string{"Claude", "ChatGPT", "Gemini", "Any MCP client",
		"docs/client-setup-claude.md", "docs/client-setup-chatgpt-work.md", "docs/client-setup-gemini.md",
		"mcp:read, mcp:write"} {
		if !strings.Contains(out, want) {
			t.Errorf("checklist does not mention %q", want)
		}
	}
	one, code := connect(t, nil, "checklist", "gemini")
	if code != 0 || !strings.Contains(one, "Gemini Apps Activity") || strings.Contains(one, "Claude") {
		t.Errorf("checklist gemini: exit %d\n%s", code, one)
	}
	if _, code := connect(t, nil, "checklist", "nobody"); code != 2 {
		t.Errorf("unknown vendor: exit %d, want 2", code)
	}
}

func TestIndexEntryMatchesTheDiscoverySchemaAndTheSkill(t *testing.T) {
	out, code := connect(t, nil, "index")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	var index struct {
		Schema string `json:"$schema"`
		Skills []struct {
			Name, Type, Description, URL, Digest string
		} `json:"skills"`
	}
	if err := json.Unmarshal([]byte(out), &index); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if index.Schema != "https://schemas.agentskills.io/discovery/0.2.0/schema.json" || len(index.Skills) != 1 {
		t.Fatalf("index = %+v", index)
	}
	skill := readFile(t, skillPath)
	fields, _, _ := frontmatter(t, skill)
	sum := sha256.Sum256([]byte(skill))
	got := index.Skills[0]
	if got.Name != fields["name"] || got.Type != "skill-md" || got.Description != fields["description"] ||
		got.URL != "/.well-known/agent-skills/bashy-shapeware/SKILL.md" ||
		got.Digest != "sha256:"+hex.EncodeToString(sum[:]) {
		t.Errorf("entry = %+v", got)
	}
}

// gateway fakes the public wire contract the probe checks. The zero value
// behaves like a healthy gateway that answers tools/list in JSON.
type gateway struct {
	metadataStatus int    // status of the protected-resource metadata (default 200)
	metadata       string // its body
	openMCP        bool   // answer /mcp without a token (no 401)
	challenge      string // WWW-Authenticate on the 401 (default a Bearer challenge)
	sse            bool   // answer JSON-RPC as an SSE stream
	tools          []string
	requireSession bool // refuse tools/list without the session id from initialize

	mu   sync.Mutex
	seen []string // "METHOD path rpc-method" per authenticated request
}

const fakeToken = "test-token.abc-123"

func (g *gateway) start(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(srv.Close)
	return srv.URL
}

func (g *gateway) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/.well-known/oauth-protected-resource":
		status, body := g.metadataStatus, g.metadata
		if status == 0 {
			status = http.StatusOK
		}
		if body == "" {
			body = `{"resource":"https://gateway.example/mcp","authorization_servers":["https://gateway.example"]}`
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	case r.Method == http.MethodPost && r.URL.Path == "/mcp":
		g.mcp(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (g *gateway) mcp(w http.ResponseWriter, r *http.Request) {
	var rpc struct {
		ID     any    `json:"id"`
		Method string `json:"method"`
	}
	_ = json.NewDecoder(r.Body).Decode(&rpc)
	auth := r.Header.Get("Authorization")
	if auth == "" && !g.openMCP {
		challenge := g.challenge
		if challenge == "" {
			challenge = `Bearer resource_metadata="https://gateway.example/.well-known/oauth-protected-resource"`
		}
		if challenge != "none" {
			w.Header().Set("WWW-Authenticate", challenge)
		}
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if auth != "" && auth != "Bearer "+fakeToken {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	g.mu.Lock()
	g.seen = append(g.seen, rpc.Method)
	g.mu.Unlock()

	reply := func(result string) {
		msg := `{"jsonrpc":"2.0","id":` + mustJSON(rpc.ID) + `,"result":` + result + `}`
		if g.sse {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: message\r\ndata: " + msg + "\r\n\r\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(msg))
	}
	switch rpc.Method {
	case "initialize":
		w.Header().Set("Mcp-Session-Id", "session-1")
		reply(`{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"fake-gateway","version":"1"}}`)
	case "notifications/initialized":
		w.WriteHeader(http.StatusAccepted)
	case "tools/list":
		if g.requireSession && r.Header.Get("Mcp-Session-Id") != "session-1" {
			http.Error(w, "missing session", http.StatusBadRequest)
			return
		}
		var tools []map[string]string
		for _, name := range g.tools {
			tools = append(tools, map[string]string{"name": name})
		}
		reply(`{"tools":` + mustJSON(tools) + `}`)
	default:
		http.Error(w, "unexpected method", http.StatusBadRequest)
	}
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

var gatewayTools = append([]string{"hosts", "run", "delegate", "task", "reply", "approve", "cancel"}, shapeTools...)

func TestProbeRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name string
		gw   *gateway
	}{
		{"json", &gateway{tools: gatewayTools}},
		{"sse with a required session", &gateway{tools: gatewayTools, sse: true, requireSession: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			origin := tc.gw.start(t)
			out, code := connect(t, []string{"BASHY_GATEWAY_TOKEN=" + fakeToken}, "probe", origin)
			if code != 0 {
				t.Fatalf("exit %d\n%s", code, out)
			}
			for _, want := range []string{
				"1. discovery: ok (resource https://gateway.example/mcp)",
				"2. 401 challenge: ok (Bearer, names resource_metadata)",
				"3. tools/list: ok (15 tools, 8 typed shape tools)",
				"- hosts", "- shape_wish", "- shape_undo",
				"round trip: ok (3 of 3 steps)",
			} {
				if !strings.Contains(out, want) {
					t.Errorf("output lacks %q\n%s", want, out)
				}
			}
			if strings.Contains(out, fakeToken) {
				t.Errorf("the probe printed the token\n%s", out)
			}
			if got := strings.Join(tc.gw.seen, " "); got != "initialize notifications/initialized tools/list" {
				t.Errorf("authenticated calls = %q", got)
			}
		})
	}
}

func TestProbeWithoutShapeToolsSaysSo(t *testing.T) {
	origin := (&gateway{tools: []string{"hosts", "run"}}).start(t)
	out, code := connect(t, nil, "probe", origin, "--token", fakeToken)
	if code != 0 || !strings.Contains(out, "(2 tools, 0 typed shape tools)") || !strings.Contains(out, `run ["shape", ...]`) {
		t.Errorf("exit %d\n%s", code, out)
	}
}

func TestProbeWithoutATokenIsIncomplete(t *testing.T) {
	gw := &gateway{tools: gatewayTools}
	out, code := connect(t, nil, "probe", gw.start(t))
	if code != 3 {
		t.Fatalf("exit %d, want 3\n%s", code, out)
	}
	for _, want := range []string{"1. discovery: ok", "2. 401 challenge: ok", "3. tools/list: not run", "round trip: incomplete (2 of 3 steps)"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q\n%s", want, out)
		}
	}
	if len(gw.seen) != 0 {
		t.Errorf("no authenticated call was expected, saw %v", gw.seen)
	}
}

func TestProbeNamesTheFailingStep(t *testing.T) {
	for _, tc := range []struct {
		name  string
		gw    *gateway
		token string
		want  string
	}{
		{"metadata missing", &gateway{metadataStatus: 404}, fakeToken, "1. discovery: FAIL (HTTP 404, expected 200)"},
		{"metadata without servers", &gateway{metadata: `{"resource":"https://gateway.example/mcp"}`}, fakeToken, "1. discovery: FAIL (the metadata does not name"},
		{"metadata not json", &gateway{metadata: `<html>`}, fakeToken, "1. discovery: FAIL (the metadata does not name"},
		{"no 401", &gateway{openMCP: true}, fakeToken, "2. 401 challenge: FAIL (HTTP 200, expected 401 without a token)"},
		{"no challenge header", &gateway{challenge: "none"}, fakeToken, "2. 401 challenge: FAIL (WWW-Authenticate is missing, expected Bearer)"},
		{"basic challenge", &gateway{challenge: `Basic realm="x"`}, fakeToken, "2. 401 challenge: FAIL (WWW-Authenticate is Basic"},
		{"token refused", &gateway{tools: gatewayTools}, "wrong-token", "3. tools/list: FAIL (initialize answered HTTP 403 with the token)"},
		{"no tools", &gateway{}, fakeToken, "3. tools/list: FAIL (the answer lists no tools)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, code := connect(t, []string{"BASHY_GATEWAY_TOKEN=" + tc.token}, "probe", tc.gw.start(t))
			if code != 1 || !strings.Contains(out, tc.want) || !strings.Contains(out, "round trip: failed at step") {
				t.Errorf("exit %d, want 1 and %q\n%s", code, tc.want, out)
			}
			if strings.Contains(out, "round trip: ok") {
				t.Errorf("a failed probe reported ok\n%s", out)
			}
		})
	}
}

func TestProbeUnreachableGatewayFailsAtDiscovery(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	origin := srv.URL
	srv.Close()
	out, code := connect(t, nil, "probe", origin, "--timeout", "5")
	if code != 1 || !strings.Contains(out, "1. discovery: FAIL (HTTP 000, expected 200)") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

func TestProbeRefusesBadArguments(t *testing.T) {
	for _, args := range [][]string{
		{"probe"},
		{"probe", "gateway.example"},
		{"probe", "http://gateway.example"},      // plain http off loopback
		{"probe", "https://gateway.example/mcp"}, // a path, not an origin
		{"probe", "https://gateway.example", "--token", "a b"},
		{"probe", "https://gateway.example", "--timeout", "soon"},
		{"probe", "https://gateway.example", "--bogus"},
		{"nonsense"},
		{},
	} {
		if out, code := connect(t, nil, args...); code != 2 {
			t.Errorf("connect %v: exit %d, want 2\n%s", args, code, out)
		}
	}
}

func TestPortablePluginUsesAgentPluginsOne(t *testing.T) {
	const schemaRoot = "https://agent-plugins.org/schemas/1.0.0/"
	var manifest struct {
		Schema      string   `json:"$schema"`
		Name        string   `json:"name"`
		Version     string   `json:"version"`
		Description string   `json:"description"`
		License     string   `json:"license"`
		Homepage    string   `json:"homepage"`
		Keywords    []string `json:"keywords"`
		Author      struct {
			Name string `json:"name"`
		} `json:"author"`
	}
	var config struct {
		Schema  string `json:"$schema"`
		Servers map[string]struct {
			Type string `json:"type"`
			URL  string `json:"url"`
		} `json:"mcpServers"`
	}
	for _, artifact := range []struct {
		path   string
		target any
	}{{"plugin/plugin.json", &manifest}, {"plugin/mcp.json", &config}} {
		dec := json.NewDecoder(strings.NewReader(readFile(t, artifact.path)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(artifact.target); err != nil {
			t.Fatalf("%s: %v", artifact.path, err)
		}
	}
	if manifest.Schema != schemaRoot+"plugin.schema.json" || manifest.Name != "bashy-shapeware" {
		t.Fatalf("unexpected portable manifest: %+v", manifest)
	}
	server := config.Servers["bashy-gateway"]
	if config.Schema != schemaRoot+"mcp.schema.json" || len(config.Servers) != 1 ||
		server.Type != "streamable-http" || server.URL != "https://ai.dhnt.io/mcp/shape" {
		t.Fatalf("unexpected portable MCP configuration: %+v", config)
	}
}

func TestPublicRepoServesEveryInstallFormat(t *testing.T) {
	// Claude Code plugin MCP file at the plugin root.
	var dotMCP struct {
		Servers map[string]struct {
			Type string `json:"type"`
			URL  string `json:"url"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(readFile(t, "plugin/.mcp.json")), &dotMCP); err != nil {
		t.Fatalf(".mcp.json: %v", err)
	}
	if s := dotMCP.Servers["bashy-gateway"]; len(dotMCP.Servers) != 1 || s.Type != "http" || s.URL != "https://ai.dhnt.io/mcp/shape" {
		t.Errorf(".mcp.json: %+v", dotMCP)
	}
	// Gemini CLI extension.
	var gem struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Servers map[string]struct {
			HTTPURL string `json:"httpUrl"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(readFile(t, "plugin/gemini-extension.json")), &gem); err != nil {
		t.Fatalf("gemini-extension.json: %v", err)
	}
	if gem.Name != "bashy-shapeware" || gem.Servers["bashy-gateway"].HTTPURL != "https://ai.dhnt.io/mcp/shape" {
		t.Errorf("gemini-extension.json: %+v", gem)
	}
	// Every package transport names the shaping-only profile endpoint.
	for _, p := range []string{"plugin/.mcp.json", "plugin/gemini-extension.json", "plugin/mcp.json", "plugin/.claude-plugin/plugin.json", "plugin/skills/bashy-shapeware/SKILL.md"} {
		raw := readFile(t, p)
		if !strings.Contains(raw, "https://ai.dhnt.io/mcp/shape") || strings.Contains(raw, "Bearer") {
			t.Errorf("invalid endpoint or embedded authorization in %s", p)
		}
	}
}

// TestPluginShapeEndpointAndConnectGatewayEndpoint pins the two distinct
// hosted addresses: the plugin files point at the shaping-only profile
// (/mcp/shape) while the connect endpoint is the full gateway (/mcp).
func TestPluginShapeEndpointAndConnectGatewayEndpoint(t *testing.T) {
	for _, p := range []string{"plugin/.mcp.json", "plugin/gemini-extension.json", "plugin/mcp.json", "plugin/.claude-plugin/plugin.json", "plugin/skills/bashy-shapeware/SKILL.md", "plugin/REVIEWERS.md"} {
		raw := readFile(t, p)
		if !strings.Contains(raw, "https://ai.dhnt.io/mcp/shape") {
			t.Errorf("%s: want https://ai.dhnt.io/mcp/shape", p)
		}
	}
	if raw := readFile(t, "connect.bsh"); strings.Contains(raw, "/mcp/shape") || !strings.Contains(raw, "/mcp") {
		t.Errorf("connect.bsh: want the full gateway /mcp endpoint, not /mcp/shape")
	}
	// The connect code lives outside this module; when its source is
	// reachable from the checkout, pin its endpoint the same way.
	b, err := os.ReadFile(filepath.FromSlash("../../internal/agentos/connect_gateway.go"))
	if err != nil {
		t.Logf("connect_gateway.go not readable from this package: %v", err)
		return
	}
	if !strings.Contains(string(b), `u.Path = "/mcp"`) || strings.Contains(string(b), "/mcp/shape") {
		t.Errorf("connect_gateway.go: want the full gateway /mcp endpoint, not /mcp/shape")
	}
}
