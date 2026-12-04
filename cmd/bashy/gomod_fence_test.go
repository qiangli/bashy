package main

import (
	"archive/zip"
	"bytes"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const gomodFixtureFence = `~~~gomod as mod
module example.com/fenced-app

go 1.23.0

require example.com/fenced-dep v1.2.3
~~~
`

func TestGomodFenceReadsPinnedModule(t *testing.T) {
	cwd := t.TempDir()
	cache := t.TempDir()
	goName := "go"
	if runtime.GOOS == "windows" {
		goName += ".exe"
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", goName)
	// A non-root test runner must be able to remove the private module cache.
	env := []string{
		"GOENV=off", "GOFLAGS=-modcacherw", "GOWORK=off", "GOTOOLCHAIN=local", "GO111MODULE=on",
		"GOPATH=" + t.TempDir(), "GOMODCACHE=" + cache,
		"GOSUMDB=off", "GOPRIVATE=", "GONOPROXY=", "GONOSUMDB=",
		"GOROOT=" + runtime.GOROOT(),
	}
	check := exec.CommandContext(t.Context(), goBin, "env", "GOMOD")
	check.Dir = cwd
	check.Env = append(os.Environ(), env...)
	if out, err := check.CombinedOutput(); err != nil || !strings.EqualFold(strings.TrimSpace(string(out)), os.DevNull) {
		t.Fatalf("caller must be outside all Go modules: go env GOMOD = %q, %v", out, err)
	}

	// Seed the private tool cache with the test's own SDK to exercise normal
	// processor resolution without provisioning a second Go installation.
	binCache := t.TempDir()
	toolRoot := filepath.Join(binCache, "go", "fixture")
	cachedGo := filepath.Join(toolRoot, "go", "bin", goName)
	if err := os.MkdirAll(filepath.Dir(cachedGo), 0o755); err != nil {
		t.Fatal(err)
	}
	goData, err := os.ReadFile(goBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cachedGo, goData, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(toolRoot, ".binmgr-tree-complete"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	const readme = "README from example.com/fenced-dep v1.2.3\n"
	proxy := writeGomodFixtureProxy(t, readme)
	env = append(env, "GOPROXY="+proxy, "BASHY_OFFLINE=1",
		"BASHY_BIN_CACHE="+binCache, "BASHY_GO_VERSION=fixture",
		"HOME="+t.TempDir(), "LOCALAPPDATA="+t.TempDir(), "XDG_CACHE_HOME="+t.TempDir(),
		"BASHY_HOME="+t.TempDir(), "BASHY_AUDIT=0", "BASHY_OUTPUT_REDUCE=off")
	app := filepath.Join(cwd, "read-pinned.bsh")
	script := gomodFixtureFence + `set -e
mod.download()
moduleDir := mod.dir("example.com/fenced-dep")
test -n "$moduleDir"
cat "$moduleDir/README.txt"
`
	if err := os.WriteFile(app, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	out, diag, code := runBashyEntry(t, cwd, env, "--bashsharp", app)
	if code != 0 || out != readme {
		t.Fatalf("one-file gomod app: exit=%d stdout=%q stderr=%q", code, out, diag)
	}
	entries, err := os.ReadDir(cwd)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(app) {
		t.Fatalf("caller directory contains unexpected files: %v", entries)
	}
}

func TestGomodFenceReadOnlyGuard(t *testing.T) {
	for _, tc := range []struct {
		name string
		call string
	}{
		{"download", "mod.download()"},
		{"dir", `mod.dir("example.com/fenced-dep")`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := gomodFixtureFence + "@guard(\"read\")\nfunction guarded() {\n" + tc.call + "\n}\nguarded\n"
			env := []string{"BASHY_HOME=" + t.TempDir(), "BASHY_AUDIT=0", "BASHY_OUTPUT_REDUCE=off", "BASHY_OFFLINE=1"}
			out, diag, code := runBashyEntry(t, t.TempDir(), env, "--bashsharp", "-c", script)
			if code != 126 || !strings.Contains(diag, "mod."+tc.name+": declared effects net,write exceed the guard") {
				t.Fatalf("guarded %s: want denial with exit 126, got exit=%d stdout=%q stderr=%q", tc.name, code, out, diag)
			}
		})
	}
}

func writeGomodFixtureProxy(t *testing.T, readme string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "example.com", "fenced-dep", "@v")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const manifest = "module example.com/fenced-dep\n\ngo 1.23.0\n"
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	for _, file := range []struct{ name, content string }{
		{"go.mod", manifest},
		{"README.txt", readme},
	} {
		entry, err := zw.Create("example.com/fenced-dep@v1.2.3/" + file.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(file.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string][]byte{
		"v1.2.3.mod":  []byte(manifest),
		"v1.2.3.info": []byte(`{"Version":"v1.2.3","Time":"2026-01-01T00:00:00Z"}`),
		"v1.2.3.zip":  archive.Bytes(),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.ToSlash(root)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}
