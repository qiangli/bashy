package main

import (
	"archive/zip"
	"crypto/ed25519"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Requires the product dependencies in the Go cache. All release inputs,
// including the key and the proxy, stay local to this run.
func TestYokeRelease(t *testing.T) {
	src := os.Getenv("YOKE_RELEASE_SRC")
	if src == "" {
		t.Skip("set YOKE_RELEASE_SRC to the yoke checkout")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	src, err := filepath.Abs(src)
	must(err)
	t.Chdir("../..")
	root, err := os.Getwd()
	must(err)
	home, err := os.MkdirTemp(root, ".pack-test-")
	must(err)
	defer os.RemoveAll(home)
	join := filepath.Join
	write := func(path string, b []byte) {
		t.Helper()
		must(os.MkdirAll(filepath.Dir(path), 0700))
		must(os.WriteFile(path, b, 0600))
	}
	read := func(path string) []byte { t.Helper(); b, e := os.ReadFile(path); must(e); return b }
	pub, key, err := ed25519.GenerateKey(nil)
	must(err)
	out, public, seed := join(home, "candidate"), join(home, "public"), join(home, "seed")
	write(public, pub)
	write(seed, key.Seed())
	must(yokeRelease([]string{"yoke-pack", src, out, public, seed}))
	const module = "github.com/dhnt/yoke-hashes"
	const version = "v0.1.0"
	proxy := join(home, "proxy")
	prefix := join(proxy, module, "@v", version)
	hashes := join(out, "hashes")
	write(prefix+".mod", read(join(hashes, "go.mod")))
	write(prefix+".info", []byte(`{"Version":"v0.1.0","Time":"2026-01-01T00:00:00Z"}`))
	f, err := os.Create(prefix + ".zip")
	must(err)
	z := zip.NewWriter(f)
	must(filepath.WalkDir(hashes, func(path string, d fs.DirEntry, e error) error {
		if e != nil || d.IsDir() {
			return e
		}
		name, e := filepath.Rel(hashes, path)
		if e != nil {
			return e
		}
		w, e := z.Create(module + "@" + version + "/" + filepath.ToSlash(name))
		if e != nil {
			return e
		}
		_, e = w.Write(read(path))
		return e
	}))
	must(z.Close())
	must(f.Close())
	proxy = filepath.ToSlash(proxy)
	if runtime.GOOS == "windows" {
		proxy = "/" + proxy
	}
	cacheBytes, err := exec.Command("go", "env", "GOMODCACHE").Output()
	must(err)
	originalCache := strings.TrimSpace(string(cacheBytes))
	cache := join(home, "modules")
	t.Setenv("GOPROXY", (&url.URL{Scheme: "file", Path: proxy}).String())
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GONOPROXY", "none")
	t.Setenv("GOFLAGS", "-modcacherw")
	t.Setenv("GOMODCACHE", cache)
	check := []string{"yoke-check", src, out, public}
	must(yokeRelease(check))
	sig := join(out, "SHA256SUMS.sig")
	good := read(sig)
	write(sig, make([]byte, len(good)))
	if err := yokeRelease(check); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("bad signature: %v", err)
	}
	write(sig, good)
	file := join(out, "packs", runtime.GOOS+"-"+runtime.GOARCH, "manifest.json")
	pin, err := Digest(file)
	must(err)
	bin := join(home, "bin")
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	run := func(c *exec.Cmd, want string, success bool) {
		t.Helper()
		b, e := c.CombinedOutput()
		if (e == nil) != success || !strings.Contains(string(b), want) {
			t.Fatalf("%v: %v, want %q, got %s", c.Args, e, want, b)
		}
	}
	flags := "-s -w -X github.com/bashsharp/bashsharp/cli.bashVersion=5.3.0(1)-bashy-" + version +
		" -X github.com/qiangli/outpost/internal/agent.releaseTag=" + version +
		" -X github.com/qiangli/bashy/internal/agentos.firstPackSHA256=" + pin
	args := []string{"build", "-ldflags", flags, "-o", bin + string(filepath.Separator)}
	// Exercise both candidate trees before the new module pin is available.
	mod := join(home, "candidate.mod")
	write(mod, read("go.mod"))
	write(join(home, "candidate.sum"), read("go.sum"))
	run(exec.Command("go", "mod", "edit", "-modfile="+mod, "-replace=github.com/qiangli/yoke="+src), "", true)
	args = append(args, "-modfile="+mod)
	args = append(args, "./cmd/bashy", "./cmd/sh", "github.com/qiangli/bash/cmd/bash", "github.com/qiangli/outpost/cmd/outpost")
	build := exec.Command("go", args...)
	build.Env = append(os.Environ(), "GOFLAGS=", "GOPROXY=off", "GOMODCACHE="+originalCache)
	run(build, "", true)
	installed := join(home, "installed")
	exe := join(bin, "bashy"+suffix)
	state := join(home, ".bashy")
	invoke := func(want string, ok bool, args ...string) {
		t.Helper()
		c := exec.Command(exe, args...)
		c.Dir = home
		c.Env = append(os.Environ(), "HOME="+home, "USERPROFILE="+home, "BASHY_HOME="+state, "BASHY_WAKEUP_DAYS=0", "GOPROXY=off", "BASHY_SELF_VERSION=", "BASHY_EXE=", "BASHY_AGENT=")
		run(c, want, ok)
	}
	invoke("active none", true, "yoke", "status")
	invoke("", true, "self", "install", "--dir", installed, "--no-defaults")
	exe = join(installed, "bashy"+suffix)
	sums := func() [2]string {
		a, e := Digest(exe)
		must(e)
		b, e := Digest(join(installed, "outpost"+suffix))
		must(e)
		return [2]string{a, b}
	}
	before := sums()
	const active = "active v0.1.0 (0 commands)"
	invoke(active, true, "yoke", "status")
	invoke("active none", true, "yoke", "update", "--undo")
	incoming := join(state, "yoke", "incoming", version, "manifest.json")
	write(incoming, read(file))
	invoke(active, true, "yoke", "update", version)
	invoke("built-in-ok", true, "-c", "echo built-in-ok")
	write(incoming, append(read(file), ' '))
	invoke("SHA-256 mismatch", false, "yoke", "update", version)
	invoke(active, true, "yoke", "status")
	invoke("active none", true, "yoke", "update", "--undo")
	invoke("active none", true, "yoke", "status")
	if sums() != before {
		t.Fatal("base binaries changed")
	}
	t.Logf("unchanged bashy %s outpost %s", before[0], before[1])
}
