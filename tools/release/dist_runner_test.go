package main

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDistRunnerLeavesSharedModuleCacheUnchanged(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("the runner script verifies on Darwin and Linux hosts")
	}
	root := t.TempDir()
	// Run the real fetch script with the host implementations of its two applets.
	bashy := filepath.Join(root, "bashy-fixture")
	write(t, bashy, `#!/bin/sh
case "$1" in
  sha256sum) shift; if command -v sha256sum >/dev/null; then exec sha256sum "$@"; fi; exec shasum -a 256 "$@" ;;
  gzip) shift; exec gzip "$@" ;;
  *) exec /bin/sh "$@" ;;
esac
`)
	if err := os.Chmod(bashy, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY", bashy)
	source := filepath.Join(root, "bashy")
	checkout := filepath.Join(root, "yoke")
	shared := filepath.Join(root, "shared")
	proxy := filepath.Join(root, "proxy")
	assets := filepath.Join(root, "assets")
	const module, version = "github.com/qiangli/yoke", "v0.0.1"
	const tag = "bashy-v0.21.2-15"
	const bundle = "fixture signature over the raw executable"
	runner := []byte("fixture runner executable")
	trustedRoot := []byte(`{"fixture":"trusted-root"}`)
	files := map[string]string{
		"go.mod": "module " + module + "\n\ngo 1.27.0\n",
		runnerEmbed + "/extract.go": fmt.Sprintf(`package runner_embed
const releaseVersion = %q
const releaseIdentity = "https://github.com/qiangli/ollama/.github/workflows/bashy-build.yml@refs/tags/%s"
var releaseSHA256 = map[string]string{
"linux/amd64": "%x",
"linux/arm64": "%x",
}
`, tag, tag, sha256.Sum256(runner), sha256.Sum256(runner)),
		"pkg/binmgr/sigstore/trusted_root.json": string(trustedRoot),
		"pkg/binmgr/sigstore.go":                fmt.Sprintf("package binmgr\nconst trustedRootSHA256 = \"%x\"\n", sha256.Sum256(trustedRoot)),
	}
	var moduleZip bytes.Buffer
	zw := zip.NewWriter(&moduleZip)
	for name, contents := range files {
		write(t, filepath.Join(checkout, name), contents)
		entry, err := zw.Create(module + "@" + version + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(contents)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	proxyVersion := filepath.Join(proxy, module, "@v", version)
	write(t, proxyVersion+".zip", moduleZip.String())
	write(t, proxyVersion+".mod", files["go.mod"])
	write(t, proxyVersion+".info", `{"Version":"v0.0.1"}`)
	write(t, filepath.Join(source, "go.mod"), "module fixture\n\ngo 1.27.0\n\nrequire "+module+" "+version+"\n")
	script, err := os.ReadFile("../../scripts/fetch-signed-runner.sh")
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(source, "scripts/fetch-signed-runner.sh"), string(script))
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	if _, err := gz.Write(runner); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"linux-amd64", "linux-arm64"} {
		asset := filepath.Join(assets, "runner-"+target)
		write(t, asset+".gz", compressed.String())
		write(t, asset+".gz.sigstore.json", "fixture signature over the gzip")
		write(t, asset+".sigstore.json", bundle)
	}
	cosign := filepath.Join(root, "cosign")
	write(t, cosign, "#!/bin/sh\n[ \"$1\" = verify-blob ]\n")
	if err := os.Chmod(cosign, 0o755); err != nil {
		t.Fatal(err)
	}

	env := currentEnviron().with("BASHY", bashy, "GOWORK", "off", "GOTOOLCHAIN", "local", "GOENV", "off",
		"GOFLAGS", "", "GOMODCACHE", shared, "GOPROXY", (&url.URL{Scheme: "file", Path: proxy}).String(),
		"GOSUMDB", "off", "GOPRIVATE", "", "GONOPROXY", "none",
		"COSIGN_BIN", cosign, "ALLOW_UNPINNED_COSIGN", "1", "RUNNER_BASE_URL", "file://"+assets)
	delete(env, "YOKE_DIR")
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	runGo := func(env environ, args ...string) string {
		t.Helper()
		cmd := command(append([]string{goBin}, args...), source, env)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGo(env, "mod", "download", module)
	t.Cleanup(func() {
		if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err == nil && entry.IsDir() {
				return os.Chmod(path, 0o755)
			}
			return err
		}); err != nil {
			t.Errorf("make fixture cache removable: %v", err)
		}
	})
	env["GOPROXY"] = "off"
	if got := runGo(env, "mod", "verify"); got != "all modules verified" {
		t.Fatalf("initial shared cache verification: %s", got)
	}
	before := snapshotModuleCache(t, shared)
	logs := filepath.Join(root, "logs")
	if err := os.Mkdir(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	d := &Dist{cache: shared, work: filepath.Join(root, "work"), logs: logs, deadline: time.Now().Add(time.Minute),
		env: env, sources: map[string]string{"bashy": source, "yoke": checkout}}
	if err := d.prepareModuleCache(); err != nil {
		t.Fatal(err)
	}
	runGo(d.env, "mod", "download", module)
	d.mutableYoke = runGo(d.env, "list", "-mod=readonly", "-m", "-f", "{{.Dir}}", module)
	checkStage := func(err error, log string) {
		t.Helper()
		if err != nil {
			contents, _ := os.ReadFile(filepath.Join(logs, log))
			t.Fatalf("%v\n%s", err, contents)
		}
	}
	checkStage(d.warmRunnerCache(), "signed-runner-cache.log")
	if _, err := os.Stat(filepath.Join(root, "signed-runner", tag+"-runner-linux-amd64.gz")); err != nil {
		t.Fatalf("warm-up did not cache the runner: %v", err)
	}
	if _, err := os.Stat(filepath.Join(checkout, runnerEmbed, "ycode-runner.gz")); !os.IsNotExist(err) {
		t.Fatalf("warm-up staged a runner in the checkout: %v", err)
	}

	// An inherited module path must never override the target's private copy.
	d.env["YOKE_DIR"] = filepath.Join(shared, module+"@"+version)
	workspace := filepath.Join(d.work, "linux", "arm64")
	target, err := d.targetModuleEnv(workspace, "linux", "arm64")
	if err != nil {
		t.Fatal(err)
	}
	checkStage(d.stageRunner("linux", "arm64", source, target), "linux_arm64-runner.log")
	targetYoke := runGo(target, "list", "-mod=readonly", "-m", "-f", "{{.Dir}}", module)
	for name, want := range map[string]string{"ycode-runner.gz": compressed.String(), "ycode-runner.sigstore.json": bundle} {
		got, err := os.ReadFile(filepath.Join(targetYoke, runnerEmbed, name))
		if err != nil || string(got) != want {
			t.Errorf("target runner %s did not contain the staged asset: %v", name, err)
		}
	}
	if got := runGo(env, "mod", "verify"); got != "all modules verified" {
		t.Errorf("shared cache verification after staging: %s", got)
	}
	if after := snapshotModuleCache(t, shared); !reflect.DeepEqual(before, after) {
		t.Error("release runner stages changed the shared module cache")
	}
}

func TestIsolatedModcacheRequiresPrivateRunnerDirectory(t *testing.T) {
	shared := t.TempDir()
	module := filepath.Join(shared, "github.com/qiangli/yoke@v0.0.1")
	embed := filepath.Join(t.TempDir(), "runner_embed")
	write(t, filepath.Join(embed, "ycode-runner.gz"), "original runner")
	if err := os.MkdirAll(filepath.Join(module, "external/ollama"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(embed, filepath.Join(module, runnerEmbed)); err != nil {
		t.Skipf("requires symlinks: %v", err)
	}
	before := snapshotModuleCache(t, embed)
	_, err := IsolatedModcache(shared, filepath.Join(t.TempDir(), "overlay"), module)
	wantErr(t, err, "runner embed path is not a private directory")
	_, err = IsolatedModcache(shared, filepath.Join(t.TempDir(), "overlay"), module+"-missing")
	wantErr(t, err, "was not copied from module cache")
	if after := snapshotModuleCache(t, embed); !reflect.DeepEqual(before, after) {
		t.Error("overlay setup changed the linked runner directory")
	}
}

type cacheEntry struct {
	mode fs.FileMode
	data string
}

func snapshotModuleCache(t *testing.T, root string) map[string]cacheEntry {
	t.Helper()
	snapshot := map[string]cacheEntry{}
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		var data []byte
		if info.Mode().IsRegular() {
			data, err = os.ReadFile(path)
		}
		snapshot[path] = cacheEntry{info.Mode(), string(data)}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return snapshot
}
