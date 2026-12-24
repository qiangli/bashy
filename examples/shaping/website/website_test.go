// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Focused tests for the website and shaping-host Bash# commands (Sprint 615
// S17). The scripts run under the installed bashy (`bashy --bashsharp`;
// skipped when bashy is not on PATH) against fakes only: the outpost
// override (WEBSITE_OUTPOST_BIN / SHAPING_OUTPOST_BIN) records argv and
// answers `apps secret`, `status --json`, `status --local-presence` and
// `satellite list --json` from the environment, the go override
// (WEBSITE_GO_BIN) writes a stub server binary, and WEBSITE_STATE points at
// a temp dir. A real outpost, the real toolchain and the network are never
// touched.
package website

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// bashyBin is the installed bashy; these tests skip without it.
func bashyBin(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fakes are POSIX shell fixtures")
	}
	bin, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy is not on PATH")
	}
	return bin
}

// scriptsDir is the directory holding website.bsh (and the test file);
// shaping-host.bsh lives two levels up in examples/shaping-host.
func scriptsDir(t *testing.T) (string, string) {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Dir(file)
	return filepath.Join(dir, "website.bsh"),
		filepath.Join(dir, "..", "..", "shaping-host", "shaping-host.bsh")
}

// fakeOutpost records argv and answers the probes from the environment:
// $FAKE_PAIRED (status --json reports the paired state), $FAKE_ATTACHED
// (satellite list --json reports an attached satellite), $FAKE_RUNNING
// (status --local-presence succeeds) and $FAKE_SECRET (apps secret).
const fakeOutpost = `#!/bin/sh
echo "$*" >> "$FAKE_LOG"
case "$1 $2" in
  "apps secret") [ -n "$FAKE_SECRET" ] && printf '%s\n' "$FAKE_SECRET"; exit 0 ;;
  "status --json")
    if [ "$FAKE_PAIRED" = 1 ]; then echo '{"state":"paired","config":{"cloudbox":{"host":"shape-host","configured":true}}}'; else echo '{"state":"dormant"}'; fi ;;
  "start ") echo started; touch "$FAKE_LOG.started" ;;
  "status --local-presence")
    if [ "$FAKE_RUNNING" = 1 ] || [ -f "$FAKE_LOG.started" ]; then echo '{"running":true}'; else echo '{"running":false}'; exit 1; fi ;;
  "satellite list")
    if [ "$FAKE_ATTACHED" = 1 ]; then echo '{"satellites":[{"id":"sat_1","name":"home","attached":true}]}'; else echo '{"satellites":[]}'; fi ;;
esac
exit 0
`

// fakeGo stands in for the toolchain: it records argv and writes the
// requested build output as a bounded live stub (`go -C DIR build ... -o OUT`).
const fakeGo = `#!/bin/sh
echo "$*" >> "$FAKE_GO_LOG"
dir="" out=""
while [ $# -gt 0 ]; do
  case "$1" in
    -C) dir="$2"; shift 2 ;;
    -o) out="$2"; shift 2 ;;
    *) shift ;;
  esac
done
[ -n "$dir" ] && [ -n "$out" ] || { echo "fake go: unexpected args: $*" >&2; exit 1; }
case "$out" in /*) ;; *) out="$dir/$out" ;; esac
mkdir -p "$(dirname "$out")"
cat > "$out" <<'STUB'
#!/bin/sh
echo "$$" > "$FAKE_SITE_PID"
for i in 1 2 3 4 5 6; do sleep 5; done
STUB
chmod +x "$out"
`

// fakeBashy simulates the site MCP's readiness line and stays alive until stop.
const fakeBashy = `#!/bin/sh
echo "$*" >> "$FAKE_BASHY_LOG"
if [ "$1 $2" = "src path" ]; then
  exec "$WEBSITE_TEST_BASHY" "$@"
fi
if [ "$1 $2" = "mcp serve" ]; then
  if [ "$FAKE_MCP_FAIL" = 1 ]; then
    echo 'fixture listener failed' >&2
    exit 1
  fi
  echo 'listening on http://127.0.0.1:18451/mcp' >&2
  for i in 1 2 3 4 5 6; do sleep 5; done
fi
exit 0
`

type fixture struct {
	t                           *testing.T
	bin                         string
	root                        string
	log, bashyLog, goLog, state string
	site                        string
	env                         []string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	fakes := filepath.Join(root, "bin")
	if err := os.MkdirAll(fakes, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"outpost": fakeOutpost, "go": fakeGo, "bashy": fakeBashy,
	} {
		p := filepath.Join(fakes, name)
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f := &fixture{t: t, bin: bashyBin(t), root: root,
		log:      filepath.Join(root, "outpost-calls.log"),
		bashyLog: filepath.Join(root, "bashy-calls.log"),
		goLog:    filepath.Join(root, "go-calls.log"),
		state:    filepath.Join(root, "state"),
		site:     filepath.Join(root, "site"),
	}
	f.env = []string{
		"HOME=" + filepath.Join(root, "home"),
		"BASHY_HOME=" + filepath.Join(root, "home", ".bashy"),
		"BASHY_HINTS=off",
		"FAKE_LOG=" + f.log,
		"FAKE_BASHY_LOG=" + f.bashyLog,
		"FAKE_MCP_FAIL=0",
		"FAKE_GO_LOG=" + f.goLog,
		"FAKE_SITE_PID=" + filepath.Join(root, "site-stub.pid"),
		"WEBSITE_OUTPOST_BIN=" + filepath.Join(fakes, "outpost"),
		"SHAPING_OUTPOST_BIN=" + filepath.Join(fakes, "outpost"),
		"WEBSITE_BASHY_BIN=" + filepath.Join(fakes, "bashy"),
		"WEBSITE_TEST_BASHY=" + f.bin,
		"WEBSITE_GO_BIN=" + filepath.Join(fakes, "go"),
		"WEBSITE_STATE=" + f.state,
	}
	return f
}

// run runs one script under the installed bashy. The inherited environment
// is stripped of every variable that could steer the scripts at real state
// (pair code, satellite, workspace platform markers) before the fixture's
// overrides and the per-call extras are applied.
func (f *fixture) run(script string, extra []string, args ...string) (string, int) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.bin, append([]string{"--bashsharp", script}, args...)...)
	cmd.Env = append(cleanEnviron(), append(append([]string{}, f.env...), extra...)...)
	cmd.Dir = f.root
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		f.t.Fatalf("run %v: %v", args, err)
	}
	return string(out), code
}

func (f *fixture) website(extra []string, args ...string) (string, int) {
	websiteScript, _ := scriptsDir(f.t)
	return f.run(websiteScript, extra, args...)
}

func (f *fixture) host(extra []string, args ...string) (string, int) {
	_, hostScript := scriptsDir(f.t)
	return f.run(hostScript, extra, args...)
}

// calls / bashyCalls / goCalls are what the fakes received.
func (f *fixture) calls() string      { b, _ := os.ReadFile(f.log); return string(b) }
func (f *fixture) bashyCalls() string { b, _ := os.ReadFile(f.bashyLog); return string(b) }
func (f *fixture) goCalls() string    { b, _ := os.ReadFile(f.goLog); return string(b) }

const (
	paired   = "FAKE_PAIRED=1"
	attached = "FAKE_ATTACHED=1"
	running  = "FAKE_RUNNING=1"
	secret   = "FAKE_SECRET=sso-stub-7f3c9d"
)

func cleanEnviron() []string {
	drop := []string{
		"BASHY_PAIR_CODE", "SHAPING_SATELLITE", "SHAPING_OUTPOST_REF", "SHAPING_HOST_NAME",
		"CODESPACES", "GITPOD_WORKSPACE_ID", "GITHUB_REPOSITORY",
		"WEBSITE_OUTPOST_BIN", "WEBSITE_BASHY_BIN", "WEBSITE_GO_BIN", "WEBSITE_STATE",
		"SHAPING_OUTPOST_BIN",
	}
	var keep []string
	for _, kv := range os.Environ() {
		key := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			key = kv[:i]
		}
		skip := false
		for _, d := range drop {
			if key == d {
				skip = true
				break
			}
		}
		if !skip {
			keep = append(keep, kv)
		}
	}
	return keep
}

func wantAll(t *testing.T, what, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("%s missing %q:\n%s", what, w, out)
		}
	}
}

// enable writes every template file plus .devcontainer, bin/{website,
// shaping-host}.bsh and site.json, and keeps files that already exist.
func TestEnableWritesLayerAndKeepsExistingFiles(t *testing.T) {
	f := newFixture(t)
	out, code := f.website(nil, "enable", f.site, "--site", "https://example.com",
		"--title", "My Name", "--contact", "mailto:me@example.com")
	if code != 0 {
		t.Fatalf("enable: exit %d\n%s", code, out)
	}
	for _, name := range []string{
		"go.mod", "main.go", "identity.go", "audience.go", "proxy.go", "view.go",
		"version.go", "exec_unix.go", "exec_windows.go",
		"main_test.go", "shaped.json", "contract.bsh", "site.json", ".gitignore",
	} {
		b, err := os.ReadFile(filepath.Join(f.site, name))
		if err != nil || len(b) == 0 {
			t.Errorf("enable did not write %s", name)
		}
	}
	for _, name := range []string{"public", "checks", "fields", ".devcontainer", ".git", "bin"} {
		if fi, err := os.Stat(filepath.Join(f.site, name)); err != nil || !fi.IsDir() {
			t.Errorf("enable did not write %s/", name)
		}
	}
	for _, name := range []string{"website.bsh", "shaping-host.bsh"} {
		fi, err := os.Stat(filepath.Join(f.site, "bin", name))
		if err != nil || fi.Mode()&0111 == 0 {
			t.Errorf("bin/%s not copied executable", name)
		}
	}
	siteJSON, _ := os.ReadFile(filepath.Join(f.site, "site.json"))
	wantAll(t, "site.json", string(siteJSON),
		`"site_url": "https://example.com"`, `"title": "My Name"`, `"contact": "mailto:me@example.com"`,
		`"properties"`, `"wishes"`, `"dark"`, `"light"`, `"larger-text"`, `"compact"`, `"high-contrast"`, `"reduce-motion"`)
	var cfg struct {
		Properties map[string]any `json:"properties"`
		Wishes     []struct {
			ID string `json:"id"`
		} `json:"wishes"`
	}
	if err := json.Unmarshal(siteJSON, &cfg); err != nil {
		t.Fatalf("site.json invalid JSON: %v\n%s", err, siteJSON)
	}
	if len(cfg.Properties) != 5 || len(cfg.Wishes) != 6 {
		t.Fatalf("enable wrote %d properties and %d wishes, want 5 and 6", len(cfg.Properties), len(cfg.Wishes))
	}

	// A second enable over a dir with its own main.go, site.json and fields/
	// keeps them untouched.
	kept := filepath.Join(f.root, "kept")
	if err := os.MkdirAll(filepath.Join(kept, "fields"), 0o755); err != nil {
		t.Fatal(err)
	}
	for p, body := range map[string]string{
		filepath.Join(kept, "main.go"):        "package main // keep-me\n",
		filepath.Join(kept, "site.json"):      "{\"KEEP\": true}\n",
		filepath.Join(kept, "fields", "a.md"): "keep-dir\n",
	} {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, code = f.website(nil, "enable", kept, "--site", "https://example.com")
	if code != 0 {
		t.Fatalf("re-enable: exit %d\n%s", code, out)
	}
	wantAll(t, "re-enable", out, "keep: main.go (exists)", "keep: site.json (exists)", "keep: fields/ (exists)")
	for p, want := range map[string]string{
		filepath.Join(kept, "main.go"):        "keep-me",
		filepath.Join(kept, "site.json"):      "KEEP",
		filepath.Join(kept, "fields", "a.md"): "keep-dir",
	} {
		if b, _ := os.ReadFile(p); !strings.Contains(string(b), want) {
			t.Errorf("%s was overwritten", p)
		}
	}
}

// enable refuses values it cannot embed in site.json unescaped.
func TestEnableRefusesQuoteInTitle(t *testing.T) {
	f := newFixture(t)
	out, code := f.website(nil, "enable", f.site, "--site", "https://example.com",
		"--title", `bad "quote" title`)
	if code == 0 {
		t.Fatalf("quote title accepted:\n%s", out)
	}
	wantAll(t, "quote refusal", out, "quote or backslash")
}

// serve --dry-run prints the build, the outpost app registration and the
// server start, and runs none of them.
func TestServeDryRunPrintsBuildRegisterAndStart(t *testing.T) {
	f := newFixture(t)
	if out, code := f.website(nil, "enable", f.site, "--site", "https://example.com"); code != 0 {
		t.Fatalf("enable: exit %d\n%s", code, out)
	}
	out, code := f.website(nil, "serve", f.site, "--name", "site", "--dry-run")
	if code != 0 {
		t.Fatalf("serve --dry-run: exit %d\n%s", code, out)
	}
	wantAll(t, "serve --dry-run", out,
		"GOWORK=off CGO_ENABLED=0",
		"build -trimpath -o .build/site-shaping .",
		"mcp serve --transport http --listen 127.0.0.1:0 --tools site --outpost",
		"--site-dir "+f.site+" --site-app site-shaping --site-outpost-app site",
		"apps add site --port 18930 --trust-cloud-identity --mcp-port <bound-port>",
		"-addr 127.0.0.1:18930",
		"SITE_SSO_SECRET from outpost apps secret site")
	if got := f.goCalls(); got != "" {
		t.Errorf("dry-run built: %q", got)
	}
	if got := f.calls(); got != "" {
		t.Errorf("dry-run called outpost: %q", got)
	}
	if got := f.bashyCalls(); got != "" {
		t.Errorf("dry-run started MCP: %q", got)
	}
}

// register --dry-run prints the bashy app add call for the shaping layer.
func TestRegisterDryRunPrintsBashyAppAdd(t *testing.T) {
	f := newFixture(t)
	if out, code := f.website(nil, "enable", f.site, "--site", "https://example.com"); code != 0 {
		t.Fatalf("enable: exit %d\n%s", code, out)
	}
	out, code := f.website(nil, "register", f.site, "--name", "site", "--dry-run")
	if code != 0 {
		t.Fatalf("register --dry-run: exit %d\n%s", code, out)
	}
	wantAll(t, "register --dry-run", out,
		"app add site-shaping --type shaped",
		"--source "+f.site,
		"--label Shaping layer for site")
	if got := f.bashyCalls(); got != "" {
		t.Errorf("dry-run called bashy: %q", got)
	}
}

// shaping-host check reports paired/attached from the fake outpost probes.
func TestShapingHostCheckReportsPairedAttached(t *testing.T) {
	f := newFixture(t)
	out, code := f.host(nil, "check")
	if code != 0 {
		t.Fatalf("check: exit %d\n%s", code, out)
	}
	wantAll(t, "bare check", out, `"outpost":true`, `"paired":false`, `"attached":false`)
	out, code = f.host([]string{paired, attached, running}, "check")
	if code != 0 {
		t.Fatalf("paired check: exit %d\n%s", code, out)
	}
	wantAll(t, "paired check", out, `"running":true`, `"paired":true`, `"attached":true`)
}

// up with nothing missing only probes and registers/attaches nothing.
func TestUpWithNothingMissingRegistersNothing(t *testing.T) {
	f := newFixture(t)
	out, code := f.host([]string{paired, attached, running}, "up")
	if code != 0 {
		t.Fatalf("up: exit %d\n%s", code, out)
	}
	wantAll(t, "up done", out, `"paired":true`, `"attached":true`)
	got := f.calls()
	wantAll(t, "up probes", got, "status --json", "satellite list --json")
	for _, bad := range []string{"register", "satellite attach", "install.sh"} {
		if strings.Contains(got, bad) {
			t.Errorf("up with nothing missing ran %q: %q", bad, got)
		}
	}
}

// up unpaired without BASHY_PAIR_CODE stops and names the secret.
func TestUpUnpairedWithoutPairCodeFails(t *testing.T) {
	f := newFixture(t)
	out, code := f.host([]string{running}, "up")
	if code == 0 {
		t.Fatalf("unpaired up succeeded:\n%s", out)
	}
	wantAll(t, "unpaired up", out, "BASHY_PAIR_CODE")
	if got := f.calls(); strings.Contains(got, "register") {
		t.Errorf("unpaired up registered anyway: %q", got)
	}
}

// serve for real builds through WEBSITE_GO_BIN (a stub server binary),
// registers the app and reads its SSO secret from the fake outpost; stop
// ends it. Nothing outside temp dirs is touched.
func TestServeBuildsViaFakeGoAndStops(t *testing.T) {
	f := newFixture(t)
	// Exercise the launcher with bashy's sh shim ahead of the system shell.
	shimDir := t.TempDir()
	shim := []byte("#!/bin/sh\nexec \"$WEBSITE_TEST_BASHY\" \"$@\"\n")
	if err := os.WriteFile(filepath.Join(shimDir, "sh"), shim, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WEBSITE_TEST_BASHY", f.bin)
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if out, code := f.website(nil, "enable", f.site, "--site", "https://example.com"); code != 0 {
		t.Fatalf("enable: exit %d\n%s", code, out)
	}
	stub := filepath.Join(f.site, ".build", "site-shaping")
	t.Cleanup(func() { exec.Command("pkill", "-f", stub).Run() })
	t.Cleanup(func() { f.website(nil, "stop", "--name", "site") })
	out, code := f.website([]string{secret}, "serve", f.site, "--name", "site")
	if code != 0 {
		t.Fatalf("serve: exit %d\n%s", code, out)
	}
	wantAll(t, "serve", out,
		"serving: site on 127.0.0.1:18930",
		"engine face: https://<cloudbox>/matrix/h/<this host>/app/site/")
	if fi, err := os.Stat(stub); err != nil || fi.Mode()&0111 == 0 {
		t.Errorf("fake go did not write the stub server binary: %v", err)
	}
	wantAll(t, "go argv", f.goCalls(), "build -trimpath -o .build/site-shaping .")
	wantAll(t, "bashy argv", f.bashyCalls(),
		"mcp serve --transport http --listen 127.0.0.1:0 --tools site --outpost",
		"--site-dir "+f.site+" --site-app site-shaping --site-outpost-app site")
	wantAll(t, "outpost argv", f.calls(),
		"apps add site --port 18930 --trust-cloud-identity --mcp-port 18451",
		"apps secret site")
	pids := make(map[string]string)
	for unit, path := range map[string]string{
		"site": filepath.Join(f.root, "site-stub.pid"),
		"MCP":  filepath.Join(f.state, "site.mcp.pid"),
	} {
		deadline := time.Now().Add(5 * time.Second)
		for {
			body, err := os.ReadFile(path)
			if err == nil && len(body) > 0 {
				pids[unit] = strings.TrimSpace(string(body))
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s did not record its pid: %v", unit, err)
			}
			time.Sleep(50 * time.Millisecond)
		}
		if err := exec.Command("/bin/sh", "-c", `kill -0 "$1"`, "sh", pids[unit]).Run(); err != nil {
			t.Fatalf("%s did not stay running (pid %s): %v", unit, pids[unit], err)
		}
	}

	calls := f.calls()
	out, code = f.website([]string{secret, "FAKE_MCP_FAIL=1"}, "serve", f.site, "--name", "site")
	if code == 0 || f.calls() != calls {
		t.Fatalf("failed restart changed registration: exit %d\n%s\n%s", code, out, f.calls())
	}
	for unit, pid := range pids {
		if err := exec.Command("/bin/sh", "-c", `kill -0 "$1"`, "sh", pid).Run(); err != nil {
			t.Fatalf("failed restart stopped %s (pid %s): %v", unit, pid, err)
		}
	}

	out, code = f.website(nil, "stop", "--name", "site")
	if code != 0 || !strings.Contains(out, "stopped: site") {
		t.Errorf("stop: exit %d\n%s", code, out)
	}
	for unit, pid := range pids {
		deadline := time.Now().Add(5 * time.Second)
		for exec.Command("/bin/sh", "-c", `kill -0 "$1"`, "sh", pid).Run() == nil {
			if time.Now().After(deadline) {
				t.Fatalf("%s still running after stop (pid %s)", unit, pid)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

func TestServeMCPStartFailureDoesNotRegister(t *testing.T) {
	f := newFixture(t)
	if out, code := f.website(nil, "enable", f.site, "--site", "https://example.com"); code != 0 {
		t.Fatalf("enable: exit %d\n%s", code, out)
	}
	out, code := f.website([]string{"FAKE_MCP_FAIL=1"}, "serve", f.site, "--name", "site")
	if code == 0 {
		t.Fatalf("serve accepted a failed MCP listener:\n%s", out)
	}
	errorLog := filepath.Join(f.state, "site.mcp-error.log")
	wantAll(t, "MCP failure", out, "site MCP did not start", "cat '"+errorLog+"'", "retry website serve")
	body, err := os.ReadFile(errorLog)
	if err != nil || !strings.Contains(string(body), "fixture listener failed") {
		t.Errorf("missing failure detail in MCP log: %q, %v", body, err)
	}
	if got := f.calls(); got != "" {
		t.Errorf("failed startup called outpost: %q", got)
	}
	entries, err := filepath.Glob(filepath.Join(f.state, "site.mcp*.pid"))
	if err != nil || len(entries) != 0 {
		t.Errorf("failed startup left MCP pid files: %v, %v", entries, err)
	}
}

func TestWishesListAddRemoveJSONAndRefusals(t *testing.T) {
	f := newFixture(t)
	if out, code := f.website(nil, "enable", f.site, "--site", "https://example.com"); code != 0 {
		t.Fatalf("enable: exit %d\n%s", code, out)
	}

	// ls --json returns the default wishes and declared properties.
	out, code := f.website(nil, "wishes", "ls", f.site, "--json")
	if code != 0 {
		t.Fatalf("wishes ls --json: exit %d\n%s", code, out)
	}
	var lsResp struct {
		OK         bool           `json:"ok"`
		Error      string         `json:"error"`
		Properties map[string]any `json:"properties"`
		Wishes     []struct {
			ID    string            `json:"id"`
			Label string            `json:"label"`
			Patch map[string]string `json:"patch"`
		} `json:"wishes"`
	}
	if err := json.Unmarshal([]byte(out), &lsResp); err != nil || !lsResp.OK || len(lsResp.Wishes) != 6 {
		t.Fatalf("wishes ls --json bad response (%v):\n%s", err, out)
	}

	// CLI parity without --json.
	out, code = f.website(nil, "wishes", "ls", f.site)
	if code != 0 {
		t.Fatalf("wishes ls: exit %d\n%s", code, out)
	}
	wantAll(t, "wishes ls", out, "dark", "larger-text", "reduce-motion")

	// add --json with a valid declared property and value succeeds and persists.
	out, code = f.website(nil, "wishes", "add", f.site, "--id", "even-larger", "--label", "Even larger", "--patch", "text_size=larger", "--json")
	if code != 0 {
		t.Fatalf("wishes add --json: exit %d\n%s", code, out)
	}
	var addResp struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		Added struct {
			ID string `json:"id"`
		} `json:"added"`
		Wishes []struct {
			ID string `json:"id"`
		} `json:"wishes"`
	}
	if err := json.Unmarshal([]byte(out), &addResp); err != nil || !addResp.OK || addResp.Added.ID != "even-larger" || len(addResp.Wishes) != 7 {
		t.Fatalf("wishes add --json bad response (%v):\n%s", err, out)
	}

	// --dry-run validates without mutating site.json.
	out, code = f.website(nil, "wishes", "add", f.site, "--id", "dry", "--label", "Dry", "--patch", `{"theme":"dark"}`, "--dry-run", "--json")
	if code != 0 || !strings.Contains(out, `"dry_run": true`) && !strings.Contains(out, `"dry_run":true`) {
		t.Fatalf("wishes add --dry-run: exit %d\n%s", code, out)
	}

	// Entry outside declared properties is refused fail-closed, naming the property.
	before, _ := os.ReadFile(filepath.Join(f.site, "site.json"))
	out, code = f.website(nil, "wishes", "add", f.site, "--id", "bad-prop", "--label", "Bad prop", "--patch", "font_family=Comic", "--json")
	if code == 0 {
		t.Fatalf("undeclared property accepted:\n%s", out)
	}
	var errResp struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(out), &errResp); err != nil || errResp.OK || !strings.Contains(errResp.Error, "font_family") {
		t.Fatalf("undeclared property refusal (%v) must be JSON ok=false naming font_family:\n%s", err, out)
	}

	// Disallowed value for a declared property is also refused, naming the property.
	out, code = f.website(nil, "wishes", "add", f.site, "--id", "bad-val", "--label", "Bad val", "--patch", "theme=neon", "--json")
	if code == 0 {
		t.Fatalf("disallowed value accepted:\n%s", out)
	}
	if err := json.Unmarshal([]byte(out), &errResp); err != nil || errResp.OK || !strings.Contains(errResp.Error, "theme") {
		t.Fatalf("disallowed value refusal (%v) must be JSON ok=false naming theme:\n%s", err, out)
	}

	// Non-JSON refusal also names the property.
	out, code = f.website(nil, "wishes", "add", f.site, "--id", "bad-plain", "--label", "Bad plain", "--patch", "margin_left=99px")
	if code == 0 || !strings.Contains(out, "margin_left") {
		t.Fatalf("plain refusal exit=%d want margin_left:\n%s", code, out)
	}
	after, _ := os.ReadFile(filepath.Join(f.site, "site.json"))
	if string(before) != string(after) {
		t.Errorf("refused/dry-run commands modified site.json")
	}

	// rm --json removes the entry; removing an absent id fails cleanly.
	out, code = f.website(nil, "wishes", "rm", f.site, "--id", "even-larger", "--json")
	if code != 0 {
		t.Fatalf("wishes rm --json: exit %d\n%s", code, out)
	}
	var rmResp struct {
		OK      bool   `json:"ok"`
		Removed string `json:"removed"`
		Wishes  []any  `json:"wishes"`
	}
	if err := json.Unmarshal([]byte(out), &rmResp); err != nil || !rmResp.OK || rmResp.Removed != "even-larger" || len(rmResp.Wishes) != 6 {
		t.Fatalf("wishes rm --json bad response (%v):\n%s", err, out)
	}
	if out, code = f.website(nil, "wishes", "rm", f.site, "missing-id", "--json"); code == 0 || !strings.Contains(out, "missing-id") {
		t.Fatalf("missing rm exit=%d want missing-id:\n%s", code, out)
	}
}

// serve builds from the owner's active revision when an approval exists in
// BASHY_HOME/shape and passes SITE_SHAPE_* + SITE_VERSION to the server.
func TestServeBuildsFromActiveRevisionAndPassesFollowEnv(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	f := newFixture(t)
	if out, code := f.website(nil, "enable", f.site, "--site", "https://example.com"); code != 0 {
		t.Fatalf("enable: exit %d\n%s", code, out)
	}

	// Set up a managed src checkout and an approved active revision in HOME/.bashy.
	bashyHome := filepath.Join(f.root, "home", ".bashy")
	srcDir := filepath.Join(bashyHome, "src", "local", "site-shaping")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "site.json"), []byte(`{"site_url":"https://example.com","title":"Approved Rev"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "marker.txt"), []byte("from-approved-rev\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", srcDir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Owner", "GIT_AUTHOR_EMAIL=owner@example.com",
			"GIT_COMMITTER_NAME=Owner", "GIT_COMMITTER_EMAIL=owner@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-q")
	runGit("add", ".")
	runGit("commit", "-q", "-m", "approved")
	rev := runGit("rev-parse", "HEAD")

	stateDir := filepath.Join(bashyHome, "shape", "site-shaping", "owner%40example.com")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	stateBody := "{\n  \"schema\": \"bashy-shape-state-v1\",\n  \"active_revision\": \"" + rev + "\"\n}\n"
	if err := os.WriteFile(filepath.Join(stateDir, "state.json"), []byte(stateBody), 0o600); err != nil {
		t.Fatal(err)
	}

	// Replace fake go so it verifies the extracted revision tree and emits a
	// stub server that records the SITE_* environment variables it received.
	envDump := filepath.Join(f.root, "server-env.txt")
	markerDump := filepath.Join(f.root, "built-marker.txt")
	customGo := filepath.Join(f.root, "bin", "go-check")
	script := `#!/bin/sh
echo "$*" >> "$FAKE_GO_LOG"
dir="" out=""
while [ $# -gt 0 ]; do
  case "$1" in
    -C) dir="$2"; shift 2 ;;
    -o) out="$2"; shift 2 ;;
    *) shift ;;
  esac
done
[ -f "$dir/marker.txt" ] && cp "$dir/marker.txt" "` + markerDump + `"
case "$out" in /*) ;; *) out="$dir/$out" ;; esac
mkdir -p "$(dirname "$out")"
cat > "$out" <<'EOF'
#!/bin/sh
printf 'VERSION=%s\nAPP=%s\nHOME=%s\nGO=%s\n' "$SITE_VERSION" "$SITE_SHAPE_APP" "$SITE_SHAPE_HOME" "$SITE_GO_BIN" > "` + envDump + `"
for i in 1 2 3 4 5 6; do sleep 5; done
EOF
chmod +x "$out"
`
	if err := os.WriteFile(customGo, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	stub := filepath.Join(f.site, ".build", "site-shaping")
	t.Cleanup(func() { exec.Command("pkill", "-f", stub).Run() })

	out, code := f.website([]string{secret, "WEBSITE_GO_BIN=" + customGo}, "serve", f.site, "--name", "site", "--principal", "owner@example.com")
	if code != 0 {
		t.Fatalf("serve with active rev: exit %d\n%s", code, out)
	}
	t.Cleanup(func() { f.website(nil, "stop", "--name", "site") })

	if b, err := os.ReadFile(markerDump); err != nil || strings.TrimSpace(string(b)) != "from-approved-rev" {
		t.Errorf("serve did not build from active revision tree: err=%v got=%q", err, string(b))
	}

	deadline := time.Now().Add(5 * time.Second)
	var dumped string
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(envDump); err == nil && len(b) > 0 {
			dumped = string(b)
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	wantAll(t, "server env", dumped,
		"VERSION="+rev,
		"APP=site-shaping,site",
		"HOME="+bashyHome,
		"GO="+customGo)
}

func TestShapingHostTemporaryLog(t *testing.T) {
	f := newFixture(t)
	tmp := filepath.Join(f.root, "temporary files")
	if err := os.Mkdir(tmp, 0700); err != nil {
		t.Fatal(err)
	}
	env := []string{paired, attached, "TMPDIR=" + tmp, "BASHY_HOME=" + filepath.Join(f.root, "custom home")}
	pattern := filepath.Join(tmp, "shaping-host.*")
	out, code := f.host(env, "--dry-run", "up")
	if dirs, err := filepath.Glob(pattern); code != 0 || err != nil || len(dirs) != 0 {
		t.Fatalf("dry run: %v, %v, exit %d\n%s", dirs, err, code, out)
	}
	out, code = f.host(env, "up")
	dirs, err := filepath.Glob(pattern)
	if code != 0 || err != nil || len(dirs) != 1 {
		t.Fatalf("up: %v, %v, exit %d\n%s", dirs, err, code, out)
	}
	info, err := os.Stat(dirs[0])
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("expected private log directory: %v, %v", info, err)
	}
	log := filepath.Join(dirs[0], "outpost.log")
	if b, err := os.ReadFile(log); err != nil || !strings.Contains(string(b), "started") || !strings.Contains(out, log) {
		t.Fatalf("log %q: %s, %v\n%s", log, b, err, out)
	}
	if _, err := os.Stat(filepath.Join(f.root, "home", ".shaping-host-outpost.log")); !os.IsNotExist(err) {
		t.Errorf("unexpected home log: %v", err)
	}
}
