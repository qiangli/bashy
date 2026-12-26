package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

type detectedTool struct {
	Name, Kind, Address, Commit, Licence, Route, SHA256 string
	Registered, Granted                                 bool
	RequiredEnv                                         []string `json:"required_env"`
}

func decodeTool(t *testing.T, output []byte) detectedTool {
	t.Helper()
	var record detectedTool
	if err := json.Unmarshal(output, &record); err != nil {
		t.Fatalf("decode record: %v: %s", err, output)
	}
	return record
}

func fixtureFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAddressDetection(t *testing.T) {
	ctx := isolatedToolbox(t)
	const skill = "---\nname: fixture-skill\ndescription: Fixture skill.\n---\n"
	const shaped = "---\nname: fixture-shapeware\ndescription: Fixture app.\nmetadata:\n  type: shapeware\n---\n"
	const node = `{"name":"fixture-node","bin":{"fixture-node":"bin.js"}}`
	for _, tc := range []struct {
		name, kind, route string
		files             map[string]string
	}{
		{"shapeware", "shapeware", "", map[string]string{"SKILL.md": shaped, "package.json": node}},
		{"skill", "skill", "", map[string]string{"SKILL.md": skill, ".mcp.json": "invalid JSON"}},
		{"skills-directory", "skill", "", map[string]string{"skills/fixture-skill/SKILL.md": skill}},
		{"plugin-skill", "skill", "", map[string]string{".claude-plugin/plugin.json": `{"name":"fixture","hooks":"ignored"}`, "skills/fixture-skill/SKILL.md": skill}},
		{"mcp", "mcp", "plugin", map[string]string{".mcp.json": `{"mcpServers":{"fixture":{"command":"echo","env":{"FIXTURE_TOKEN":"discard"}}}}`}},
		{"plugin", "mcp", "plugin", map[string]string{".claude-plugin/plugin.json": `{"name":"fixture","mcpServers":"./servers.json","hooks":"ignored"}`, "servers.json": `{"fixture":{"command":"echo"}}`}},
		{"mcp-registry", "mcp", "registry-remote", map[string]string{"server.json": `{"remotes":[{"type":"streamable-http","url":"http://localhost:9876/mcp"}],"packages":[{"registryType":"npm","identifier":"fixture","version":"1.0.0","transport":{"type":"stdio"}}]}`}},
		{"mcp-npm", "mcp", "registry-npm", map[string]string{"server.json": `{"packages":[{"registryType":"npm","identifier":"fixture","version":"1.0.0","transport":{"type":"stdio"}}]}`}},
		{"mcp-pypi", "mcp", "registry-pypi", map[string]string{"server.json": `{"packages":[{"registryType":"pypi","identifier":"fixture","version":"1.0.0","transport":{"type":"stdio"}}]}`}},
		{"node", "package", "npx", map[string]string{"package.json": `{"name":"fixture-node","bin":"bin.js","devDependencies":{"@modelcontextprotocol/sdk":"1.0"}}`}},
		{"python", "package", "uvx", map[string]string{"pyproject.toml": "[project]\nname='fixture'\ndependencies=['mcp-client>=1']\n[project.scripts]\nfixture='fixture:main'\n"}},
		{"go", "package", "go-install", map[string]string{"go.mod": "module example.test/fixture\n\ngo 1.27.0\n", "cmd/fixture/main.go": "package main\nfunc main() {}\n"}},
		{"empty", "", "", map[string]string{"README.md": "# Fixture\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), tc.name+" %")
			fixtureFiles(t, dir, tc.files)
			if tc.kind == "" {
				out, err := exec.CommandContext(ctx, "./bin/toolbox", "add", dir).CombinedOutput()
				if err == nil || !bytes.Contains(out, []byte("bashy shape")) {
					t.Fatalf("expected shape refusal, got %v: %s", err, out)
				}
				return
			}
			record := decodeTool(t, toolbox(t, ctx, "add", dir, "--dry-run", "--json"))
			if record.Kind != tc.kind || record.Route != tc.route || record.Registered ||
				!strings.HasPrefix(record.Address, "file:///") || !strings.HasSuffix(record.Address, "%20%25") {
				t.Fatalf("unexpected detection: %+v", record)
			}
		})
	}
	if out := toolbox(t, ctx, "list", "--json"); !bytes.Contains(out, []byte(`"tools":[]`)) {
		t.Fatalf("dry runs registered tools: %s", out)
	}
}

func fixtureGit(t *testing.T, ctx context.Context, files map[string]string, address string) string {
	t.Helper()
	repo := t.TempDir()
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "no-config"))
	git(repo, "init", "--initial-branch=main")
	fixtureFiles(t, repo, files)
	git(repo, "add", ".")
	git(repo, "-c", "user.email=fixture@example.test", "-c", "user.name=Fixture", "-c", "commit.gpgsign=false", "commit", "-m", "initial")
	bare := filepath.Join(t.TempDir(), "fixture.git")
	git(repo, "clone", "--bare", repo, bare)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+bare+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", address)
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	return git(repo, "rev-parse", "HEAD")
}

func TestGitPinsAndRunsGoPackage(t *testing.T) {
	ctx := isolatedToolbox(t)
	const remote = "https://example.test/fixture-go.git"
	commit := fixtureGit(t, ctx, map[string]string{
		"go.mod":  "module example.test/fixture-go\n\ngo 1.27.0\n",
		"main.go": "package main\nimport \"fmt\"\nfunc main() {fmt.Println(\"pinned fixture\")}\n",
		"LICENSE": "fixture only\n",
	}, remote)
	record := decodeTool(t, toolbox(t, ctx, "add", "git+"+remote, "--json"))
	if record.Name != "fixture-go" || record.Commit != commit || record.Licence != "LICENSE" || record.Route != "go-install" || !record.Registered || record.Granted {
		t.Fatalf("git record: %+v", record)
	}
	grantTool(t, ctx, record.Name)
	if out := toolbox(t, ctx, "call", record.Name); string(out) != "pinned fixture\n" {
		t.Fatalf("Go output: %q", out)
	}
	toolbox(t, ctx, "rm", record.Name)
}

func TestGitReleaseWinsOverPackage(t *testing.T) {
	ctx := isolatedToolbox(t)
	const remote = "https://github.com/example/fixture-release"
	commit := fixtureGit(t, ctx, map[string]string{
		"package.json": `{"name":"fixture-release","bin":"bin.js"}`,
	}, remote)
	payload := []byte("#!/bin/sh\nprintf 'release fixture\\n'\n")
	digest := fmt.Sprintf("%x", sha256.Sum256(payload))
	asset := "fixture-release-" + runtime.GOOS + "-" + runtime.GOARCH
	mux := http.NewServeMux()
	host := httptest.NewServer(mux)
	defer host.Close()
	mux.HandleFunc("/repos/example/fixture-release/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"assets":[{"name":%q,"digest":"sha256:%s","browser_download_url":%q}]}`, asset, digest, host.URL+"/"+asset)
	})
	mux.HandleFunc("/"+asset, func(w http.ResponseWriter, r *http.Request) { w.Write(payload) })
	t.Setenv("GITHUB_API_URL", host.URL)
	record := decodeTool(t, toolbox(t, ctx, "add", remote, "--json"))
	if record.Kind != "binary" || record.SHA256 != digest || record.Commit != commit || !record.Registered {
		t.Fatalf("release record: %+v", record)
	}
	grantTool(t, ctx, record.Name)
	if runtime.GOOS != "windows" {
		if out := toolbox(t, ctx, "call", record.Name); string(out) != "release fixture\n" {
			t.Fatalf("release output: %q", out)
		}
	}
	toolbox(t, ctx, "rm", record.Name)
}

func TestPackageRunnersUseLocalSource(t *testing.T) {
	ctx := isolatedToolbox(t)
	if runtime.GOOS == "windows" {
		t.Skip("runner fixture is a POSIX shell")
	}
	realBashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(t.TempDir(), "bashy-fixture")
	fixtureFiles(t, filepath.Dir(wrapper), map[string]string{filepath.Base(wrapper): `#!/bin/sh
case "$1" in
npx|uv) printf '%s\n' "$@";;
*) exec "$TOOLBOX_TEST_BASHY" "$@";;
esac
`})
	if err := os.Chmod(wrapper, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TOOLBOX_TEST_BASHY", realBashy)
	t.Setenv("BASHY", wrapper)
	for _, tc := range []struct {
		name, file, manifest, runner string
	}{
		{"fixture-node", "package.json", `{"name":"fixture-node","bin":"bin.js"}`, "npx\n--yes\n--package\n"},
		{"fixture-python", "pyproject.toml", "[project]\nname='fixture-python'\n[project.scripts]\nfixture-python='fixture:main'\n", "uv\ntool\nrun\n--from\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), tc.name)
			fixtureFiles(t, dir, map[string]string{tc.file: tc.manifest})
			toolbox(t, ctx, "add", dir)
			grantTool(t, ctx, tc.name)
			want := tc.runner + dir + "\n--\n" + tc.name + "\n--fixture-flag\n"
			if out := toolbox(t, ctx, "call", tc.name, "--fixture-flag"); string(out) != want {
				t.Fatalf("runner got %q, want %q", out, want)
			}
		})
	}
}

func TestChooseNameForSkill(t *testing.T) {
	ctx := isolatedToolbox(t)
	dir := t.TempDir()
	const source = "---\nname: echo\ndescription: Fixture skill.\n---\n# Keep this body\n"
	fixtureFiles(t, dir, map[string]string{"SKILL.md": source})
	for _, args := range [][]string{{"add", dir}, {"add", dir, "--name", "echo", "--dry-run"}} {
		if out, status := runFixture(t, ctx, "./bin/toolbox", args...); status != 1 {
			t.Fatalf("collision: exit %d: %s", status, out)
		}
	}
	const alias = "fixture-echo-alias"
	record := decodeTool(t, toolbox(t, ctx, "add", dir, "--name", alias, "--json"))
	if record.Name != alias || record.Kind != "skill" || !record.Registered {
		t.Fatalf("renamed skill: %+v", record)
	}
	grantTool(t, ctx, alias)
	if out := toolbox(t, ctx, "call", alias); !bytes.Contains(out, []byte("# Keep this body\n")) {
		t.Fatalf("renamed skill body: %s", out)
	}
	toolbox(t, ctx, "rm", alias)
	if actual, err := os.ReadFile(filepath.Join(dir, "SKILL.md")); err != nil || string(actual) != source {
		t.Fatalf("source skill changed: %v\n%s", err, actual)
	}
}

func TestGitPackageMCP(t *testing.T) {
	ctx := isolatedToolbox(t)
	if runtime.GOOS == "windows" {
		t.Skip("runner fixture is a POSIX shell")
	}
	realBashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	wrapper := filepath.Join(bin, "bashy")
	fixtureFiles(t, bin, map[string]string{"bashy": `#!/bin/sh
set -eu
case "$1" in
npm)
  printf '%s\n' "$*" >>"$TOOLBOX_NPM_LOG"
  [ "${FIXTURE_TOKEN:-}" = "" ]
  if [ "$2" = run ] && [ "$3" = build ]; then touch generated.js; fi
  ;;
npx|uv)
  [ "${FIXTURE_TOKEN:-}" = from-vault ]
  [ "$(git rev-parse HEAD)" = "$TOOLBOX_FIXTURE_COMMIT" ]
  if [ "$1" = npx ]; then
    [ "$2 $3 $4" = "--yes --install-links --package" ]
    [ "$5" = "$PWD" ] && [ "$6 $7" = "-- fixture-npm" ] && [ -f generated.js ]
  else
    [ "$2 $3 $4" = "tool run --from" ]
    [ "$5" = "$PWD" ] && [ "$6 $7" = "-- fixture-python" ]
  fi
  exec "$TOOLBOX_TEST_BASHY" mcp serve --tools echo
  ;;
secret)
  [ "$2 $3 $4" = "exec fixture-token=FIXTURE_TOKEN --" ]
  shift 4
  export FIXTURE_TOKEN=from-vault
  exec "$@"
  ;;
*) exec "$TOOLBOX_TEST_BASHY" "$@";;
esac
`})
	if err := os.Chmod(wrapper, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TOOLBOX_TEST_BASHY", realBashy)
	t.Setenv("BASHY", wrapper)
	t.Setenv("FIXTURE_TOKEN", "")
	for _, tc := range []struct {
		name, file, manifest, route string
	}{
		{"fixture-npm", "package.json", `{"name":"@fixture/fixture-npm","bin":{"fixture-npm":"generated.js"},"dependencies":{"@modelcontextprotocol/sdk":"^1"},"scripts":{"build":"node build.js"},"env":{"FIXTURE_TOKEN":"discard-inline-value"}}`, "npx"},
		{"fixture-python", "pyproject.toml", `[project]
name = "fixture-python"
dependencies = ["MCP[cli]~=1.0; python_version >= '3.10'"]
[project.scripts]
fixture-python = "fixture:main"
[tool.mcp.env]
FIXTURE_TOKEN = "discard-inline-value"
`, "uvx"},
	} {
		t.Run(tc.route, func(t *testing.T) {
			address := "https://example.test/" + tc.name + ".git"
			commit := fixtureGit(t, ctx, map[string]string{tc.file: tc.manifest}, address)
			t.Setenv("TOOLBOX_FIXTURE_COMMIT", commit)
			buildLog := filepath.Join(t.TempDir(), "npm.log")
			t.Setenv("TOOLBOX_NPM_LOG", buildLog)

			record := decodeTool(t, toolbox(t, ctx, "add", address, "--json"))
			if record.Kind != "mcp" || record.Route != tc.route || record.Commit != commit ||
				!record.Registered || record.Granted || !slices.Equal(record.RequiredEnv, []string{"FIXTURE_TOKEN"}) {
				t.Fatalf("MCP attachment: %+v", record)
			}
			out, err := exec.CommandContext(ctx, "./bin/toolbox", "grant", tc.name).CombinedOutput()
			if err == nil || !bytes.Contains(out, []byte("missing secret bindings for FIXTURE_TOKEN")) {
				t.Fatalf("grant without declared binding: %v: %s", err, out)
			}
			if _, err := os.Stat(buildLog); !os.IsNotExist(err) {
				t.Fatalf("package built before approval: %v", err)
			}
			toolbox(t, ctx, "rm", tc.name)
			toolbox(t, ctx, "add", address, "--secret", "FIXTURE_TOKEN=fixture-token")
			cmd := exec.CommandContext(ctx, realBashy, "commands", "show", tc.name, "--json")
			if out, err := cmd.CombinedOutput(); err != nil || bytes.Contains(out, []byte("discard-inline-value")) {
				t.Fatalf("registered manifest values: %v: %s", err, out)
			}
			grantTool(t, ctx, tc.name)
			if tc.route == "npx" {
				if log, err := os.ReadFile(buildLog); err != nil || string(log) != "npm install --include=dev\nnpm run build\n" {
					t.Fatalf("expected pinned checkout build: %v\n%s", err, log)
				}
			}
			listed := toolbox(t, ctx, "call", tc.name, "--json")
			var results struct{ Tools []struct{ Name string } }
			if err := json.Unmarshal(listed, &results); err != nil {
				t.Fatalf("decode MCP tools: %v: %s", err, listed)
			}
			if !slices.ContainsFunc(results.Tools, func(tool struct{ Name string }) bool { return tool.Name == "echo" }) {
				t.Fatalf("echo is missing from MCP tools: %v", results.Tools)
			}
			out = toolbox(t, ctx, "call", tc.name, "echo", `{"args":["package MCP"]}`, "--json")
			if !bytes.Contains(out, []byte(`"stdout":"package MCP\n"`)) {
				t.Fatalf("call MCP tool: %s", out)
			}
			toolbox(t, ctx, "rm", tc.name)
		})
	}
}

func TestLocalServiceUnitAndSecretBindings(t *testing.T) {
	ctx := isolatedToolbox(t)
	dir := t.TempDir()
	const manifestValue = "discard-this-inline-value"
	fixtureFiles(t, dir, map[string]string{".mcp.json": `{"mcpServers":{"probe":{"command":"bashy","args":["mcp","serve","--tools","echo"],"env":{"FIXTURE_TOKEN":"` + manifestValue + `"}}}}`})
	toolbox(t, ctx, "add", dir)
	out, err := exec.CommandContext(ctx, "./bin/toolbox", "grant", "probe").CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte("missing secret bindings for FIXTURE_TOKEN")) {
		t.Fatalf("missing secret was accepted: %v: %s", err, out)
	}
	toolbox(t, ctx, "rm", "probe")
	record := toolbox(t, ctx, "add", dir, "--secret", "FIXTURE_TOKEN=fixture-token", "--json")
	if bytes.Contains(record, []byte(manifestValue)) {
		t.Fatalf("manifest plaintext leaked: %s", record)
	}
	service := func(args ...string) []byte {
		t.Helper()
		out, err := exec.CommandContext(ctx, "bashy", append([]string{"service"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("service %v: %v: %s", args, err, out)
		}
		return out
	}
	unit := service("show", "probe", "--json")
	var spec struct {
		Enabled bool
		Expose  struct {
			App struct {
				RequireLogin bool `json:"require_login"`
			}
		}
		Secrets []struct{ Env, Ref string }
		Ports   []struct{ Bind string }
	}
	if err := json.Unmarshal(unit, &spec); err != nil || !spec.Expose.App.RequireLogin || spec.Enabled ||
		len(spec.Ports) != 1 || !net.ParseIP(spec.Ports[0].Bind).IsLoopback() ||
		len(spec.Secrets) != 1 || spec.Secrets[0].Env != "FIXTURE_TOKEN" || spec.Secrets[0].Ref != "fixture-token" ||
		bytes.Contains(unit, []byte(manifestValue)) {
		t.Fatalf("invalid service declaration: %v: %s", err, unit)
	}
	service("verify", "probe")
	toolbox(t, ctx, "rm", "probe")
	if out, err := exec.CommandContext(ctx, "bashy", "service", "show", "probe", "--json").CombinedOutput(); err == nil {
		t.Fatalf("removed tool left a unit: %s", out)
	}
}

func TestSkillURLAdmission(t *testing.T) {
	ctx := isolatedToolbox(t)
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "---\nname: fixture-url-skill\ndescription: Fixture skill.\n---\n# Remote skill\n")
	}))
	defer host.Close()
	record := decodeTool(t, toolbox(t, ctx, "add", host.URL+"/SKILL.md", "--json"))
	if record.Kind != "skill" || record.SHA256 == "" || !record.Registered {
		t.Fatalf("skill URL: %+v", record)
	}
	grantTool(t, ctx, record.Name)
	if out := toolbox(t, ctx, "call", record.Name); !bytes.Contains(out, []byte("# Remote skill")) {
		t.Fatalf("installed skill unavailable: %s", out)
	}
	toolbox(t, ctx, "rm", record.Name)
}

func TestSkillCollection(t *testing.T) {
	ctx := isolatedToolbox(t)
	skill := func(name string) string {
		return fmt.Sprintf("---\nname: %s\ndescription: Fixture skill.\n---\n# %s\n", name, name)
	}
	const address = "https://github.com/example/fixture-collection"
	commit := fixtureGit(t, ctx, map[string]string{
		"skills/fixture-first/SKILL.md":               skill("fixture-first"),
		"skills/fixture-second/SKILL.md":              skill("fixture-second"),
		"plugins/extra/skills/fixture-third/SKILL.md": skill("fixture-third"),
		".claude-plugin/marketplace.json":             `{"name":"fixture-collection","owner":{"name":"Fixture"},"plugins":[{"name":"root","source":"./"},{"name":"extra","source":"./plugins/extra"}]}`,
	}, address)
	names := []string{"fixture-first", "fixture-second", "fixture-third"}
	check := func(out []byte, registered bool) {
		t.Helper()
		var result struct {
			Kind       string
			Registered bool
			Tools      []detectedTool
		}
		if err := json.Unmarshal(out, &result); err != nil || result.Kind != "skill" ||
			result.Registered != registered || len(result.Tools) != len(names) {
			t.Fatalf("collection: %v\n%s", err, out)
		}
		for i, record := range result.Tools {
			if record.Name != names[i] || record.Kind != "skill" || record.Address != address ||
				record.Commit != commit || record.Registered != registered || record.Granted {
				t.Fatalf("skill %d: %+v", i, record)
			}
		}
	}
	check(toolbox(t, ctx, "add", address, "--json", "--dry-run"), false)
	if tools := attachedTools(t, ctx); len(tools) != 0 {
		t.Fatalf("dry run registered %v", tools)
	}
	check(toolbox(t, ctx, "add", address, "--json"), true)
	if tools := attachedTools(t, ctx); len(tools) != len(names) {
		t.Fatalf("list returned %v", tools)
	}
	toolbox(t, ctx, "rm", names[0])
	grantTool(t, ctx, names[1])
	if out := toolbox(t, ctx, "call", names[1]); !bytes.Contains(out, []byte("# "+names[1])) {
		t.Fatalf("remaining skill unavailable: %s", out)
	}
}

func TestGitHubBlobSkill(t *testing.T) {
	testGoFence(t, "github_blob_test.go")
}

func TestLocalAddressPaths(t *testing.T) {
	testGoFence(t, "local_path_test.go")
}

func TestLauncherExec(t *testing.T) {
	testGoFence(t, "launcher_exec_test.go")
}

func TestGitCommand(t *testing.T) {
	testGoFence(t, "git_command_test.go")
}

// Compile the fixture alongside the fence so it can exercise the Go code directly.
func testGoFence(t *testing.T, fixtureName string) {
	t.Helper()
	dir := t.TempDir()
	data, err := os.ReadFile("toolbox.bsh")
	if err != nil {
		t.Fatal(err)
	}
	source, ok := bytes.CutPrefix(data, []byte("~~~go\n"))
	if !ok {
		t.Fatal("missing Go fence")
	}
	source, _, ok = bytes.Cut(source, []byte("\n~~~"))
	if !ok {
		t.Fatal("unterminated Go fence")
	}
	fixture, err := os.ReadFile(filepath.Join("testdata", fixtureName))
	if err != nil {
		t.Fatal(err)
	}
	fixtureFiles(t, dir, map[string]string{"toolbox.go": string(source), fixtureName: string(fixture)})
	ctx := isolatedToolbox(t)
	cmd := exec.CommandContext(ctx, "go", "test", filepath.Join(dir, "toolbox.go"), filepath.Join(dir, fixtureName))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", fixtureName, err, out)
	}
}
