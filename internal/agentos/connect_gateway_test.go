package agentos

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/browser/wire"
	"github.com/qiangli/yoke/pkg/meet"
)

const fakeConnectRecipes = `
fixture:
  title: Fixture
  settings: https://settings.example/plugins
  browser: true
  handoff: '#consent'
  automation: {ui: allowed, basis: fixture, verified: live 2026-12-01}
  steps:
    - {instruction: Open the Add menu., open: '#add', key: Enter}
    - {instruction: Open the custom connector form., open: '#form-entry'}
    - {instruction: Paste the MCP server URL., field: '#endpoint', value: endpoint}
    - {instruction: Choose Next., open: '#next'}
    - {instruction: Review permissions and approve in the browser.}
guide:
  title: Guide only
  reuse: fixture-guide
fixture-guide:
  title: Fixture guide
  settings: https://settings.example/plugins
  steps:
    - {instruction: Choose Add and paste the MCP server URL.}
`

type fixtureConnectBrowser struct {
	stage, mutations int
	drift            bool
	endpoint         string
}

func (f *fixtureConnectBrowser) Execute(_ context.Context, a wire.Action) (*wire.Result, error) {
	res := &wire.Result{TabID: 17, Success: true}
	sel := strings.TrimPrefix(a.Selector, "frame:0::")
	switch a.Type {
	case wire.ActionTabs:
		if a.TabAction == "list" {
			res.Data = `[{"id":17,"url":"https://settings.example/plugins"}]`
		}
	case wire.ActionWaitForSelector:
		visible := []string{"#add", "#form-entry", "#endpoint", "#next", "#consent"}
		res.Success = sel == visible[f.stage] && !(f.drift && f.stage == 2)
	case wire.ActionType, wire.ActionClick, wire.ActionKeyboardPress:
		want := []string{"#add", "#form-entry", "#endpoint", "#next"}
		if f.stage >= len(want) || sel != want[f.stage] || a.TabID != 17 {
			return nil, fmt.Errorf("unexpected mutation: %+v", a)
		}
		if f.stage == 0 && (a.Type != wire.ActionKeyboardPress || a.Key != "Enter") {
			return nil, fmt.Errorf("expected Enter on the menu trigger: %+v", a)
		}
		if f.stage == 1 {
			res.Data = `{"effect":"dialog"}`
		}
		if a.Type == wire.ActionType {
			f.endpoint = a.Text
		}
		f.stage++
		f.mutations++
	default:
		return nil, fmt.Errorf("unexpected action: %+v", a)
	}
	return res, nil
}

func runFixtureConnect(t *testing.T, browser connectBrowser, args ...string) (stdout, stderr string) {
	t.Helper()
	return runFixtureConnectCatalog(t, browser, fakeConnectRecipes, args...)
}

func runFixtureConnectCatalog(t *testing.T, browser connectBrowser, catalogYAML string, args ...string) (stdout, stderr string) {
	t.Helper()
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	catalog, err := readConnectRecipes(catalogYAML)
	if err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	cmd := newConnectCmd(catalog, func(context.Context, int) (connectBrowser, func(), error) {
		if browser == nil {
			t.Fatal("guided mode opened the browser")
		}
		return browser, func() {}, nil
	})
	cmd.SetOut(&out)
	cmd.SetErr(&diag)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	return out.String(), diag.String()
}

func TestGatewayConnectBrowserHandoffAndDrift(t *testing.T) {
	ok := &fixtureConnectBrowser{}
	out, diag := runFixtureConnect(t, ok, "fixture", "--no-open")
	if ok.mutations != 4 || ok.endpoint != connectOrigin+"/mcp" || !strings.Contains(out, "Browser handoff") || diag != "" {
		t.Fatalf("did not stop at consent: %+v %q %q", ok, out, diag)
	}

	drift := &fixtureConnectBrowser{drift: true}
	out, diag = runFixtureConnect(t, drift, "fixture", "--no-open")
	if drift.mutations != 2 || !strings.Contains(diag, "recipe drift at step 3") {
		t.Fatalf("missing drift report: %+v %q %q", drift, out, diag)
	}
	checkConnectSheet(t, out, "Paste the MCP server URL.", "Choose Next.")
}

func TestGatewayConnectGuided(t *testing.T) {
	out, _ := runFixtureConnect(t, nil, "guide", "--no-open")
	checkConnectSheet(t, out, "Guide only", "Choose Add and paste the MCP server URL.")
}

func checkConnectSheet(t *testing.T, output string, want ...string) {
	t.Helper()
	raw, err := os.ReadFile(strings.TrimSpace(output))
	if err != nil {
		t.Fatalf("read sheet from output %q: %v", output, err)
	}
	for _, value := range append(want, connectOrigin+"/mcp", ">Copy</button>") {
		if !bytes.Contains(raw, []byte(value)) {
			t.Errorf("sheet missing %q", value)
		}
	}
}

func TestGatewayConnectCLIConfirmation(t *testing.T) {
	dir := t.TempDir()
	// The child models a local CLI writing its own MCP configuration.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config")
	t.Setenv("BASHY_FAKE_CONNECT_CONFIG", path)
	catalog := map[string]connectRecipe{"fixture": {
		Title: "Fixture CLI",
		CLI:   &connectCLI{Argv: []string{exe, "-test.run=^TestGatewayConnectCLIChild$", "--", "{endpoint}"}},
	}}
	for _, answer := range []string{"n\n", "yes\n"} {
		var out bytes.Buffer
		cmd := newConnectCmd(catalog, nil)
		cmd.SilenceErrors = true
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetIn(strings.NewReader(answer))
		cmd.SetArgs([]string{"fixture", "--cli"})
		err := cmd.Execute()
		config, readErr := os.ReadFile(path)
		if strings.Count(out.String(), "[y/N]") != 1 {
			t.Fatalf("expected one prompt, got %q", out.String())
		}
		if answer == "n\n" {
			if err == nil || !os.IsNotExist(readErr) {
				t.Fatalf("decline changed config: %v %v", err, readErr)
			}
		} else if err != nil || readErr != nil || string(config) != connectOrigin+"/mcp" {
			t.Fatalf("confirmed config missing: %s (%v, %v, %q)", config, err, readErr, out.String())
		}
	}
}

func TestGatewayConnectCLIChild(t *testing.T) {
	path := os.Getenv("BASHY_FAKE_CONNECT_CONFIG")
	if path == "" {
		return
	}
	if err := os.WriteFile(path, []byte(os.Args[len(os.Args)-1]), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestGatewayConnectCopilotAndGrok(t *testing.T) {
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"copilot", "grok"} {
		t.Run(name, func(t *testing.T) {
			cli := recipes[name].CLI
			if cli == nil || strings.Join(cli.Argv, " ") != name+" mcp add --transport http bashy-shapeware {endpoint}" {
				t.Fatalf("unexpected vendor MCP arguments: %+v", cli)
			}
			// Substitute only the executable. Keep the recipe's arguments and
			// the real confirmation and endpoint substitution paths.
			cli.Argv = append([]string{exe, "-test.run=^TestGatewayConnectCLIChild$", "--"}, cli.Argv[1:]...)
			path := filepath.Join(t.TempDir(), "config")
			t.Setenv("BASHY_FAKE_CONNECT_CONFIG", path)
			cmd := newConnectCmd(recipes, func(context.Context, int) (connectBrowser, func(), error) {
				t.Fatal("CLI setup must leave sign-in to the vendor")
				return nil, nil, nil
			})
			cmd.SetArgs([]string{name, "--cli", "--origin", "https://example.org"})
			cmd.SetIn(strings.NewReader("yes\n"))
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != "https://example.org/mcp" {
				t.Fatalf("gateway endpoint = %q, err = %v", data, err)
			}
		})
	}
	// Grok web remains a separate, human-guided connection on the same ID.
	out, _ := runFixtureConnectCatalog(t, nil, connectRecipes, "grok", "--guide", "--no-open")
	checkConnectSheet(t, out, "publicly reachable", "New Connector")
}

func TestGatewayConnectEmbeddedRecipes(t *testing.T) {
	if recipes, err := readConnectRecipes(connectRecipes); err != nil || len(recipes) < 7 {
		t.Fatalf("embedded recipes: %d, %v", len(recipes), err)
	}
	withUserInfo := url.URL{Scheme: "https", User: url.UserPassword("person", "password"), Host: "example.com"}
	for _, origin := range []string{withUserInfo.String(), "https://example.com/mcp", "https://example.com?query=secret"} {
		if _, err := connectEndpoint(origin); err == nil {
			t.Errorf("invalid origin accepted")
		}
	}
	invalid := strings.Replace(fakeConnectRecipes, "Review permissions and approve in the browser.", "Review permissions.\n    - {instruction: Approve., open: '#consent'}", 1)
	if _, err := readConnectRecipes(invalid); err == nil {
		t.Error("recipe accepted a click after the human handoff")
	}
}

func TestGatewayConnectJSONPreservesAndRefusesSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(home, "settings.json")
	installer := connectCLI{
		SettingsFile: "settings.json",
		ServerMap:    "servers",
		Entry:        map[string]string{"type": "http", "url": "{endpoint}"},
	}
	endpoint := connectOrigin + "/mcp"
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"other":true,"servers":{"keep":{"url":"https://other.example/mcp"}}}`)
	if err := installer.install(t.Context(), endpoint, os.Stdout, os.Stderr); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"other": true`, "https://other.example/mcp", endpoint} {
		if !bytes.Contains(before, []byte(want)) {
			t.Errorf("settings missing %s", want)
		}
	}
	if err := installer.install(t.Context(), endpoint, os.Stdout, os.Stderr); err != nil {
		t.Fatal(err)
	}
	if err := installer.install(t.Context(), "https://different.example/mcp", os.Stdout, os.Stderr); err == nil {
		t.Fatal("replaced a different endpoint")
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("retry or conflict changed settings: %v", err)
	}
	for _, malformed := range []string{`null`, `{"servers":null}`, `{"servers":[]}`, `{`} {
		write(malformed)
		if err := installer.install(t.Context(), endpoint, os.Stdout, os.Stderr); err == nil {
			t.Fatalf("accepted malformed settings %s", malformed)
		}
		if after, err := os.ReadFile(path); err != nil || string(after) != malformed {
			t.Fatalf("malformed settings changed: %v", err)
		}
	}
}

func TestGatewayConnectCatalogLevels(t *testing.T) {
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	for id, r := range recipes {
		if !connectLevel.MatchString(r.Level) || r.Kind == "" || strings.TrimSpace(r.LevelNote) == "" {
			t.Errorf("%s: level/kind/level_note = %q/%q/%q, want a recorded classification with evidence", id, r.Level, r.Kind, r.LevelNote)
		}
	}
	agy, ok := recipes["agy"]
	if !ok {
		t.Fatal("agy missing from the catalog")
	}
	if agy.CLI == nil || agy.CLI.SettingsFile != ".gemini/config/mcp_config.json" || agy.CLI.ServerMap != "mcpServers" || agy.CLI.Entry["serverUrl"] != "{endpoint}" {
		t.Errorf("agy CLI route = %+v, want the recorded serverUrl settings route", agy.CLI)
	}
}

func TestGatewayConnectCatalogCLISettingsPathMatchesInstaller(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	r, ok := recipes["muse"]
	if !ok || r.CLI == nil {
		t.Fatalf("muse CLI route missing: %+v", r.CLI)
	}
	if r.CLI.Entry["type"] != "streamable-http" || r.CLI.Entry["url"] != "{endpoint}" || r.CLI.ServerMap != "mcpServers" {
		t.Errorf("muse CLI entry = %+v, want type streamable-http with the endpoint under mcpServers", r.CLI)
	}
	catalogPath := filepath.Join(home, r.CLI.SettingsFile)
	if installerPath := museMCPConfigPath(false); catalogPath != installerPath {
		t.Errorf("catalog settings path %q != installer settings path %q; they must not drift", catalogPath, installerPath)
	}
	if !strings.HasSuffix(filepath.ToSlash(r.CLI.SettingsFile), "muse/settings.json") {
		t.Errorf("catalog settings_file %q, want muse/settings.json under the config home", r.CLI.SettingsFile)
	}
}

func TestGatewayConnectCatalogMetaEntriesDistinct(t *testing.T) {
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	consumer, ok := recipes["meta-ai"]
	if !ok {
		t.Fatal("meta-ai missing from the catalog")
	}
	code, ok := recipes["muse"]
	if !ok {
		t.Fatal("muse missing from the catalog")
	}
	if consumer.Kind != "assistant" || consumer.Level != "L0" || consumer.Title != "Meta AI" {
		t.Errorf("meta-ai = %q/%q/%q, want Meta AI assistant at L0", consumer.Title, consumer.Kind, consumer.Level)
	}
	if consumer.CLI != nil {
		t.Errorf("meta-ai carries a CLI block %+v; the terminal-agent block belongs to the code entry", consumer.CLI)
	}
	if !strings.Contains(consumer.LevelNote, "2026-") {
		t.Errorf("meta-ai level_note %q, want a dated vendor re-check", consumer.LevelNote)
	}
	if code.Kind != "cli" || code.Title != "Muse" {
		t.Errorf("muse = %q/%q, want Muse cli", code.Title, code.Kind)
	}
	if code.Settings != "" || code.Desktop != nil {
		t.Errorf("muse carries settings %q or a desktop block; want neither", code.Settings)
	}
	if code.CLI == nil || code.CLI.SettingsFile == "" {
		t.Errorf("muse CLI route = %+v, want the settings-file route", code.CLI)
	}
	var out bytes.Buffer
	cmd := newConnectCmd(recipes, nil)
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--list"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"meta-ai — Meta AI", "muse — Muse"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("list output missing %q", want)
		}
	}
}

func TestGatewayConnectCatalogMuseSurfaces(t *testing.T) {
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	r := recipes["muse"]
	var ids []string
	for _, s := range r.Surfaces {
		if s.ID != "terminal" && s.ID != "headless" {
			continue
		}
		ids = append(ids, s.ID)
		if s.Door != "both" || s.Elicitation != "unverified" || s.Cards != "unverified" || s.Push != "no" {
			t.Errorf("muse %s surface = %+v, want both/unverified/unverified/no", s.ID, s)
		}
		if s.Verified != "live 2026-12-06" || !strings.Contains(s.Install, "676c08bd0974") || !strings.Contains(s.Install, "fake gateway") {
			t.Errorf("muse %s surface evidence = %q / %q, want the dated measured doors", s.ID, s.Verified, s.Install)
		}
	}
	if got := strings.Join(ids, " "); got != "terminal headless" {
		t.Errorf("muse surfaces = %q, want terminal and headless measurement rows", got)
	}
	if !strings.Contains(r.LevelNote, "Local stdio verified") || !strings.Contains(r.LevelNote, "loopback HTTP verified") || !strings.Contains(r.LevelNote, "fake gateway") || !strings.Contains(r.LevelNote, "Windows and Linux unverified") {
		t.Errorf("muse level_note = %q, want the measured doors and unverified systems", r.LevelNote)
	}
}

func TestGatewayConnectCatalogMuseFakeGateway(t *testing.T) {
	bin, err := exec.LookPath("muse")
	if err != nil {
		t.Skip("muse executable not available")
	}
	var mu sync.Mutex
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Method string `json:"method"`
			ID     any    `json:"id"`
			Params struct {
				ProtocolVersion string `json:"protocolVersion"`
			} `json:"params"`
		}
		_ = json.NewDecoder(req.Body).Decode(&body)
		mu.Lock()
		methods = append(methods, body.Method)
		mu.Unlock()
		if body.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch body.Method {
		case "initialize":
			v := body.Params.ProtocolVersion
			if v == "" {
				v = "2025-03-26"
			}
			result = map[string]any{"protocolVersion": v, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "fake", "version": "0"}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "hosts", "description": "list hosts", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}}}
		default:
			result = map[string]any{}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Mcp-Session-Id", "fake-session")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": body.ID, "result": result})
	}))
	defer srv.Close()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := srv.URL + "/mcp"
	var out bytes.Buffer
	cmd := newConnectCmd(recipes, nil)
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(strings.NewReader("y\n"))
	cmd.SetArgs([]string{"muse", "--cli", "--origin", srv.URL})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("connect --gateway muse --cli against the fake gateway: %v (out %q)", err, out.String())
	}
	settingsPath := museMCPConfigPath(false)
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("read written settings %q: %v (out %q)", settingsPath, err, out.String())
	}
	if !strings.Contains(string(data), `"streamable-http"`) || !strings.Contains(string(data), endpoint) {
		t.Fatalf("written settings missing the streamable-http gateway entry: %s", data)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	execCmd := exec.CommandContext(ctx, bin, "exec", "--provider", "echo", "--yolo", "hello")
	execCmd.Dir = t.TempDir()
	execCmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"))
	if b, err := execCmd.CombinedOutput(); err != nil {
		t.Fatalf("muse exec: %v: %s", err, b)
	}
	mu.Lock()
	defer mu.Unlock()
	joined := strings.Join(methods, " ")
	if !strings.Contains(joined, "initialize") || !strings.Contains(joined, "tools/list") {
		t.Fatalf("fake gateway saw %q, want initialize and tools/list from the real muse executable", joined)
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// fakeOAuthGateway records an OAuth 2.1 authorization-code flow with PKCE.
type fakeOAuthGateway struct {
	mu            sync.Mutex
	registrations int
	regRedirects  []string
	challenge     string
	challengeMeth string
	authClient    string
	tokenSeen     bool
	tokenCode     string
	tokenClient   string
	pkceOK        bool
	mcpMethods    []string
	mcpAuths      []string
}

func (g *fakeOAuthGateway) handler() http.Handler {
	writeJSON := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		base := "http://" + req.Host
		switch {
		case req.Method == http.MethodGet && (req.URL.Path == "/.well-known/oauth-protected-resource" || strings.HasPrefix(req.URL.Path, "/.well-known/oauth-protected-resource/")):
			writeJSON(w, http.StatusOK, map[string]any{"resource": base + "/mcp", "authorization_servers": []string{base}, "bearer_methods_supported": []string{"header"}, "scopes_supported": []string{"mcp"}})
		case req.Method == http.MethodGet && (req.URL.Path == "/.well-known/oauth-authorization-server" || req.URL.Path == "/.well-known/openid-configuration" || strings.HasPrefix(req.URL.Path, "/.well-known/openid-configuration/")):
			writeJSON(w, http.StatusOK, map[string]any{"issuer": base, "authorization_endpoint": base + "/authorize", "token_endpoint": base + "/token", "registration_endpoint": base + "/register", "response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"}, "code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none"}, "scopes_supported": []string{"mcp"}})
		case req.Method == http.MethodPost && req.URL.Path == "/register":
			var body struct {
				RedirectURIs []string `json:"redirect_uris"`
			}
			_ = json.NewDecoder(req.Body).Decode(&body)
			g.mu.Lock()
			g.registrations++
			g.regRedirects = append([]string(nil), body.RedirectURIs...)
			g.mu.Unlock()
			writeJSON(w, http.StatusCreated, map[string]any{"client_id": "fake-client-1", "client_id_issued_at": 1700000000, "redirect_uris": body.RedirectURIs, "grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"}, "token_endpoint_auth_method": "none"})
		case req.Method == http.MethodGet && req.URL.Path == "/authorize":
			q := req.URL.Query()
			g.mu.Lock()
			g.challenge = q.Get("code_challenge")
			g.challengeMeth = q.Get("code_challenge_method")
			g.authClient = q.Get("client_id")
			g.mu.Unlock()
			redir := q.Get("redirect_uri")
			if redir == "" || q.Get("client_id") == "" {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request"})
				return
			}
			loc := redir + "?code=fake-code&state=" + url.QueryEscape(q.Get("state"))
			http.Redirect(w, req, loc, http.StatusFound)
		case req.Method == http.MethodPost && req.URL.Path == "/token":
			if err := req.ParseForm(); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request"})
				return
			}
			verifier := req.Form.Get("code_verifier")
			g.mu.Lock()
			g.tokenSeen = true
			g.tokenCode = req.Form.Get("code")
			g.tokenClient = req.Form.Get("client_id")
			sum := sha256.Sum256([]byte(verifier))
			g.pkceOK = verifier != "" && g.challenge != "" && base64.RawURLEncoding.EncodeToString(sum[:]) == g.challenge
			pkceOK := g.pkceOK
			g.mu.Unlock()
			if req.Form.Get("grant_type") != "authorization_code" || req.Form.Get("code") != "fake-code" || !pkceOK {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"access_token": "fake-token-123", "token_type": "Bearer", "expires_in": 3600, "scope": "mcp"})
		case req.URL.Path == "/mcp":
			if req.Header.Get("Authorization") != "Bearer fake-token-123" {
				w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+base+`/.well-known/oauth-protected-resource", scope="mcp"`)
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
				return
			}
			if req.Method == http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			var body struct {
				Method string `json:"method"`
				ID     any    `json:"id"`
				Params struct {
					ProtocolVersion string `json:"protocolVersion"`
				} `json:"params"`
			}
			_ = json.NewDecoder(req.Body).Decode(&body)
			g.mu.Lock()
			g.mcpMethods = append(g.mcpMethods, body.Method)
			g.mcpAuths = append(g.mcpAuths, req.Header.Get("Authorization"))
			g.mu.Unlock()
			if body.ID == nil {
				w.WriteHeader(http.StatusAccepted)
				return
			}
			var result any
			switch body.Method {
			case "initialize":
				v := body.Params.ProtocolVersion
				if v == "" {
					v = "2025-03-26"
				}
				result = map[string]any{"protocolVersion": v, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "fake", "version": "0"}}
			case "tools/list":
				result = map[string]any{"tools": []any{map[string]any{"name": "hosts", "description": "list hosts", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}}}
			default:
				result = map[string]any{}
			}
			w.Header().Set("Mcp-Session-Id", "fake-session")
			writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": body.ID, "result": result})
		default:
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "not_found"})
		}
	})
}

func TestGatewayConnectCatalogMuseFakeGatewayOAuth(t *testing.T) {
	bin, err := exec.LookPath("muse")
	if err != nil {
		t.Skip("muse executable not available: " + err.Error())
	}
	versionCmd := exec.Command(bin, "--version")
	versionOut, _ := versionCmd.CombinedOutput()
	t.Logf("muse version: %s", strings.TrimSpace(string(versionOut)))

	gw := &fakeOAuthGateway{}
	srv := httptest.NewServer(gw.handler())
	defer srv.Close()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cmd := newConnectCmd(recipes, nil)
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(strings.NewReader("y\n"))
	cmd.SetArgs([]string{"muse", "--cli", "--origin", srv.URL})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("connect --gateway muse --cli against the fake gateway: %v (out %q)", err, out.String())
	}
	if data, err := os.ReadFile(museMCPConfigPath(false)); err != nil || !strings.Contains(string(data), `"streamable-http"`) || !strings.Contains(string(data), srv.URL+"/mcp") {
		t.Fatalf("written settings missing streamable-http entry: %v %s", err, data)
	}

	// Drive `muse mcp login <server> --headless`: it prints the authorize URL
	// and reads the final redirect URL from stdin (no browser, no person).
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	loginCmd := exec.CommandContext(ctx, bin, "mcp", "login", connectServerID, "--headless")
	loginCmd.Dir = t.TempDir()
	loginCmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"))
	stdin, err := loginCmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var loginOut syncBuffer
	loginCmd.Stdout = &loginOut
	loginCmd.Stderr = &loginOut
	if err := loginCmd.Start(); err != nil {
		t.Fatalf("muse mcp login <server> --headless: %v", err)
	}
	var authURL string
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if loginCmd.ProcessState != nil && loginCmd.ProcessState.Exited() {
			break
		}
		s := loginOut.String()
		if i := strings.Index(s, "/authorize?"); i >= 0 {
			start := strings.LastIndex(s[:i], "http")
			if start >= 0 {
				rest := s[start:]
				if end := strings.IndexAny(rest, " \t\r\n"); end >= 0 {
					authURL = rest[:end]
				} else {
					authURL = rest
				}
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if authURL == "" {
		_ = loginCmd.Process.Kill()
		_ = loginCmd.Wait()
		t.Fatalf("muse mcp login <server> --headless did not print an authorize URL (blocker: sign-in needs a person or the URL was not printed); output: %q", loginOut.String())
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	authResp, err := client.Get(authURL)
	if err != nil {
		_ = loginCmd.Process.Kill()
		t.Fatalf("follow authorize URL %q: %v", authURL, err)
	}
	loc := authResp.Header.Get("Location")
	_ = authResp.Body.Close()
	if loc == "" {
		_ = loginCmd.Process.Kill()
		t.Fatalf("fake gateway /authorize returned %d without Location; login output: %q", authResp.StatusCode, loginOut.String())
	}
	if _, err := fmt.Fprintln(stdin, loc); err != nil {
		t.Fatalf("paste redirect URL to muse mcp login: %v; output: %q", err, loginOut.String())
	}
	waitErr := make(chan error, 1)
	go func() { waitErr <- loginCmd.Wait() }()
	select {
	case err := <-waitErr:
		if err != nil {
			t.Fatalf("muse mcp login <server> --headless failed (blocker: cannot complete sign-in without a person): %v; output: %q", err, loginOut.String())
		}
	case <-ctx.Done():
		_ = loginCmd.Process.Kill()
		t.Fatalf("muse mcp login <server> --headless timed out: %v; output: %q", ctx.Err(), loginOut.String())
	}
	if !strings.Contains(loginOut.String(), "Logged in") {
		t.Fatalf("muse mcp login output missing Logged in: %q", loginOut.String())
	}

	gw.mu.Lock()
	regs, challenge, meth, authClient := gw.registrations, gw.challenge, gw.challengeMeth, gw.authClient
	tokenSeen, tokenCode, tokenClient, pkceOK := gw.tokenSeen, gw.tokenCode, gw.tokenClient, gw.pkceOK
	mcpBefore := len(gw.mcpMethods)
	gw.mu.Unlock()
	if regs < 1 {
		t.Error("fake gateway saw no dynamic client registration")
	}
	if challenge == "" || meth != "S256" || authClient != "fake-client-1" {
		t.Errorf("authorize saw challenge=%q method=%q client=%q, want S256 challenge for fake-client-1", challenge, meth, authClient)
	}
	if !tokenSeen || tokenCode != "fake-code" || tokenClient != "fake-client-1" || !pkceOK {
		t.Errorf("token exchange seen=%v code=%q client=%q pkceOK=%v, want authorization_code exchange with valid PKCE verifier", tokenSeen, tokenCode, tokenClient, pkceOK)
	}

	execCtx, execCancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer execCancel()
	execCmd := exec.CommandContext(execCtx, bin, "exec", "--provider", "echo", "--yolo", "hello")
	execCmd.Dir = t.TempDir()
	execCmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"))
	if b, err := execCmd.CombinedOutput(); err != nil {
		t.Fatalf("muse exec after OAuth login: %v: %s", err, b)
	}
	gw.mu.Lock()
	defer gw.mu.Unlock()
	methods := gw.mcpMethods[mcpBefore:]
	auths := gw.mcpAuths[mcpBefore:]
	joined := strings.Join(methods, " ")
	if !strings.Contains(joined, "initialize") || !strings.Contains(joined, "tools/list") {
		t.Fatalf("fake gateway saw %q after login, want authorized initialize and tools/list", joined)
	}
	for i, a := range auths {
		if methods[i] == "initialize" || methods[i] == "tools/list" {
			if a != "Bearer fake-token-123" {
				t.Errorf("%s carried Authorization %q, want the issued bearer token", methods[i], a)
			}
		}
	}
}

func TestGatewayConnectCatalogSurfaceSchema(t *testing.T) {
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	for client, want := range map[string]string{
		"agy":     "terminal desktop-agent web mobile",
		"chatgpt": "terminal desktop-chat web mobile",
		"claude":  "terminal desktop-chat desktop-agent web mobile",
		"codex":   "terminal desktop-agent web mobile",
		"copilot": "terminal",
		"grok":    "terminal web",
		"dots":    "terminal desktop-chat web mobile",
		"duet":    "terminal desktop-chat web mobile",
		"gemini":  "terminal desktop-chat web mobile",
		"meta-ai": "terminal desktop-chat web mobile",
		"minis":   "terminal desktop-chat web mobile",
		"muse":    "terminal headless desktop-agent web mobile",
		"spark":   "terminal desktop-chat web mobile",

		"shopify-shell": "desktop-chat web",
	} {
		recipe := recipes[client]
		var ids []string
		for _, surface := range recipe.Surfaces {
			ids = append(ids, surface.ID)
		}
		if got := strings.Join(ids, " "); got != want {
			t.Errorf("%s: surfaces %q, want %q", client, got, want)
		}
	}
	for _, client := range []string{"claude", "chatgpt", "codex", "gemini"} {
		if len(recipes[client].NotTargeted) == 0 {
			t.Errorf("%s: missing surface exclusions", client)
		}
	}

	const fixture = `
sample:
  title: Sample
  settings: https://example.test/settings
  surfaces:
    - id: web
      door: remote
      elicitation: unverified
      cards: "yes"
      push: "no"
      install: Add the gateway URL
      verified: docs 2026-12-04
      sources: [https://example.test/surfaces]
  not_targeted:
    - tool: Editor extension
      reason: third-party host
      verified: live 2026-12-04
      sources: [https://example.test/extension]
`
	if _, err := readConnectRecipes(fixture); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		line    string
		invalid string
	}{
		{"    - id: web", "    - id: browser"},
		{"      door: remote", "      door: tunnel"},
		{"      elicitation: unverified", "      elicitation: url"},
		{`      cards: "yes"`, "      cards: maybe"},
		{`      push: "no"`, "      push: unverified"},
		{"      install: Add the gateway URL", `      install: " "`},
		{"      verified: docs 2026-12-04", "      verified: docs 2026-02-30"},
		{"      sources: [https://example.test/surfaces]", "      sources: [not-a-url]"},
		{"    - tool: Editor extension", `    - tool: " "`},
		{"      reason: third-party host", "      reason: unknown"},
		{"      verified: live 2026-12-04", "      verified: tested 2026-12-04"},
		{"      sources: [https://example.test/extension]", "      sources: []"},
	} {
		field, _, _ := strings.Cut(strings.TrimSpace(test.line), ":")
		t.Run(field, func(t *testing.T) {
			missing := ""
			if strings.HasPrefix(field, "- ") {
				missing = "    -"
			}
			for _, replacement := range []string{missing, test.invalid} {
				if _, err := readConnectRecipes(strings.Replace(fixture, test.line, replacement, 1)); err == nil {
					t.Errorf("accepted replacement %q for %q", replacement, test.line)
				}
			}
		})
	}
	if _, err := readConnectRecipes(strings.Replace(fixture, "door:", "transport:", 1)); err == nil {
		t.Error("accepted an unknown surface field")
	}
}

func TestGatewayConnectCatalogList(t *testing.T) {
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--list"}, {"--list", "--json"}} {
		var out bytes.Buffer
		cmd := newConnectCmd(recipes, nil)
		cmd.SetOut(&out)
		setCobraArgs(cmd, args)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if len(args) == 1 {
			for _, want := range []string{"claude — Claude", "chatgpt — ChatGPT", "codex — Codex CLI", "mobile: door=remote, elicitation=unverified, cards=unverified", "Not targeted: Desktop extensions"} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("list output missing %q", want)
				}
			}
			continue
		}
		var entries []struct {
			ID          string             `json:"id"`
			Surfaces    []connectSurface   `json:"surfaces"`
			NotTargeted []connectExclusion `json:"not_targeted"`
		}
		if err := json.Unmarshal(out.Bytes(), &entries); err != nil {
			t.Fatal(err)
		}
		if len(entries) != len(recipes) {
			t.Errorf("JSON list has %d entries, want %d", len(entries), len(recipes))
		}
		for i, entry := range entries {
			recipe, ok := recipes[entry.ID]
			if !ok || (i > 0 && entries[i-1].ID >= entry.ID) {
				t.Errorf("unexpected or out-of-order JSON entry %q", entry.ID)
			}
			if len(entry.Surfaces) != len(recipe.Surfaces) || len(entry.NotTargeted) != len(recipe.NotTargeted) {
				t.Errorf("%s: JSON list lost surfaces or exclusions", entry.ID)
			}
			for _, surface := range entry.Surfaces {
				if err := surface.validate(); err != nil {
					t.Errorf("%s: invalid JSON surface: %v", entry.ID, err)
				}
			}
			for _, exclusion := range entry.NotTargeted {
				if err := exclusion.validate(); err != nil {
					t.Errorf("%s: invalid JSON exclusion: %v", entry.ID, err)
				}
			}
		}
	}
}

func TestGatewayConnectFreeTier(t *testing.T) {
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"chatgpt", "claude", "duet", "gemini", "minis", "spark", "meta-ai"} {
		if recipes[id].FreeTier == nil {
			t.Errorf("%s: vendor assistant entry has no free_tier", id)
		}
	}
	if got := recipes["claude"].FreeTier.line(); !strings.Contains(got, "limited (1 custom connector)") || !strings.HasSuffix(got, "[docs 2026-12-01]") {
		t.Errorf("claude free-tier line: %q", got)
	}
	for name, bad := range map[string]connectFreeTier{
		"status":   {Custom: "maybe", Verified: "live 2026-12-01"},
		"verified": {Custom: "yes", Verified: "2026-12-01"},
		"limit":    {Custom: "limited", Verified: "docs 2026-12-01"},
		"source":   {Custom: "no", Verified: "live 2026-12-01", Sources: []string{"not a url"}},
	} {
		bad := bad
		if err := bad.validate(); err == nil {
			t.Errorf("%s: invalid free_tier accepted", name)
		}
	}
}

func TestGatewayConnectDesktop(t *testing.T) {
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"chatgpt", "claude", "gemini", "meta-ai", "codex"} {
		d := recipes[id].Desktop
		if d == nil {
			t.Errorf("%s: vendor assistant entry has no desktop entry", id)
			continue
		}
		if d.MacOS.Status == "none" && d.Windows.Status == "none" && d.Linux.Status == "none" {
			t.Errorf("%s: a desktop entry with no build on any system; drop the app name and say so in note", id)
		}
	}
	// reuse entries are separate products: nothing is claimed for them.
	for _, id := range []string{"dots", "duet", "minis", "spark"} {
		if recipes[id].Desktop != nil {
			t.Errorf("%s: reuse entry carries a desktop claim", id)
		}
	}
	if d := recipes["claude"].Desktop; d.LocalMCP != "yes" || d.Linux.Status != "beta" || d.Remote != "yes" {
		t.Errorf("claude desktop: %+v", d)
	}
	if d := recipes["gemini"].Desktop; d.Linux.Status != "none" || d.Linux.URL != "" || d.LocalMCP != "unknown" {
		t.Errorf("gemini desktop: %+v", d)
	}
	good := func() connectDesktop {
		return connectDesktop{
			App:      "App",
			MacOS:    &connectDesktopOS{Status: "available", URL: "https://example.test/mac"},
			Windows:  &connectDesktopOS{Status: "preview", URL: "https://example.test/win"},
			Linux:    &connectDesktopOS{Status: "none"},
			LocalMCP: "yes", Install: "Settings", Remote: "unknown",
			Verified: "docs 2026-12-01", Sources: []string{"https://example.test/docs"},
		}
	}
	if d := good(); d.validate() != nil {
		t.Fatalf("valid desktop entry refused: %v", d.validate())
	}
	for name, mutate := range map[string]func(*connectDesktop){
		"app":         func(d *connectDesktop) { d.App = " " },
		"missing os":  func(d *connectDesktop) { d.Linux = nil },
		"os status":   func(d *connectDesktop) { d.MacOS.Status = "soon" },
		"os url":      func(d *connectDesktop) { d.MacOS.URL = "" },
		"http url":    func(d *connectDesktop) { d.Windows.URL = "http://localhost/win" },
		"none url":    func(d *connectDesktop) { d.Linux.URL = "https://example.test/linux" },
		"local_mcp":   func(d *connectDesktop) { d.LocalMCP = "maybe" },
		"install":     func(d *connectDesktop) { d.Install = "" },
		"remote":      func(d *connectDesktop) { d.Remote = "" },
		"verified":    func(d *connectDesktop) { d.Verified = "2026-12-01" },
		"no source":   func(d *connectDesktop) { d.Sources = nil },
		"http source": func(d *connectDesktop) { d.Sources = []string{"http://example.test/docs"} },
	} {
		d := good()
		mutate(&d)
		if d.validate() == nil {
			t.Errorf("%s: invalid desktop entry accepted", name)
		}
	}
}

func TestGatewayConnectAutomation(t *testing.T) {
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	for id, r := range recipes {
		if r.Settings != "" && r.Reuse == "" && r.Automation == nil {
			t.Errorf("%s: settings recipe has no automation entry", id)
		}
	}
	if recipes["claude"].Automation.UI != "guide-only" || recipes["claude"].Browser {
		t.Error("claude must stay guide-only")
	}
	driven := `
x:
  title: X
  settings: https://settings.example/
  browser: true
  handoff: '#ok'
  automation: {ui: unknown, basis: not checked, verified: docs 2026-12-01}
  steps:
    - {instruction: Paste., field: '#u', value: endpoint}
    - {instruction: Approve.}
`
	if _, err := readConnectRecipes(driven); err == nil || !strings.Contains(err.Error(), "automation.ui allowed") {
		t.Errorf("browser recipe without allowed automation accepted: %v", err)
	}
	for name, bad := range map[string]connectAutomation{
		"ui":       {UI: "maybe", Basis: "b", Verified: "docs 2026-12-01"},
		"basis":    {UI: "allowed", Verified: "docs 2026-12-01"},
		"verified": {UI: "allowed", Basis: "b", Verified: "today"},
	} {
		bad := bad
		if err := bad.validate(); err == nil {
			t.Errorf("%s: invalid automation accepted", name)
		}
	}
}

func TestGatewayConnectInstallLinks(t *testing.T) {
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := connectOrigin + "/mcp"
	for id, prefix := range map[string]string{
		"vscode": "vscode:mcp/install?", "cursor": "cursor://anysphere.cursor-deeplink/mcp/install?",
		"goose": "goose://extension?", "lmstudio": "lmstudio://add_mcp?",
	} {
		r, ok := recipes[id]
		if !ok {
			t.Errorf("%s: missing", id)
			continue
		}
		link, err := r.installLinkFor(endpoint)
		if err != nil || !strings.HasPrefix(link, prefix) {
			t.Errorf("%s install link: %q %v", id, link, err)
		}
	}
	// VS Code JSON and Cursor base64 must decode back to the endpoint.
	vs, _ := recipes["vscode"].installLinkFor(endpoint)
	raw, err := url.QueryUnescape(strings.TrimPrefix(vs, "vscode:mcp/install?"))
	if err != nil || !strings.Contains(raw, endpoint) {
		t.Errorf("vscode decoded: %q %v", raw, err)
	}
	cu, _ := recipes["cursor"].installLinkFor(endpoint)
	q, _ := url.Parse(cu)
	dec, err := base64.StdEncoding.DecodeString(q.Query().Get("config"))
	if err != nil || !strings.Contains(string(dec), endpoint) {
		t.Errorf("cursor decoded: %q %v", dec, err)
	}
	if _, err := recipes["claude"].installLinkFor(endpoint); err == nil {
		t.Error("claude has no sanctioned install link and must refuse")
	}
	if _, err := (connectRecipe{InstallLink: "x://y?{bogus}"}).installLinkFor(endpoint); err == nil {
		t.Error("unknown placeholder accepted")
	}
	// CLI surface prints exactly the link.
	var out bytes.Buffer
	cmd := newConnectCmd(recipes, nil)
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"vscode", "--install-link"})
	if err := cmd.Execute(); err != nil || !strings.HasPrefix(out.String(), "vscode:mcp/install?") {
		t.Errorf("--install-link: %q %v", out.String(), err)
	}
}

// TestGatewayConnectRankedVendors covers the vendors Sprint 771 story P1 added to
// the catalog: each one must carry a route a person can actually follow — a
// settings page with human steps and the vendor's automation terms, or a CLI
// install that places the gateway endpoint — so a research entry cannot land
// without the one fact that makes it usable.
func TestGatewayConnectRankedVendors(t *testing.T) {
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"grok", "perplexity", "vscode", "cursor", "kiro", "cline", "qwen-code", "agy"} {
		r, ok := recipes[id]
		if !ok {
			t.Errorf("%s: missing from the catalog", id)
			continue
		}
		if r.Reference == "" {
			t.Errorf("%s: no vendor reference page", id)
		}
		switch {
		case r.Settings != "":
			if len(r.Steps) == 0 || r.Automation == nil {
				t.Errorf("%s: a settings recipe needs human steps and automation terms", id)
			}
		case r.CLI != nil:
			var placed bool
			for _, arg := range r.CLI.Argv {
				placed = placed || strings.Contains(arg, "{endpoint}")
			}
			if r.CLI.SettingsFile != "" {
				// The endpoint sits under the key the vendor's schema
				// declares (url, serverUrl, ...); the installer compares
				// under the entry's own keys.
				var keyed bool
				for _, v := range r.CLI.Entry {
					keyed = keyed || v == "{endpoint}"
				}
				if r.CLI.ServerMap == "" || !keyed {
					t.Errorf("%s: settings-file install must place the endpoint under a declared key", id)
				}
				placed = true
			}
			if !placed {
				t.Errorf("%s: CLI install never places the gateway endpoint", id)
			}
		default:
			t.Errorf("%s: no settings page and no CLI route", id)
		}
	}
	// Free-plan facts for the vendors whose plan terms this story established.
	for _, id := range []string{"grok", "perplexity", "vscode", "kiro", "opencode"} {
		if recipes[id].FreeTier == nil {
			t.Errorf("%s: researched vendor entry has no free_tier", id)
		}
	}
	if f := recipes["perplexity"].FreeTier; f == nil || f.Custom != "no" {
		t.Errorf("perplexity free tier: %+v", f)
	}
	if f := recipes["grok"].FreeTier; f == nil || f.Custom != "unknown" {
		t.Errorf("grok free tier must stay unknown until a vendor page says otherwise: %+v", f)
	}
}

// The launch templates behind the Shape button's "open in my assistant" are
// catalog data. A prefill parameter is on record only from a live check, and
// only a verified one reaches the Shape forms.
func TestGatewayConnectLaunchTemplates(t *testing.T) {
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	var launches int
	for id, r := range recipes {
		if r.Launch == nil {
			continue
		}
		launches++
		if r.Reuse == "" && r.Settings == "" {
			t.Errorf("%s: a launch entry needs a web assistant, and this client has no settings page", id)
		}
	}
	if launches == 0 {
		t.Fatal("the embedded catalog has no launch entry")
	}
	for _, l := range shapeLaunchers(recipes) {
		if len(l.Clients) == 0 || !strings.HasPrefix(l.URL, "https://") {
			t.Errorf("projected entry: %+v", l)
		}
	}

	ok := connectLaunch{URL: "https://assistant.example/new", Clients: []string{"Fixture"}, Prefill: "verified", Param: "q", Verified: "live 2026-12-02"}
	if err := ok.validate(); err != nil {
		t.Fatalf("a verified entry was refused: %v", err)
	}
	for name, edit := range map[string]func(*connectLaunch){
		"http url":                func(l *connectLaunch) { l.URL = "http://assistant.example/new" },
		"query in url":            func(l *connectLaunch) { l.URL = "https://assistant.example/new?q=x" },
		"no clients":              func(l *connectLaunch) { l.Clients = nil },
		"padded client":           func(l *connectLaunch) { l.Clients = []string{" Fixture"} },
		"unknown status":          func(l *connectLaunch) { l.Prefill = "probably" },
		"verified without param":  func(l *connectLaunch) { l.Param = "" },
		"param is not a name":     func(l *connectLaunch) { l.Param = "q=1&send" },
		"verified from docs":      func(l *connectLaunch) { l.Verified = "docs 2026-12-02" },
		"verified without a date": func(l *connectLaunch) { l.Verified = "" },
		"unsupported with param":  func(l *connectLaunch) { l.Prefill = "unsupported" },
		"unsupported, no date":    func(l *connectLaunch) { l.Prefill, l.Param, l.Verified = "unsupported", "", "" },
		"unchecked with param":    func(l *connectLaunch) { l.Prefill, l.Verified = "unchecked", "" },
		"unchecked with a date":   func(l *connectLaunch) { l.Prefill, l.Param = "unchecked", "" },
	} {
		bad := ok
		edit(&bad)
		if err := bad.validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}

	fixture := fakeConnectRecipes + `
  launch: {url: "https://guide.example/chat", clients: [Guide App], prefill: unsupported, verified: live 2026-12-02, note: the q parameter sends on arrival}
prefilled:
  title: Prefilled
  settings: https://prefilled.example/settings
  steps:
    - {instruction: Paste the MCP server URL.}
  launch: {url: "https://prefilled.example/new", clients: [Prefilled], prefill: verified, param: q, verified: live 2026-12-02}
pending:
  title: Pending
  settings: https://pending.example/settings
  steps:
    - {instruction: Paste the MCP server URL.}
  launch: {url: "https://pending.example/", clients: [Pending], prefill: unchecked}
`
	fake, err := readConnectRecipes(fixture)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, l := range shapeLaunchers(fake) {
		got[l.Clients[0]] = l.URL + " " + l.Prefill
	}
	want := map[string]string{"Guide App": "https://guide.example/chat ", "Prefilled": "https://prefilled.example/new q", "Pending": "https://pending.example/ "}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("projected %v, want %v: only a verified parameter is passed on", got, want)
	}
	// One client name opens one UI.
	if _, err := readConnectRecipes(strings.Replace(fixture, "clients: [Pending]", "clients: [prefilled]", 1)); err == nil || !strings.Contains(err.Error(), "also claimed") {
		t.Errorf("a client name claimed twice was accepted: %v", err)
	}

	// The owner's live check prints an address and opens nothing.
	check := func(args ...string) (string, string, error) {
		t.Helper()
		cmd := newConnectCmd(fake, func(context.Context, int) (connectBrowser, func(), error) {
			t.Fatal("--launch-check reached for the browser")
			return nil, nil, nil
		})
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs(args)
		err := cmd.Execute()
		return strings.TrimSpace(out.String()), errOut.String(), err
	}
	probe := url.QueryEscape(connectLaunchProbe)
	if out, hint, err := check("prefilled", "--launch-check"); err != nil || out != "https://prefilled.example/new?q="+probe || !strings.Contains(hint, "was not sent") {
		t.Errorf("recorded parameter: %q %q %v", out, hint, err)
	}
	if out, _, err := check("pending", "--launch-check"); err != nil || out != "https://pending.example/" {
		t.Errorf("no parameter on record: %q %v", out, err)
	}
	if out, _, err := check("pending", "--launch-check", "--prefill-param", "prompt"); err != nil || out != "https://pending.example/?prompt="+probe {
		t.Errorf("candidate parameter: %q %v", out, err)
	}
	if _, _, err := check("fixture", "--launch-check"); err == nil {
		t.Error("a client with no launch entry printed an address")
	}
}

// The embedded catalog reaches the Shape forms through pkg/meet: a request
// that waits for a client the catalog names carries that entry's address,
// and the message is in the address only for a verified parameter.
func TestGatewayConnectLaunchReachesShapeForms(t *testing.T) {
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	for id, r := range recipes {
		if r.Launch == nil {
			continue
		}
		req := &meet.ShapeRequest{ID: "r1", Room: "room-1", State: meet.ShapeOpen,
			To: meet.ShapeParty{Member: "member@example.test", Client: strings.ToUpper(r.Launch.Clients[0])}}
		l := meet.ShapeLaunchFor(req)
		if l == nil || !strings.HasPrefix(l.URL, r.Launch.URL) || !strings.Contains(l.Text, "room-1") || !strings.Contains(l.Text, "r1") {
			t.Errorf("%s: launch %+v", id, l)
			continue
		}
		if verified := r.Launch.Prefill == "verified"; l.Prefilled != verified || (!verified && l.URL != r.Launch.URL) {
			t.Errorf("%s: prefill %s but the form was told prefilled=%v at %s", id, r.Launch.Prefill, l.Prefilled, l.URL)
		}
	}
	if l := meet.ShapeLaunchFor(&meet.ShapeRequest{ID: "r1", Room: "room-1", State: meet.ShapeOpen,
		To: meet.ShapeParty{Member: "member@example.test", Client: "a client the catalog does not name"}}); l != nil {
		t.Errorf("an unknown client got a launch: %+v", l)
	}
}
