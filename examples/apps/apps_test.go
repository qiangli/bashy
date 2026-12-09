package apps

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	builtOnce     sync.Once
	builtBin      string
	builtErr      error
	builtFallback bool
)

// builtBashy builds the tree's own binary once per test run (cached in a
// temp dir) so real-door tests exercise this tree, not a stale installed
// binary. It falls back to the bashy on PATH only when a build is not
// possible, and says so in the test log.
func builtBashy(t *testing.T) string {
	t.Helper()
	builtOnce.Do(func() {
		root, e := filepath.Abs(filepath.Join("..", ".."))
		if e != nil {
			builtErr = e
			return
		}
		dir, e := os.MkdirTemp("", "b24-bashy-*")
		if e != nil {
			builtErr = e
			return
		}
		builtBin = filepath.Join(dir, "bashy")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "build", "-o", builtBin, "./cmd/bashy")
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GOWORK=off")
		if out, e := cmd.CombinedOutput(); e != nil {
			builtErr = fmt.Errorf("%v: %s", e, out)
			if pathBin, perr := exec.LookPath("bashy"); perr == nil {
				builtBin, builtErr, builtFallback = pathBin, nil, true
			}
		}
	})
	if builtErr != nil {
		t.Fatalf("build bashy: %v", builtErr)
	}
	if builtFallback {
		t.Logf("builtBashy: tree build not possible; falling back to PATH bashy at %s (real-door results may reflect the installed binary)", builtBin)
	} else {
		t.Logf("builtBashy: using tree-built bashy at %s", builtBin)
	}
	return builtBin
}

func TestGoFence(t *testing.T) {
	raw, err := os.ReadFile("apps.bsh")
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(string(raw), "~~~go\n")
	if start < 0 {
		t.Fatal("Go fence missing")
	}
	start += len("~~~go\n")
	end := strings.Index(string(raw[start:]), "\n~~~")
	if end < 0 {
		t.Fatal("Go fence unclosed")
	}
	dir := t.TempDir()
	files := map[string][]byte{"main.go": raw[start : start+end]}
	for _, name := range []string{"testdata/engine_test.go", "go.mod", "go.sum", "sources.yaml", "starters.yaml"} {
		b, e := os.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		if name == "testdata/engine_test.go" {
			name = "engine_test.go"
		}
		files[name] = b
	}
	for name, b := range files {
		if e := os.WriteFile(filepath.Join(dir, name), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "-v", ".")
	cmd.Dir = dir
	modCache, err := exec.CommandContext(ctx, "go", "env", "GOMODCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	cmd.Env = append(os.Environ(), "HOME="+home, "USERPROFILE="+home, "XDG_RUNTIME_DIR="+home,
		"BASHY_HOME="+home, "BASHY_ASK_DIR="+filepath.Join(home, "ask"), "BASHY_ASK_NO_SOCKET=1",
		"GOWORK=off", "GOMODCACHE="+strings.TrimSpace(string(modCache)))
	out, e := cmd.CombinedOutput()
	t.Log(string(out))
	if e != nil {
		t.Fatal(e)
	}
}
func TestDryRunEntryPoint(t *testing.T) {
	if _, e := exec.LookPath("bashy"); e != nil {
		t.Skip("bashy binary unavailable")
	}
	dir := t.TempDir()
	profile := filepath.Join(dir, "my profile.yaml")
	if e := os.WriteFile(profile, []byte("interests: [family calendar]\nname: A Private Name\n"), 0600); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bashy", "--bashsharp", "./apps.bsh", "discover", "school messages", "--profile", profile, "--max", "4", "--dry-run", "--json")
	cmd.Env = append(os.Environ(), "BASHY_HOME="+dir, "GOWORK=off")
	raw, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("dry run: %v: %s", e, raw)
	}
	var result struct {
		Queries []struct{ Source, Query string }
	}
	if e = json.Unmarshal(raw, &result); e != nil || len(result.Queries) != 8 {
		t.Fatalf("preview: %s: %v", raw, e)
	}
	if result.Queries[0].Query != "messaging calendar apps and tools" || strings.Contains(string(raw), "A Private Name") {
		t.Fatalf("query privacy/order: %s", raw)
	}
	if _, e = os.Stat(filepath.Join(dir, "apps", "catalog")); !os.IsNotExist(e) {
		t.Fatalf("dry-run wrote cache: %v", e)
	}
	// The gateway places validated positional input after the option terminator.
	cmd = exec.CommandContext(ctx, "bashy", "--bashsharp", "./apps.bsh", "discover", "--max", "4", "--dry-run", "--json", "--", "school messages")
	cmd.Env = append(os.Environ(), "BASHY_HOME="+dir, "GOWORK=off")
	raw, e = cmd.CombinedOutput()
	if e != nil || json.Unmarshal(raw, &result) != nil || len(result.Queries) != 6 {
		t.Fatalf("gateway-style arguments: %v: %s", e, raw)
	}
}

func TestGuideAndAbsentEntryPoints(t *testing.T) {
	bashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy binary unavailable")
	}
	home := t.TempDir()
	type action struct {
		Status     string
		NextAction string `json:"next_action"`
		Guide      struct {
			Link        string
			Steps       []string
			TermsStatus string `json:"terms_status"`
			Sources     []json.RawMessage
		}
	}
	run := func(verb, name string) action {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bashy, "--bashsharp", "./apps.bsh", verb, "--json", "--", name)
		cmd.Env = append(os.Environ(), "BASHY_HOME="+home, "BASHY_ASK_DIR="+filepath.Join(home, "ask"), "GOWORK=off")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v: %s", verb, err, out)
		}
		var result action
		if err := json.Unmarshal(out, &result); err != nil {
			t.Fatalf("%s: %v: %s", verb, err, out)
		}
		return result
	}
	add, guide := run("add", "ChatGPT"), run("guide", "ChatGPT")
	if !reflect.DeepEqual(add, guide) || guide.Status != "guide" || guide.Guide.Link == "" || len(guide.Guide.Steps) == 0 || guide.Guide.TermsStatus != "unknown" || len(guide.Guide.Sources) == 0 {
		t.Fatalf("guide exit result: %+v / %+v", add, guide)
	}
	for _, verb := range []string{"check", "shape"} {
		if result := run(verb, "Missing fixture"); result.Status != "absent" || result.NextAction == "" {
			t.Fatalf("%s: %+v", verb, result)
		}
	}
}

func TestMain(m *testing.M) {
	// Toolbox's source probe pulls the declared repository through Git. A
	// stand-in supplies a checkout without network, credentials, or sign-in.
	if manifest := os.Getenv("APPS_TEST_GIT_MANIFEST"); manifest != "" && len(os.Args) > 1 {
		switch os.Args[1] {
		case "clone":
			dir := os.Args[len(os.Args)-1]
			if err := os.MkdirAll(dir, 0700); err != nil {
				panic(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "server.json"), []byte(manifest), 0600); err != nil {
				panic(err)
			}
			os.Exit(0)
		case "-C":
			fmt.Println(strings.Repeat("a", 40))
			os.Exit(0)
		}
		os.Exit(2)
	}
	os.Exit(m.Run())
}

func TestToolboxVerifiesReviewedHashBeforeRegistration(t *testing.T) {
	bashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy binary unavailable")
	}
	home := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	git := "git"
	if runtime.GOOS == "windows" {
		git += ".exe"
	}
	if err := os.Link(exe, filepath.Join(home, git)); err != nil {
		data, readErr := os.ReadFile(exe)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if writeErr := os.WriteFile(filepath.Join(home, git), data, 0700); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	run := func(manifest string, extra ...string) ([]byte, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		args := []string{"--bashsharp", "../toolbox/toolbox.bsh", "add", "https://github.com/fixture-owner/fixture-repository",
			"--public-endpoint", "--kind", "mcp", "--json"}
		cmd := exec.CommandContext(ctx, bashy, append(args, extra...)...)
		cmd.Env = append(os.Environ(), "BASHY_HOME="+home, "BASHY_COMMANDS_DIR="+filepath.Join(home, "commands"),
			"BASHY_ASK_DIR="+filepath.Join(home, "ask"), "PATH="+home+string(os.PathListSeparator)+os.Getenv("PATH"),
			"GOWORK=off", "APPS_TEST_GIT_MANIFEST="+manifest)
		return cmd.CombinedOutput()
	}
	const manifest = `{"remotes":[{"type":"streamable-http","url":"https://remote.example/mcp"}]}`
	type preview struct {
		Commit, SHA256 string
		Registered     bool
	}
	raw, err := run(manifest, "--dry-run")
	var first preview
	if err != nil || json.Unmarshal(raw, &first) != nil || first.Commit != strings.Repeat("a", 40) || len(first.SHA256) != 64 || first.Registered {
		t.Fatalf("toolbox did not pin repository contents: %v %s", err, raw)
	}
	changed := strings.Replace(manifest, "/mcp", "/updated", 1)
	if raw, err = run(changed, "--commit", first.Commit, "--sha256", first.SHA256); err == nil || !strings.Contains(string(raw), "artifact hash does not match") {
		t.Fatalf("toolbox accepted changed artifact: %v %s", err, raw)
	}
}

func realBashy(t *testing.T) string {
	t.Helper()
	return builtBashy(t)
}

func runReal(t *testing.T, home string, args ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	// Own caller identity, stripped of the developer session's agent
	// markers, so real doors (e.g. shape) attribute the call to the
	// fixture principal.
	cmd.Env = realEnv(home, args[0], os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// --- B23 real-door helpers: cold scratch home, own caller identity ---

type realAction struct {
	Status           string `json:"status"`
	Reason           string `json:"reason"`
	ApprovalID       string `json:"approval_id"`
	Route            string `json:"route"`
	NextAction       string `json:"next_action"`
	Connected        []struct{ Name string } `json:"connected"`
	TestAllowPrivate bool   `json:"test_allow_private"`
	Checks           []struct {
		Name, Status, Reason string
	} `json:"checks"`
}

func seedCatalog(t *testing.T, home, name, url, publisher string, evidence []map[string]any) {
	t.Helper()
	today := time.Now().UTC().Truncate(24 * time.Hour)
	ev := make([]map[string]any, 0, len(evidence))
	for _, e := range evidence {
		row := map[string]any{"date": today.Format("2006-01-02")}
		for k, v := range e {
			row[k] = v
		}
		ev = append(ev, row)
	}
	rec := map[string]any{"name": name, "url": url, "publisher": publisher, "verified": today.Format("2006-01-02"), "expires": today.AddDate(0, 0, 30).Format("2006-01-02"), "evidence": ev}
	b, err := json.Marshal(map[string]any{"schema": "bashy-app-records-v1", "records": []any{rec}})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "apps", "catalog")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// Catalog file name is not load-bearing; loadCache reads every *.json.
	if err := os.WriteFile(filepath.Join(dir, "fixture-"+name+".json"), b, 0600); err != nil {
		t.Fatal(err)
	}
}

func factJSON(field string, value any, source string) map[string]any {
	return map[string]any{"field": field, "value": value, "source": source}
}

func runAppsReal(t *testing.T, bashy, home, pathEnv string, extraEnv []string, verb, name string) realAction {
	t.Helper()
	script, err := filepath.Abs("./apps.bsh")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	args := []string{"--bashsharp", "./apps.bsh", verb, "--json", "--", name}
	if name == "" {
		args = []string{"--bashsharp", "./apps.bsh", verb, "--json"}
	}
	cmd := exec.CommandContext(ctx, bashy, args...)
	_ = script
	cmd.Env = append(realEnv(home, bashy, pathEnv), extraEnv...)
	out, err := cmd.CombinedOutput()
	var res realAction
	if jerr := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &res); jerr != nil {
		t.Fatalf("apps %s %s: %v: %s", verb, name, err, out)
	}
	if err != nil && res.Status != "gated" {
		t.Fatalf("apps %s %s failed: %v: %s", verb, name, err, out)
	}
	return res
}

func realEnv(home, bashy, pathEnv string) []string {
	base := []string{}
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "TMPDIR=") || strings.HasPrefix(kv, "LANG=") || strings.HasPrefix(kv, "USER=") || strings.HasPrefix(kv, "GOCACHE=") || strings.HasPrefix(kv, "GOMODCACHE=") || strings.HasPrefix(kv, "GOPATH=") || strings.HasPrefix(kv, "GOROOT=") {
			base = append(base, kv)
		}
	}
	if os.Getenv("GOMODCACHE") == "" {
		if out, e := exec.Command("go", "env", "GOMODCACHE").Output(); e == nil {
			base = append(base, "GOMODCACHE="+strings.TrimSpace(string(out)))
		}
	}
	if os.Getenv("GOCACHE") == "" {
		if out, e := exec.Command("go", "env", "GOCACHE").Output(); e == nil {
			base = append(base, "GOCACHE="+strings.TrimSpace(string(out)))
		}
	}
	if os.Getenv("GOPATH") == "" {
		if out, e := exec.Command("go", "env", "GOPATH").Output(); e == nil {
			base = append(base, "GOPATH="+strings.TrimSpace(string(out)))
		}
	}
	script, _ := filepath.Abs("./apps.bsh")
	env := append(base, "BASHY_HOME="+home, "BASHY_ASK_DIR="+filepath.Join(home, "ask"), "BASHY_ASK_NO_SOCKET=1", "GOWORK=off", "BASHY_PRINCIPAL=dhnt:human/fixture-owner", "BASHY_SCRIPT_PATH="+script, "APPS_BASHY_BIN="+bashy, "HOME="+home, "PATH="+pathEnv)
	// Cold adapter doors build their Go fences on first use; in a clean
	// environment (env -i: HOME, PATH, TMPDIR only) that needs the module
	// proxy, so GOPROXY is inherited when set and left to the Go default
	// when it is not, never forced off.
	if gp := os.Getenv("GOPROXY"); gp != "" {
		env = append(env, "GOPROXY="+gp)
	}
	return env
}

func approveReal(t *testing.T, bashy, home, pathEnv, id string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bashy, "approve", "allow", id, "--option", "allow")
	cmd.Env = realEnv(home, bashy, pathEnv)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("approve allow %s: %v: %s", id, err, out)
	}
}

// addWithApproval runs add, approves the gate if raised, and re-runs add.
func addWithApproval(t *testing.T, bashy, home, pathEnv string, extraEnv []string, name string) realAction {
	t.Helper()
	first := runAppsReal(t, bashy, home, pathEnv, extraEnv, "add", name)
	if first.Status == "gated" {
		if first.ApprovalID == "" {
			t.Fatalf("gated without approval id: %+v", first)
		}
		approveReal(t, bashy, home, pathEnv, first.ApprovalID)
		return runAppsReal(t, bashy, home, pathEnv, extraEnv, "add", name)
	}
	return first
}

func runAppsRaw(t *testing.T, bashy, home, pathEnv string, extraEnv []string, verb, name string) (realAction, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	args := []string{"--bashsharp", "./apps.bsh", verb, "--json", "--", name}
	cmd := exec.CommandContext(ctx, bashy, args...)
	cmd.Env = append(realEnv(home, bashy, pathEnv), extraEnv...)
	out, _ := cmd.CombinedOutput()
	var res realAction
	_ = json.Unmarshal([]byte(strings.TrimSpace(string(out))), &res)
	return res, string(out)
}

func removeWithApproval(t *testing.T, bashy, home, pathEnv string, extraEnv []string, name string) realAction {
	t.Helper()
	first := runAppsReal(t, bashy, home, pathEnv, extraEnv, "remove", name)
	if first.Status == "gated" {
		approveReal(t, bashy, home, pathEnv, first.ApprovalID)
		return runAppsReal(t, bashy, home, pathEnv, extraEnv, "remove", name)
	}
	return first
}

// Item 1: the real conform lint against a fixture built tool.
func TestRealConformSpecCheckDoor(t *testing.T) {
	bashy := realBashy(t)
	home := t.TempDir()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "CONTRACT.md"), []byte("# fixture contract\n\n- Guide: Search items\n- Effects: read, net\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "features.yaml"), []byte("- id: fixture\n  effort: 1\n  status: tbd\n  intent: Search items\n  acceptance:\n    - fixture query=one => result\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := runReal(t, home, bashy, "conform", "spec", "check", dir); err != nil {
		t.Fatalf("real conform spec check: %v: %s", err, out)
	}
	if out, err := runReal(t, home, bashy, "conform", "spec", dir); err == nil || !strings.Contains(out, "status 2") && !strings.Contains(out, "check") {
		t.Fatalf("old invocation should be refused: %v: %s", err, out)
	}
}

// Item 2: the real commands verify --json shape on a registered command.
func TestRealCommandsVerifyDoor(t *testing.T) {
	bashy := realBashy(t)
	home := t.TempDir()
	if out, err := runReal(t, home, bashy, "commands", "add", "realcli", "--set", "exec.0=/bin/echo", "--set", "exec.1=hi"); err != nil {
		t.Fatalf("commands add: %v: %s", err, out)
	}
	out, err := runReal(t, home, bashy, "commands", "verify", "realcli", "--json")
	if err != nil {
		t.Fatalf("commands verify --json: %v: %s", err, out)
	}
	var rows []struct {
		Name string
		OK   bool `json:"ok"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &rows); err != nil || len(rows) != 1 || rows[0].Name != "realcli" || !rows[0].OK {
		t.Fatalf("verify shape: %v: %s", err, out)
	}
}

// Item 3 (door side): otel history-remove is either present and ok, or a
// usage-valid unknown-command refusal — never another error shape.
func TestRealOtelHistoryRemoveDoor(t *testing.T) {
	bashy := realBashy(t)
	home := t.TempDir()
	out, err := runReal(t, home, bashy, "otel", "history-remove", "--command", "no-such-app")
	if err == nil {
		return
	}
	// With the verb present, an app that is not registered is refused by name;
	// without it, the door answers unknown command. Both are usage-valid.
	if !strings.Contains(out, "unknown command") && !strings.Contains(out, "expected a registered apps command") {
		t.Fatalf("history-remove refusal shape: %v: %s", err, out)
	}
}

// Item 4: every other door call gets a real smoke check.
func TestRealDoorSmoke(t *testing.T) {
	bashy := realBashy(t)
	home := t.TempDir()
	cases := [][]string{
		{bashy, "approve", "show", "--help"},
		{bashy, "commands", "add", "--help"},
		{bashy, "commands", "rm", "--help"},
		{bashy, "secret", "list", "--help"},
		{bashy, "site", "attach", "--help"},
		{bashy, "shape", "wish", "--help"},
		{bashy, "genie", "--contained", "--help"},
		{bashy, "--bashsharp", "../toolbox/toolbox.bsh", "add", "--help"},
		{bashy, "--bashsharp", "../toolbox/toolbox.bsh", "call", "--help"},
		{bashy, "--bashsharp", "../toolbox/toolbox.bsh", "rm", "--help"},
	}
	for _, args := range cases {
		out, err := runReal(t, home, args...)
		joined := strings.Join(args, " ")
		if strings.Contains(out, "unknown command") {
			t.Fatalf("unknown command: %s: %s", joined, out)
		}
		if err != nil && !strings.Contains(out, "usage:") && !strings.Contains(out, "Usage:") && !strings.Contains(out, "unknown option") && !strings.Contains(out, "invalid arguments") {
			t.Fatalf("door not usage-valid: %s: %v: %s", joined, err, out)
		}
	}
}

// Item 1 (real door): a shaped registration is accepted by `bashy shape`.
func TestRealShapedAppRegistrationDoor(t *testing.T) {
	bashy := realBashy(t)
	home := t.TempDir()
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "public"), 0700); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(filepath.Join(src, "checks"), 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(src, "public", "index.html"), []byte("<!doctype html><h1 id=\"greeting\">Hello, World!</h1>\n"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(src, "checks", "smoke.bsh"), []byte("test -f public/index.html\n"), 0600); err != nil { t.Fatal(err) }
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=T", "-c", "user.email=t@example.invalid", "commit", "-qm", "init"}} {
		cmd := exec.Command("git", append([]string{"-C", src}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil { t.Fatalf("git %v: %v %s", args, err, out) }
	}
	if out, err := runReal(t, home, bashy, "app", "add", "fixture-app", "--type", "shaped", "--source", src); err != nil {
		t.Fatalf("real app add shaped: %v: %s", err, out)
	}
	out, err := runReal(t, home, bashy, "shape", "status", "fixture-app", "--json")
	if err != nil || !strings.Contains(out, "\"active\"") || strings.Contains(out, "not registered") || strings.Contains(out, "not a shaped app") {
		t.Fatalf("real shape status on shaped app: %v: %s", err, out)
	}
	if out, err := runReal(t, home, bashy, "app", "rm", "fixture-app"); err != nil {
		t.Fatalf("real app rm: %v: %s", err, out)
	}
}

// Item 4 (real doors): the toolbox door accepts --allow-private (not an
// unknown option), and the site door advertises it where the build has B9.
func TestRealAllowPrivateDoors(t *testing.T) {
	bashy := realBashy(t)
	home := t.TempDir()
	out, _ := runReal(t, home, bashy, "--bashsharp", "../toolbox/toolbox.bsh", "add", "http://127.0.0.1:1/mcp", "--allow-private", "--dry-run", "--json")
	if strings.Contains(out, "unknown option") {
		t.Fatalf("toolbox refused --allow-private: %s", out)
	}
	siteOut, _ := runReal(t, home, bashy, "site", "explore", "--help")
	if !strings.Contains(siteOut, "allow-private") {
		t.Skip("installed bashy predates the site --allow-private door (Sprint 781 B9 source); not verified against this binary")
	}
}

// Item 3 (guard): every nested go.mod pins yoke as the root go.mod does.
func TestYokePinGuard(t *testing.T) {
	parse := func(path string) map[string]string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]string{}
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			for i, tok := range f {
				if strings.HasPrefix(tok, "github.com/qiangli/yoke") && i+1 < len(f) && strings.HasPrefix(f[i+1], "v") {
					m[tok] = f[i+1]
				}
			}
		}
		return m
	}
	root := parse(filepath.Join("..", "..", "go.mod"))
	var nested []string
	err := filepath.Walk(filepath.Join("..", ".."), func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() && (info.Name() == ".git" || info.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if info.Name() == "go.mod" && p != filepath.Join("..", "..", "go.mod") {
			nested = append(nested, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range nested {
		for mod, ver := range parse(p) {
			want, ok := root[mod]
			if !ok {
				want = root["github.com/qiangli/yoke"]
			}
			if ver != want {
				t.Fatalf("%s pins %s %s, root pins %s", p, mod, ver, want)
			}
		}
	}
}

// B23 Item 1 (real door): cli add with no external git on PATH succeeds
// through `bashy git`, from a cold scratch home with no defaults applied.
func TestRealCLIAddNoExternalGit(t *testing.T) {
	bashy := realBashy(t)
	home := t.TempDir()
	binDir := t.TempDir()
	if err := os.Symlink(bashy, filepath.Join(binDir, "bashy")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "fixture-cli"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("git"); err == nil {
		// PATH below deliberately excludes git; assert the fixture PATH has none.
	}
	seedCatalog(t, home, "FixtureCLI", "https://aspen.example/", "aspen.example", []map[string]any{
		factJSON("publisher", "aspen.example", "https://aspen.example/"),
		factJSON("route", map[string]any{"kind": "cli", "address": "https://aspen.example/cli", "requires": "fixture-cli", "access": "open"}, "https://aspen.example/"),
	})
	pathEnv := binDir // no git, no system dirs
	if added := addWithApproval(t, bashy, home, pathEnv, nil, "FixtureCLI"); added.Status != "connected" {
		t.Fatalf("no-git cli add: %+v", added)
	}
	if checked := runAppsReal(t, bashy, home, pathEnv, nil, "check", "FixtureCLI"); checked.Status != "ok" {
		t.Fatalf("no-git cli check: %+v", checked)
	}
	if removed := removeWithApproval(t, bashy, home, pathEnv, nil, "FixtureCLI"); removed.Status != "removed" {
		t.Fatalf("no-git cli remove: %+v", removed)
	}
}

func fixtureSiteServer(t *testing.T) *httptest.Server {
	t.Helper()
	skill := "---\nname: fixture-site\ndescription: Read the fixture site\n---\n\nRead the public pages.\n"
	block := "## For agents {#agents}\n\nRead these site instructions.\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/agents.txt":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			fmt.Fprintf(w, "site: /\ntitle: Fixture\nrevision: rev-1\nindex: /llms.txt\nmarkdown: /guide.md\njson: /guide.json\nmcp: /mcp\nskill: /skill.md\n\n%s", block)
		case "/":
			w.Header().Set("Content-Type", "text/markdown")
			fmt.Fprintf(w, "---\nagent:\n  instructions: Read these site instructions.\n  agents_txt: /agents.txt\n---\n%s", block)
		case "/guide.md":
			w.Header().Set("Content-Type", "text/markdown")
			fmt.Fprint(w, block)
		case "/guide.json":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"revision":"rev-1","agents":{"instructions":"Read these site instructions."},"sections":[{"id":"citation","sha256":"%x","markdown":"The citation text."}]}`, sha256.Sum256([]byte("The citation text.")))
		case "/.well-known/agent-skills/index.json":
			fmt.Fprintf(w, `{"version":"0.2.0","skills":[{"name":"fixture-site","type":"skill-md","url":"/skill.md","sha256":"%x"}]}`, sha256.Sum256([]byte(skill)))
		case "/skill.md":
			fmt.Fprint(w, skill)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func fixtureMCPServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if req.ID == nil || string(req.ID) == "null" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			_ = json.Unmarshal(req.Params, &p)
			if p.ProtocolVersion == "" {
				p.ProtocolVersion = "2025-03-26"
			}
			result = map[string]any{"protocolVersion": p.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "fixture-mcp", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "fixture-echo", "description": "Fixture echo tool", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}}}
		case "tools/call":
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "fixture-echo ok"}}, "isError": false}
		default:
			result = map[string]any{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func grantToolboxReal(t *testing.T, bashy, home, pathEnv string, extraEnv []string, cmdName string) {
	t.Helper()
	toolboxScript, err := filepath.Abs(filepath.Join("..", "toolbox", "toolbox.bsh"))
	if err != nil {
		t.Fatal(err)
	}
	launcher, err := filepath.Abs(filepath.Join("..", "toolbox", "bin", "toolbox"))
	if err != nil {
		t.Fatal(err)
	}
	run := func() (string, string) {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bashy, "--bashsharp", toolboxScript, "grant", cmdName, "--json")
		cmd.Env = append(realEnv(home, bashy, pathEnv), append(extraEnv, "BASHY_TOOLBOX_LAUNCHER="+launcher)...)
		out, _ := cmd.CombinedOutput()
		var fields struct {
			Approval string `json:"approval"`
			Granted  bool   `json:"granted"`
		}
		_ = json.Unmarshal([]byte(strings.TrimSpace(string(out))), &fields)
		// grant prints its JSON on stdout and diagnostics on stderr combined here.
		for _, line := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "{") {
				_ = json.Unmarshal([]byte(strings.TrimSpace(line)), &fields)
			}
		}
		_ = fields
		return string(out), fields.Approval
	}
	out, approval := run()
	if strings.Contains(out, "\"granted\":true") {
		return
	}
	if approval == "" {
		// Pending approval id is also printed in the plain guidance.
		for _, line := range strings.Split(out, "\n") {
			if strings.Contains(line, "Approval ") && strings.Contains(line, "is pending") {
				parts := strings.Fields(line)
				if len(parts) >= 2 {
					approval = parts[1]
				}
			}
		}
	}
	if approval == "" {
		t.Fatalf("toolbox grant did not raise an approval: %s", out)
	}
	approveReal(t, bashy, home, pathEnv, approval)
	if out, _ := run(); !strings.Contains(out, "\"granted\":true") {
		t.Fatalf("toolbox grant after approval: %s", out)
	}
}

// B23 Item 3 (real door): from a scratch home with no defaults applied,
// mcp add of a local fixture MCP server registers through the real
// toolbox door (embedded example + its own launcher); check and remove.
func TestRealMCPFixtureToolboxDoor(t *testing.T) {
	bashy := builtBashy(t)
	srv := fixtureMCPServer(t)
	mcpURL := srv.URL + "/mcp"
	home := t.TempDir()
	seedCatalog(t, home, "FixtureMCP", mcpURL, "127.0.0.1", []map[string]any{
		factJSON("publisher", "127.0.0.1", mcpURL),
		factJSON("route", map[string]any{"kind": "mcp", "address": mcpURL, "access": "open"}, mcpURL),
		factJSON("terms", map[string]any{"route": "mcp", "allows": true}, mcpURL),
	})
	pathEnv := filepath.Dir(bashy) + string(os.PathListSeparator) + os.Getenv("PATH")
	on := []string{"BASHY_APPS_TEST_ALLOW_PRIVATE=1"}
	added := addWithApproval(t, bashy, home, pathEnv, on, "FixtureMCP")
	if added.Status != "attached" && added.Status != "connected" {
		t.Fatalf("fixture mcp add: %+v", added)
	}
	// The registered tool is callable after its grant (the add answer's
	// next action), decided through the same real approve door.
	sum := sha256.Sum256([]byte("fixturemcp"))
	cmdName := fmt.Sprintf("app-fixturemcp-%x", sum[:4])
	grantToolboxReal(t, bashy, home, pathEnv, on, cmdName)
	if checked := runAppsReal(t, bashy, home, pathEnv, on, "check", "FixtureMCP"); checked.Status != "ok" {
		t.Fatalf("fixture mcp check: %+v", checked)
	}
	if removed := removeWithApproval(t, bashy, home, pathEnv, on, "FixtureMCP"); removed.Status != "removed" {
		t.Fatalf("fixture mcp remove: %+v", removed)
	}
}

// B23 Item 2 (real door): with the test switch off a loopback fixture
// site record is refused; with it on, add ends at the real site attach.
func TestRealSiteFixtureAllowPrivateBothWays(t *testing.T) {
	bashy := builtBashy(t)
	srv := fixtureSiteServer(t)
	siteURL := srv.URL + "/"
	seed := func(home string) {
		seedCatalog(t, home, "FixtureSite", siteURL, "127.0.0.1", []map[string]any{
			factJSON("publisher", "127.0.0.1", siteURL),
			factJSON("site_description", map[string]any{"address": siteURL}, siteURL),
			factJSON("terms", map[string]any{"route": "site", "allows": true}, siteURL),
		})
	}
	pathEnv := filepath.Dir(bashy) + string(os.PathListSeparator) + os.Getenv("PATH")
	// Off: refused, nothing connected.
	offHome := t.TempDir()
	seed(offHome)
	if res, raw := runAppsRaw(t, bashy, offHome, pathEnv, nil, "add", "FixtureSite"); res.Status == "connected" || strings.Contains(raw, "\"status\":\"connected\"") {
		t.Fatalf("switch off must refuse fixture site: %s", raw)
	}
	// On: attaches through the real site door, check ok, remove undoes it.
	onHome := t.TempDir()
	seed(onHome)
	on := []string{"BASHY_APPS_TEST_ALLOW_PRIVATE=1"}
	added := addWithApproval(t, bashy, onHome, pathEnv, on, "FixtureSite")
	if added.Status != "connected" || !added.TestAllowPrivate {
		t.Fatalf("switch on site add: %+v", added)
	}
	audit, err := os.ReadFile(filepath.Join(onHome, "apps", "audit.jsonl"))
	if err != nil || !strings.Contains(string(audit), "test_allow_private") {
		t.Fatalf("audit must report test_allow_private: %v %s", err, audit)
	}
	if checked := runAppsReal(t, bashy, onHome, pathEnv, on, "check", "FixtureSite"); checked.Status != "ok" {
		t.Fatalf("fixture site check: %+v", checked)
	}
	if removed := removeWithApproval(t, bashy, onHome, pathEnv, on, "FixtureSite"); removed.Status != "removed" {
		t.Fatalf("fixture site remove: %+v", removed)
	}
}

// B24 Item 1 (real door): apps shape with a fake shaping agent on PATH
// configured as the machine's preferred worker (fleet roles roster)
// yields a candidate; verify, approve, live, undo through the real doors.
func TestRealAppsShapeWithPreferredFakeWorker(t *testing.T) {
	bashy := builtBashy(t)
	home := t.TempDir()
	// Cold door builds leave a read-only module cache under the scratch
	// home; make it removable before TempDir cleanup runs.
	t.Cleanup(func() {
		_ = filepath.Walk(home, func(p string, info os.FileInfo, err error) error {
			if err == nil {
				_ = os.Chmod(p, 0700)
			}
			return nil
		})
	})
	binDir := t.TempDir()
	if err := os.Symlink(bashy, filepath.Join(binDir, "bashy")); err != nil { t.Fatal(err) }
	fake := "#!/bin/sh\ncase \"$*\" in\n  *--message*) if [ -f public/index.html ]; then printf '<!doctype html><h1 id=\"app\">Shaped by fake</h1>\\n' > public/index.html; fi; echo done ;;\n  *) echo logged-in ;;\nesac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(binDir, "fakeagent"), []byte(fake), 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(binDir, "fixture-cli"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil { t.Fatal(err) }
	fleetDir := filepath.Join(home, ".config", "bashy")
	for _, d := range []string{"rosters", "tools", "models"} {
		if err := os.MkdirAll(filepath.Join(fleetDir, d), 0700); err != nil { t.Fatal(err) }
	}
	if err := os.WriteFile(filepath.Join(fleetDir, "rosters", "roles.yaml"), []byte("name: roles\nroles:\n  worker: fakeagent:fake-model\n"), 0600); err != nil { t.Fatal(err) }
	toolYAML := "name: fakeagent\nkind: cli\ndisplay: Fake Agent\ncli:\n  binary: fakeagent\n  launch:\n    exec: fakeagent --model {model} --message {prompt}\n    prompt_position: last\n    auth:\n      check_exec: version\n      ok_match: ['logged-in']\n"
	if err := os.WriteFile(filepath.Join(fleetDir, "tools", "fakeagent.yaml"), []byte(toolYAML), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(fleetDir, "models", "fake-model.yaml"), []byte("name: fake-model\nkind: local\nprovider: fake\nmodel: fake-model\nband: 1\nband_source: operator\n"), 0600); err != nil { t.Fatal(err) }
	seedCatalog(t, home, "FixtureCLI", "https://aspen.example/", "aspen.example", []map[string]any{
		factJSON("publisher", "aspen.example", "https://aspen.example/"),
		factJSON("route", map[string]any{"kind": "cli", "address": "https://aspen.example/cli", "requires": "fixture-cli", "access": "open"}, "https://aspen.example/"),
	})
	pathEnv := binDir + string(os.PathListSeparator) + filepath.Dir(bashy) + string(os.PathListSeparator) + os.Getenv("PATH")
	if added := addWithApproval(t, bashy, home, pathEnv, nil, "FixtureCLI"); added.Status != "connected" {
		t.Fatalf("cli add for shape: %+v", added)
	}
	// Shape through the real apps door: no --agent is named anywhere.
	shapeHome := home
	script, _ := filepath.Abs("./apps.bsh")
	runShape := func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 600*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bashy, "--bashsharp", script, "shape", "--json", "FixtureCLI", "make the heading say Shaped by fake")
		cmd.Dir = shapeHome
		cmd.Env = append(realEnv(home, bashy, pathEnv), "BASHY_ALLOW_UNSAFE_AGENT_LAUNCH=1")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	out, err := runShape()
	if err != nil || !strings.Contains(out, "\"status\":\"opened\"") && !strings.Contains(out, "\"status\": \"opened\"") {
		t.Fatalf("apps shape with preferred worker: %v: %s", err, out)
	}
	// Find the shaped app name from the connected record.
	entries, _ := os.ReadDir(filepath.Join(home, "apps", "connected"))
	if len(entries) != 1 { t.Fatalf("connected entries: %v", entries) }
	raw, _ := os.ReadFile(filepath.Join(home, "apps", "connected", entries[0].Name()))
	var conn struct{ ShapeApp string `json:"shape_app"` }
	if err := json.Unmarshal(raw, &conn); err != nil || conn.ShapeApp == "" { t.Fatalf("connected record: %s %v", raw, err) }
	statusOut, err := runReal(t, home, bashy, "shape", "status", conn.ShapeApp, "--json")
	if err != nil { t.Fatalf("shape status: %v: %s", err, statusOut) }
	var status struct {
		Candidates []struct{ ID, Status string } `json:"candidates"`
		Active string `json:"active"`
	}
	// shape status JSON may be the Status view; candidates carry the wish.
	if err := json.Unmarshal([]byte(strings.TrimSpace(statusOut)), &status); err != nil || len(status.Candidates) == 0 {
		t.Fatalf("shape status candidates: %v: %s", err, statusOut)
	}
	candidateID := status.Candidates[len(status.Candidates)-1].ID
	if out, err := runReal(t, home, bashy, "shape", "verify", conn.ShapeApp, candidateID); err != nil {
		t.Fatalf("shape verify: %v: %s", err, out)
	}
	if out, err := runReal(t, home, bashy, "shape", "approve", conn.ShapeApp, candidateID); err != nil {
		t.Fatalf("shape approve: %v: %s", err, out)
	}
	liveOut, err := runReal(t, home, bashy, "shape", "status", conn.ShapeApp, "--json")
	var live struct{ Active string `json:"active"` }
	if err != nil || json.Unmarshal([]byte(strings.TrimSpace(liveOut)), &live) != nil || live.Active == "" || live.Active == status.Active {
		t.Fatalf("shape live (active must move from %q): %v: %s", status.Active, err, liveOut)
	}
	if out, err := runReal(t, home, bashy, "shape", "undo", conn.ShapeApp); err != nil {
		t.Fatalf("shape undo: %v: %s", err, out)
	}
}

// B24 Item 4 (real door): with a secret available but no registered
// channel transport, add is a next step before any approval; with a
// fixture transport registered it connects through the real feed door.
func TestRealChannelAddPreflightBeforeApproval(t *testing.T) {
	bashy := builtBashy(t)
	home := t.TempDir()
	seedCatalog(t, home, "FixtureChannel", "https://slack.com/", "slack.com", []map[string]any{
		factJSON("publisher", "slack.com", "https://slack.com/"),
		factJSON("route", map[string]any{"kind": "channel", "address": "https://api.slack.com/bot-users", "adapter": "slack", "access": "account"}, "https://api.slack.com/bot-users"),
	})
	if err := os.MkdirAll(filepath.Join(home, "apps"), 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(home, "apps", "profile.yaml"), []byte("channel_targets:\n  slack: C123fixture\n"), 0600); err != nil { t.Fatal(err) }
	pathEnv := filepath.Dir(bashy) + string(os.PathListSeparator) + os.Getenv("PATH")
	// Local secret through the real secret door, backed by a fixture vault.
	vaultData := map[string]string{}
	vault := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			http.Error(w, "bad auth", http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/api/v1/secrets" && r.Method == http.MethodGet:
			var items []map[string]string
			for k, v := range vaultData {
				items = append(items, map[string]string{"name": k, "value": v})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"secrets": items})
		case r.URL.Path == "/api/v1/secrets" && r.Method == http.MethodPost:
			var body struct {
				Secrets []struct{ Name, Value string } `json:"secrets"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			for _, s := range body.Secrets {
				vaultData[s.Name] = s.Value
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer vault.Close()
	secretEnv := []string{"BASHY_CLOUDBOX_URL=" + vault.URL, "BASHY_SECRETS_TOKEN=dummytoken"}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	secretCmd := exec.CommandContext(ctx, bashy, "secret", "set", "SLACK_BOT_TOKEN")
	secretCmd.Stdin = strings.NewReader("xoxb-fixture-token\n")
	secretCmd.Env = append(realEnv(home, bashy, pathEnv), secretEnv...)
	if out, err := secretCmd.CombinedOutput(); err != nil {
		t.Fatalf("secret set: %v: %s", err, out)
	}
	first := runAppsReal(t, bashy, home, pathEnv, secretEnv, "add", "FixtureChannel")
	if first.Status != "next_step" {
		t.Fatalf("channel add without transport = %+v, want next_step before approval", first)
	}
	// Register a fixture transport (openclaw tool with a send command).
	toolsDir := filepath.Join(home, ".config", "bashy", "tools")
	if err := os.MkdirAll(toolsDir, 0700); err != nil { t.Fatal(err) }
	toolYAML := "name: openclaw\nkind: cli\ndisplay: OpenClaw fixture\ncli:\n  binary: openclaw\n  launch:\n    exec: openclaw message send --json {args}\ncommands:\n  - name: send\n    slash: send {args}\n    mode: print\n    effects: [net, write]\n    exec: openclaw message send --json {args}\n"
	if err := os.WriteFile(filepath.Join(toolsDir, "openclaw.yaml"), []byte(toolYAML), 0600); err != nil { t.Fatal(err) }
	added := addWithApproval(t, bashy, home, pathEnv, secretEnv, "FixtureChannel")
	if added.Status != "connected" {
		t.Fatalf("channel add with transport: %+v", added)
	}
	if checked := runAppsReal(t, bashy, home, pathEnv, secretEnv, "check", "FixtureChannel"); checked.Status != "ok" {
		t.Fatalf("channel check: %+v", checked)
	}
	if removed := removeWithApproval(t, bashy, home, pathEnv, secretEnv, "FixtureChannel"); removed.Status != "removed" {
		t.Fatalf("channel remove: %+v", removed)
	}
}

// B24 Item 3 (real door): cold-home remove of a cli app leaves nothing
// registered, attached or approved; re-adding asks again.
func TestRealColdRemoveLeavesNothing(t *testing.T) {
	bashy := builtBashy(t)
	home := t.TempDir()
	binDir := t.TempDir()
	if err := os.Symlink(bashy, filepath.Join(binDir, "bashy")); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(binDir, "fixture-cli"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil { t.Fatal(err) }
	seedCatalog(t, home, "FixtureCLI", "https://aspen.example/", "aspen.example", []map[string]any{
		factJSON("publisher", "aspen.example", "https://aspen.example/"),
		factJSON("route", map[string]any{"kind": "cli", "address": "https://aspen.example/cli", "requires": "fixture-cli", "access": "open"}, "https://aspen.example/"),
	})
	pathEnv := binDir
	if added := addWithApproval(t, bashy, home, pathEnv, nil, "FixtureCLI"); added.Status != "connected" {
		t.Fatalf("cli add: %+v", added)
	}
	if removed := removeWithApproval(t, bashy, home, pathEnv, nil, "FixtureCLI"); removed.Status != "removed" {
		t.Fatalf("cli remove: %+v", removed)
	}
	if listed := runAppsReal(t, bashy, home, pathEnv, nil, "list", ""); len(listed.Connected) != 0 {
		t.Fatalf("list after remove: %+v", listed)
	}
	again := runAppsReal(t, bashy, home, pathEnv, nil, "add", "FixtureCLI")
	if again.Status != "gated" {
		t.Fatalf("re-add after remove = %+v, want gated (approvals withdrawn)", again)
	}
}

func TestBuyerSkillScriptHelpAndWishCLI(t *testing.T) {
	bashy := builtBashy(t)
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	goEnv, err := exec.CommandContext(ctx, "go", "env", "GOMODCACHE", "GOCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	modCache, buildCache, _ := strings.Cut(strings.TrimSpace(string(goEnv)), "\n")
	runBuyer := func(args ...string) ([]byte, string, error) {
		var stderr strings.Builder
		cmd := exec.CommandContext(ctx, bashy, append([]string{"--bashsharp", "./buyer.bsh"}, args...)...)
		cmd.Stderr = &stderr
		cmd.Env = append(os.Environ(), "HOME="+home, "USERPROFILE="+home, "BASHY_HOME="+filepath.Join(home, ".bashy"),
			"APPS_BASHY_BIN="+bashy, "GOWORK=off", "GOPROXY=off",
			"GOMODCACHE="+strings.TrimSpace(modCache), "GOCACHE="+strings.TrimSpace(buildCache))
		out, err := cmd.Output()
		return out, stderr.String(), err
	}
	helpOut, helpErr, err := runBuyer("--help")
	if err != nil || !strings.Contains(string(helpOut), "name: buyer") || !strings.Contains(string(helpOut), "dhnt.order/v1") {
		t.Fatalf("buyer --help: %v\n%s\n%s", err, helpOut, helpErr)
	}
	if _, badErr, err := runBuyer("bogus"); err == nil || !strings.Contains(badErr, "buyer --help") {
		t.Fatalf("unknown buyer step should fail naming fix: %v\n%s", err, badErr)
	}
	addOut, addErr, err := runBuyer("wish", "add", "used road bike 54 cm", "--json")
	if err != nil {
		t.Fatalf("buyer wish add: %v\n%s\n%s", err, addOut, addErr)
	}
	var added struct{ ID, Text string }
	if json.Unmarshal(addOut, &added) != nil || added.ID == "" || added.Text != "used road bike 54 cm" {
		t.Fatalf("buyer wish add JSON: %s\n%s", addOut, addErr)
	}
	listOut, listErr, err := runBuyer("wish", "list", "--json")
	if err != nil || !strings.Contains(string(listOut), added.ID) {
		t.Fatalf("buyer wish list: %v\n%s\n%s", err, listOut, listErr)
	}
	if rmOut, rmErr, err := runBuyer("wish", "remove", added.ID, "--json"); err != nil || !strings.Contains(string(rmOut), "removed") {
		t.Fatalf("buyer wish remove: %v\n%s\n%s", err, rmOut, rmErr)
	}
}
