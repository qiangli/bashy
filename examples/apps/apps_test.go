package apps

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
)

func approvalSnapshot(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	files := map[string][32]byte{}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type().IsRegular() {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files[path] = sha256.Sum256(b)
		}
		return nil
	})
	if err != nil && !(os.IsNotExist(err) && len(files) == 0) {
		t.Fatal("could not snapshot the approval store", err)
	}
	return files
}

func TestGoFence(t *testing.T) {
	realStore := ask.Dir()
	before := approvalSnapshot(t, realStore)
	t.Cleanup(func() {
		if after := approvalSnapshot(t, realStore); !reflect.DeepEqual(before, after) {
			t.Error("the fixture suite changed the caller's approval store")
		}
	})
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
	add, guide := run("add", "YouTube"), run("guide", "YouTube")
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
