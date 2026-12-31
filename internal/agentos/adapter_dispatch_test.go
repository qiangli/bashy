// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/bashy/internal/agentos/adapterembed/layout"
	"github.com/qiangli/yoke/pkg/shape/slot"
	"github.com/qiangli/yoke/pkg/src"
)

func TestResolveAdapterScriptFindsPilotStats(t *testing.T) {
	t.Setenv(adaptersRootEnv, "")
	got := resolveAdapterScript("yoke", "stats")
	if got == "" {
		t.Fatal("resolveAdapterScript(yoke, stats) returned empty path")
	}
	if !strings.HasSuffix(filepath.ToSlash(got), "/yoke/stats/stats.bsh") {
		t.Fatalf("resolveAdapterScript(yoke, stats) = %q, want .../yoke/stats/stats.bsh", got)
	}
}

func TestResolveAdapterScriptHonorsOverride(t *testing.T) {
	tmp := t.TempDir()
	script := filepath.Join(tmp, "yoke", "stats", "stats.bsh")
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("#!/usr/bin/env -S bashy --bashsharp\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(adaptersRootEnv, tmp)
	if got := resolveAdapterScript("yoke", "stats"); got != script {
		t.Fatalf("resolveAdapterScript with override = %q, want %q", got, script)
	}
	if got := resolveAdapterScript("yoke", "missing"); got != "" {
		t.Fatalf("resolveAdapterScript for missing entry = %q, want empty", got)
	}
}

func TestAdapterScriptPathNormalizesWindowsSeparators(t *testing.T) {
	const in = `C:\fixture\AppData\Local\bashy\yoke\sprint\sprint.bsh`
	const want = `C:/fixture/AppData/Local/bashy/yoke/sprint/sprint.bsh`
	if got := adapterScriptPathForOS(in, "windows"); got != want {
		t.Fatalf("adapterScriptPathForOS(%q, windows) = %q, want %q", in, got, want)
	}
	if got := adapterScriptPathForOS(in, "linux"); got != in {
		t.Fatalf("non-Windows adapter path changed: %q", got)
	}
}

func TestResolveGoAdapterFetchesPinnedSourceBeforeEmbeddedFallback(t *testing.T) {
	origRoots := adapterCandidateRoots
	origFetch := adapterSourceFetch
	origBuildsGo := embeddedAdapterBuildsGo
	adapterCandidateRoots = func() []string { return nil }
	// yoke/sprint as shipped carries "# bashy-inproc-fallback" (0661e0ea),
	// so the real predicate is false for it; stub it true only for the
	// sprint wrapper to exercise the fetch-first branch honestly.
	embeddedAdapterBuildsGo = func(relSlash string) bool {
		return relSlash == "yoke/sprint/sprint.bsh"
	}
	t.Cleanup(func() {
		adapterCandidateRoots = origRoots
		adapterSourceFetch = origFetch
		embeddedAdapterBuildsGo = origBuildsGo
	})

	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv(adaptersRootEnv, "")
	fetches := 0
	adapterSourceFetch = func(gotHome string) error {
		if gotHome != home {
			t.Fatalf("fetch home = %q, want %q", gotHome, home)
		}
		fetches++
		seedSrcRepo(t, home, "github.com/qiangli/bashy", map[string]string{
			"yoke/sprint/sprint.bsh": "#!/usr/bin/env bashy\n",
		})
		return nil
	}

	want := filepath.Join(src.SrcDir(home), "github.com", "qiangli", "bashy", "yoke", "sprint", "sprint.bsh")
	if got := resolveAdapterScript("yoke", "sprint"); got != adapterScriptPath(want) {
		t.Fatalf("resolveAdapterScript after source fetch = %q, want %q", got, adapterScriptPath(want))
	}
	if fetches != 1 {
		t.Fatalf("Go-backed embedded adapter source fetches = %d, want 1", fetches)
	}
	if got := resolveAdapterScript("examples", "today"); got == "" {
		t.Fatal("shell-only embedded adapter did not resolve")
	}
	if fetches != 1 {
		t.Fatalf("shell-only embedded adapter triggered source fetch; total = %d", fetches)
	}
}

// Mirror case: yoke/sprint as shipped carries "# bashy-inproc-fallback"
// (0661e0ea), so with the real predicate the resolver must return the
// embedded copy and make zero fetches.
func TestResolveSprintAsShippedUsesEmbeddedWithoutFetch(t *testing.T) {
	origRoots := adapterCandidateRoots
	origFetch := adapterSourceFetch
	adapterCandidateRoots = func() []string { return nil }
	t.Cleanup(func() {
		adapterCandidateRoots = origRoots
		adapterSourceFetch = origFetch
	})

	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv(adaptersRootEnv, "")
	fetches := 0
	adapterSourceFetch = func(string) error {
		fetches++
		return nil
	}

	if embeddedAdapterBuildsGo("yoke/sprint/sprint.bsh") {
		t.Fatal("yoke/sprint as shipped must not be classified as building Go beside its wrapper")
	}
	got := resolveAdapterScript("yoke", "sprint")
	if got == "" {
		t.Fatal("resolveAdapterScript(yoke, sprint) returned empty path")
	}
	if strings.HasPrefix(got, src.SrcDir(home)) {
		t.Fatalf("resolveAdapterScript(yoke, sprint) = %q, want embedded cache path, not fetched source under %q", got, src.SrcDir(home))
	}
	if !strings.HasSuffix(filepath.ToSlash(got), "/yoke/sprint/sprint.bsh") {
		t.Fatalf("resolveAdapterScript(yoke, sprint) = %q, want .../yoke/sprint/sprint.bsh", got)
	}
	if fetches != 0 {
		t.Fatalf("yoke/sprint as shipped triggered %d source fetches, want 0", fetches)
	}
}

func TestMissingGoAdapterSourceReportsFailureWithUnderlyingText(t *testing.T) {
	roots, fetch := adapterCandidateRoots, adapterSourceFetch
	adapterCandidateRoots = func() []string { return nil }
	adapterSourceFetch = func(string) error { return errors.New("offline fixture") }
	t.Cleanup(func() { adapterCandidateRoots, adapterSourceFetch = roots, fetch })
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("BASHY_ADAPTER_CACHE", filepath.Join(t.TempDir(), "adapters"))
	t.Setenv(adaptersRootEnv, "")
	out, errText, code := captureCommandAdapterRun(t, "yoke", "schedule", "schedule", []string{"list", "--json"})
	if code != 127 || out != "" || !strings.Contains(errText, "adapter yoke/schedule cannot be built") ||
		!strings.Contains(errText, "bashy src fetch bashy") || !strings.Contains(errText, "underlying error:") {
		t.Fatalf("missing source: code=%d stdout=%q stderr=%q", code, out, errText)
	}
}

func TestGoAdapterFailureClassification(t *testing.T) {
	root := t.TempDir()
	buildDir := filepath.Join(root, "yoke", "schedule")
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if adapterHasGoModule(buildDir) {
		t.Fatal("unexpected source")
	}
	if err := os.WriteFile(filepath.Join(root, "yoke", "go.mod"), []byte("module example.com/test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !adapterHasGoModule(buildDir) {
		t.Fatal("parent module not found")
	}
	cache := filepath.Join(root, "adapters")
	bin := adapterCachedBinary([]string{adapterCacheEnvKey + "=" + cache}, "yoke", "schedule")
	if bin != filepath.Join(cache, "yoke", "schedule") {
		t.Fatalf("cache binary = %q", bin)
	}
	if isExecutableFile(bin) {
		t.Fatal("unexpected cached adapter")
	}
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 7\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !isExecutableFile(bin) {
		t.Fatal("cached executable not found")
	}
}

func TestGoAdapterBuildFailureMessages(t *testing.T) {
	root := t.TempDir()
	buildDir := filepath.Join(root, "yoke", "schedule")
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		t.Fatal(err)
	}
	underlying := "gotoolchain: fetch release index: offline\n"
	var out bytes.Buffer
	if code := reportAdapterBuildFailure(&out, "schedule", "yoke", "schedule", buildDir, underlying, 1); code != 127 || !strings.Contains(out.String(), "bashy src fetch bashy") || !strings.Contains(out.String(), underlying) {
		t.Fatalf("missing source: code=%d output=%q", code, out.String())
	}
	if err := os.WriteFile(filepath.Join(root, "yoke", "go.mod"), []byte("module example.com/test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := reportAdapterBuildFailure(&out, "schedule", "yoke", "schedule", buildDir, underlying, 1); code != 1 || !strings.Contains(out.String(), "adapter yoke/schedule build in "+buildDir) || !strings.Contains(out.String(), "bashy go version") || !strings.Contains(out.String(), underlying) {
		t.Fatalf("source present: code=%d output=%q", code, out.String())
	}
	// A missing toolchain is named with the provisioning command, however
	// the stack phrased the absence; an ordinary build error is not.
	for _, stderr := range []string{
		"gotoolchain: fetch release index: offline\n",
		"network access is sealed: go1.27.4 toolchain not in local artifact store\n",
		"go toolchain not found on PATH\n",
		"bashy: go: command not found\n",
		"exec: \"go\": executable file not found in $PATH\n",
	} {
		out.Reset()
		if code := reportAdapterBuildFailure(&out, "schedule", "yoke", "schedule", buildDir, stderr, 1); code != 1 || !strings.Contains(out.String(), "Go toolchain unavailable; run bashy go version with network access to provision it, then bashy schedule again.") || !strings.Contains(out.String(), strings.TrimSpace(stderr)) {
			t.Fatalf("missing toolchain %q: code=%d output=%q", stderr, code, out.String())
		}
	}
	// Another missing tool is not a missing Go toolchain.
	for _, stderr := range []string{
		"exec: \"gcc\": executable file not found in $PATH\n",
		"cargo not found\n",
	} {
		out.Reset()
		if code := reportAdapterBuildFailure(&out, "schedule", "yoke", "schedule", buildDir, stderr, 1); code != 1 || strings.Contains(out.String(), "bashy go version") {
			t.Fatalf("other missing tool %q must not blame the toolchain: code=%d output=%q", stderr, code, out.String())
		}
	}
	out.Reset()
	if code := reportAdapterBuildFailure(&out, "schedule", "yoke", "schedule", buildDir, "main.go:3:1: undefined: frobnicate\n", 1); code != 1 || strings.Contains(out.String(), "bashy go version") {
		t.Fatalf("ordinary build error must not blame the toolchain: code=%d output=%q", code, out.String())
	}
}

func TestCachedGoAdapterFailurePassesThrough(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX executable fixture")
	}
	roots, fetch := adapterCandidateRoots, adapterSourceFetch
	adapterCandidateRoots = func() []string { return nil }
	adapterSourceFetch = func(string) error { return errors.New("offline fixture") }
	t.Cleanup(func() { adapterCandidateRoots, adapterSourceFetch = roots, fetch })
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv(adaptersRootEnv, "")
	cache := filepath.Join(home, "adapters")
	t.Setenv(adapterCacheEnvKey, cache)
	bin := filepath.Join(cache, "yoke", "schedule")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho adapter-failed >&2\nexit 7\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, errText, code := captureCommandAdapterRun(t, "yoke", "schedule", "schedule", nil)
	if code != 7 || out != "" || errText != "adapter-failed\n" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errText)
	}
}

func TestCachedGoAdapterRunsWithoutSource(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX executable")
	}
	roots, fetch := adapterCandidateRoots, adapterSourceFetch
	adapterCandidateRoots = func() []string { return nil }
	adapterSourceFetch = func(string) error { return errors.New("offline fixture") }
	t.Cleanup(func() { adapterCandidateRoots, adapterSourceFetch = roots, fetch })
	t.Setenv(adaptersRootEnv, "")
	for _, layout := range []string{"default", "explicit"} {
		t.Run(layout, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("BASHY_HOME", home)
			t.Setenv("XDG_CACHE_HOME", "")
			cache := filepath.Join(home, ".cache", "bashy", "adapters")
			if layout == "explicit" {
				cache = filepath.Join(t.TempDir(), "adapters")
				t.Setenv("BASHY_ADAPTER_CACHE", cache)
			} else {
				t.Setenv("BASHY_ADAPTER_CACHE", "")
			}
			for _, adapter := range [][2]string{{"yoke", "delegate"}, {"toolchain", "git-scm"}} {
				folder, entry := adapter[0], adapter[1]
				bin := filepath.Join(cache, folder, entry)
				if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf 'cached-adapter\\n'\n"), 0o755); err != nil {
					t.Fatal(err)
				}
				out, errText, code := captureCommandAdapterRun(t, folder, entry, entry, nil)
				if code != 0 || out != "cached-adapter\n" || errText != "" {
					t.Fatalf("cached %s/%s: code=%d stdout=%q stderr=%q", folder, entry, code, out, errText)
				}
			}
		})
	}
}

func captureCommandAdapterRun(t *testing.T, folder, entry, invokedAs string, args []string) (string, string, int) {
	t.Helper()
	origOut, origErr := os.Stdout, os.Stderr
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		_ = outR.Close()
		_ = outW.Close()
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = outW, errW

	var outBuf, errBuf bytes.Buffer
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(&outBuf, outR)
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(&errBuf, errR)
	}()

	code := runCommandAdapter(folder, entry, invokedAs, args)

	os.Stdout, os.Stderr = origOut, origErr
	_ = outW.Close()
	_ = errW.Close()
	wg.Wait()
	_ = outR.Close()
	_ = errR.Close()
	return outBuf.String(), errBuf.String(), code
}

func TestEmbeddedAdaptersMatchSourceTree(t *testing.T) {
	root, ok := findBashySourceRoot(".")
	if !ok {
		t.Fatal("cannot locate bashy source root")
	}

	embedded := map[string][]byte{}
	err := fs.WalkDir(adapterembed.FS, ".", func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() || p == "examples-index.txt" || p == "examples-scope.txt" {
			return nil
		}
		raw, err := fs.ReadFile(adapterembed.FS, p)
		if err != nil {
			return err
		}
		embedded[p] = raw
		return nil
	})
	if err != nil {
		t.Fatalf("walk adapterembed.FS: %v", err)
	}
	if len(embedded) == 0 {
		t.Fatal("adapterembed.FS contains zero embedded .bsh files")
	}

	onDisk := map[string][]byte{}
	for _, folder := range layout.Folders {
		srcDir := filepath.Join(root, folder)
		err := filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return werr
			}
			if d.IsDir() {
				if d.Name() == ".git" || d.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			relSlash := filepath.ToSlash(rel)
			if !layout.ShouldEmbed(relSlash) {
				return nil
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			onDisk[relSlash] = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
			for _, file := range layout.Companions(relSlash, raw) {
				data, err := os.ReadFile(filepath.Join(filepath.Dir(p), filepath.FromSlash(file.Runtime)))
				if os.IsNotExist(err) && file.Optional {
					continue
				}
				if err != nil {
					return err
				}
				embeddedPath := path.Join(path.Dir(relSlash), file.Embedded)
				onDisk[embeddedPath] = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", srcDir, err)
		}
	}

	for p, want := range onDisk {
		got, exists := embedded[p]
		if !exists {
			t.Errorf("missing embedded adapter %s (run `go generate ./internal/agentos/adapterembed`)", p)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("embedded adapter %s drifted from source tree (run `go generate ./internal/agentos/adapterembed`)", p)
		}
	}
	for p := range embedded {
		if _, exists := onDisk[p]; !exists {
			t.Errorf("stale embedded adapter %s no longer in source tree (run `go generate ./internal/agentos/adapterembed`)", p)
		}
	}

	// Every adaptedVerbs and customAgentCLIEntries route must be backed by an embedded .bsh.
	for verb, fe := range adaptedVerbs {
		if fe[0] == "optional" {
			// optional/ lives in dhnt/optional and is no longer embedded.
			continue
		}
		p := fe[0] + "/" + fe[1] + "/" + fe[1] + ".bsh"
		if _, exists := embedded[p]; !exists {
			t.Errorf("adaptedVerbs[%q] -> %s is missing from adapterembed.FS", verb, p)
		}
	}
	for tool := range customAgentCLIEntries {
		p := "yoke/" + tool + "/" + tool + ".bsh"
		if _, exists := embedded[p]; !exists {
			t.Errorf("customAgentCLIEntries[%q] -> %s is missing from adapterembed.FS", tool, p)
		}
	}
	if _, exists := embedded["yoke/agent-cli/agent-cli.bsh"]; !exists {
		t.Error("yoke/agent-cli/agent-cli.bsh is missing from adapterembed.FS")
	}

	// A script that references a sibling launcher/helper under its own
	// bin/ must list it as a companion, or the materialized mirror cannot
	// run it (the toolbox launcher was missing this way).
	for p, raw := range onDisk {
		if !strings.HasSuffix(p, ".bsh") {
			continue
		}
		for _, ref := range layout.ReferencedSiblings(raw) {
			srcPath := filepath.Join(root, filepath.Dir(p), filepath.FromSlash(ref))
			if _, err := os.Stat(srcPath); err != nil {
				continue // not a sibling file in the source tree
			}
			found := false
			for _, comp := range layout.Companions(p, raw) {
				if comp.Runtime == ref {
					found = true
				}
			}
			if !found {
				t.Errorf("%s references sibling %s but layout.Companions does not list it", p, ref)
			}
			if _, exists := embedded[path.Join(path.Dir(p), ref)]; !exists {
				t.Errorf("%s sibling %s is not in adapterembed.FS", p, ref)
			}
		}
	}
}

func TestResolveAndRunEmbeddedAdapterEmptyHomeAndCwd(t *testing.T) {
	origRoots := adapterCandidateRoots
	origFetch := adapterSourceFetch
	adapterCandidateRoots = func() []string { return nil }
	adapterSourceFetch = func(string) error { return errors.New("offline embedded-fallback fixture") }
	t.Cleanup(func() {
		adapterCandidateRoots = origRoots
		adapterSourceFetch = origFetch
	})

	t.Run("empty-dirs", func(t *testing.T) {
		emptyHome := t.TempDir()
		emptyCwd := t.TempDir()
		adapterCache := filepath.Join(t.TempDir(), "adapter-cache")

		t.Setenv("HOME", emptyHome)
		t.Setenv("USERPROFILE", emptyHome)
		t.Setenv("BASHY_HOME", "")
		t.Setenv("XDG_CACHE_HOME", "")
		t.Setenv(adaptersRootEnv, "")
		t.Setenv("BASHY_ADAPTER_CACHE", adapterCache)
		t.Setenv("GOWORK", "off")
		t.Setenv("BASHY_HINTS", "off")
		t.Chdir(emptyCwd)
		t.Setenv("PWD", emptyCwd)

		// Verify no source pin exists under HOME.
		if _, err := os.Stat(filepath.Join(emptyHome, ".bashy", "src")); !os.IsNotExist(err) {
			t.Fatalf("expected no source pin under empty HOME, stat err = %v", err)
		}

		// Resolve across all 5 embedded folders and confirm content-addressed caching.
		for _, tc := range [][2]string{
			{"yoke", "dag"},
			{"yoke", "podman"},
			{"toolchain", "cmake"},
			{"yoke", "otel"},
			{"examples", "today"},
			{"examples", "desk/notepad"},
		} {
			got1 := resolveAdapterScript(tc[0], tc[1])
			if got1 == "" {
				t.Fatalf("resolveAdapterScript(%q, %q) returned empty path", tc[0], tc[1])
			}
			if !isRegularFile(got1) {
				t.Fatalf("resolveAdapterScript(%q, %q) = %q is not a regular file", tc[0], tc[1], got1)
			}
			wantPrefix := filepath.ToSlash(filepath.Join(adapterCache, ".embedded")) + "/"
			if !strings.HasPrefix(filepath.ToSlash(got1), wantPrefix) {
				t.Fatalf("resolveAdapterScript(%q, %q) = %q, want under %q", tc[0], tc[1], got1, wantPrefix)
			}
			base := filepath.Base(filepath.FromSlash(tc[1]))
			wantSuffix := "/" + layout.ResolveBundledPath(tc[0]+"/"+tc[1]) + "/" + base + ".bsh"
			if !strings.HasSuffix(filepath.ToSlash(got1), wantSuffix) {
				t.Fatalf("resolveAdapterScript(%q, %q) = %q, want suffix %q", tc[0], tc[1], got1, wantSuffix)
			}
			got2 := resolveAdapterScript(tc[0], tc[1])
			if got2 != got1 {
				t.Fatalf("content-addressed path changed across calls: %q vs %q", got1, got2)
			}
		}

		if got := resolveAdapterScript("yoke", "definitely-missing"); got != "" {
			t.Fatalf("resolveAdapterScript for missing entry = %q, want empty", got)
		}

		// Run a pure Bash# embedded bundled adapter (bundled/desk/form/form.bsh, which also
		// sources ../kit/outpost.bsh) with empty HOME/cwd and no source pin.
		formPath := resolveAdapterScript("examples", "desk/form")
		if formPath == "" || !isRegularFile(filepath.Join(filepath.Dir(formPath), "..", "kit", "outpost.bsh")) {
			t.Fatalf("embedded bundled/desk/form or outpost.bsh missing: %q", formPath)
		}

		// The materialized toolbox mirror carries its bin/toolbox launcher
		// with the executable bit, and the launcher reaches the script.
		toolboxPath := resolveAdapterScript("examples", "toolbox")
		if toolboxPath == "" {
			t.Fatal("resolveAdapterScript(examples, toolbox) returned empty path")
		}
		launcher := filepath.Join(filepath.Dir(toolboxPath), "bin", "toolbox")
		info, err := os.Stat(launcher)
		if err != nil || info.Mode()&0o111 == 0 {
			t.Fatalf("materialized toolbox launcher %q: stat=%v mode=%v", launcher, err, info.Mode())
		}
		stub := filepath.Join(emptyCwd, "bashy-stub")
		if err := os.WriteFile(stub, []byte("#!/bin/sh\nprintf 'stub:%s\\n' \"$*\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		stubCmd := exec.Command("/bin/sh", launcher, "add", "--help")
		stubCmd.Env = append(os.Environ(), "BASHY="+stub)
		stubOut, err := stubCmd.CombinedOutput()
		if err != nil || !strings.Contains(string(stubOut), "toolbox.bsh") {
			t.Fatalf("materialized toolbox launcher run: %v: %s", err, stubOut)
		}

		// Run the Go-backed yoke/dag adapter resolved from the embedded .bsh
		// (matching test-bash-container-mode in the official container: cwd outside
		// repo, no source pin, cached binary present in BASHY_ADAPTER_CACHE).
		selfExe, err := os.Executable()
		if err != nil {
			t.Fatalf("os.Executable: %v", err)
		}
		ext := ""
		if runtime.GOOS == "windows" {
			ext = ".exe"
		}
		cachedDag := filepath.Join(adapterCache, "yoke", "dag"+ext)
		if err := os.MkdirAll(filepath.Dir(cachedDag), 0o755); err != nil {
			t.Fatal(err)
		}
		rawExe, err := os.ReadFile(selfExe)
		if err != nil {
			t.Fatalf("read test executable: %v", err)
		}
		if err := os.WriteFile(cachedDag, rawExe, 0o755); err != nil {
			t.Fatalf("stage cached dag binary: %v", err)
		}

		dagOut, dagErr, dagCode := captureCommandAdapterRun(t, "yoke", "dag", "dag", []string{"--embedded-probe", "ok"})
		if dagCode != 0 || strings.TrimSpace(dagOut) != "--embedded-probe ok" {
			t.Fatalf("embedded yoke/dag execution: code=%d stderr=%q stdout=%q", dagCode, dagErr, dagOut)
		}
	})

	t.Run("unset-home-env", func(t *testing.T) {
		emptyCwd := t.TempDir()
		tmpDir := t.TempDir()

		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", "")
		t.Setenv("BASHY_HOME", "")
		t.Setenv("XDG_CACHE_HOME", "")
		t.Setenv("BASHY_ADAPTER_CACHE", "")
		t.Setenv(adaptersRootEnv, "")
		t.Setenv("TMPDIR", tmpDir)
		t.Setenv("TMP", tmpDir)
		t.Setenv("TEMP", tmpDir)
		t.Setenv("GOWORK", "off")
		t.Setenv("BASHY_HINTS", "off")
		t.Chdir(emptyCwd)
		t.Setenv("PWD", emptyCwd)

		got := resolveAdapterScript("examples", "today")
		if got == "" || !isRegularFile(got) {
			t.Fatalf("resolveAdapterScript with empty HOME env = %q, want materialized file", got)
		}
		if !strings.Contains(filepath.ToSlash(got), "/bundled/today/today.bsh") {
			t.Fatalf("legacy examples/today did not resolve to bundled/today/today.bsh: %q", got)
		}
	})
}

func TestResolveAdapterScriptPrecedence(t *testing.T) {
	origRoots := adapterCandidateRoots
	origFetch := adapterSourceFetch
	origSelect := shapeSlotSelect
	origLaunch := shapeSlotLaunch
	t.Cleanup(func() {
		adapterCandidateRoots = origRoots
		adapterSourceFetch = origFetch
		shapeSlotSelect = origSelect
		shapeSlotLaunch = origLaunch
	})

	emptyHome := t.TempDir()
	emptyCwd := t.TempDir()
	bashyHome := filepath.Join(emptyHome, ".bashy")

	t.Setenv("HOME", emptyHome)
	t.Setenv("USERPROFILE", emptyHome)
	t.Setenv("BASHY_HOME", bashyHome)
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("BASHY_ADAPTER_CACHE", "")
	t.Setenv(adaptersRootEnv, "")
	t.Setenv("GOWORK", "off")
	t.Setenv("BASHY_HINTS", "off")
	t.Chdir(emptyCwd)
	t.Setenv("PWD", emptyCwd)

	adapterCandidateRoots = func() []string { return nil }
	adapterSourceFetch = func(string) error { return errors.New("offline precedence fixture") }
	shapeSlotSelect = func(string) (slot.Version, bool, error) { return slot.Version{}, false, nil }

	writeMarkerAdapter := func(root, label string) string {
		p := filepath.Join(root, "yoke", "dag", "dag.bsh")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		body := "#!/usr/bin/env -S bashy --bashsharp\nprintf 'winner=" + label + ":%s\\n' \"$*\"\n"
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 1. Embedded fallback when nothing exists on disk.
	embeddedPath := resolveAdapterScript("yoke", "dag")
	if embeddedPath == "" || !strings.Contains(filepath.ToSlash(embeddedPath), "/embedded-adapters/") {
		t.Fatalf("step 1 (embedded fallback): got %q, want embedded-adapters cache path", embeddedPath)
	}
	// Companion helper materialization check for bundled/desk/form -> bundled/desk/kit/outpost.bsh.
	formPath := resolveAdapterScript("examples", "desk/form")
	if formPath == "" {
		t.Fatal("resolveAdapterScript(examples, desk/form) returned empty path")
	}
	companionPath := filepath.Join(filepath.Dir(formPath), "..", "kit", "outpost.bsh")
	if !isRegularFile(companionPath) {
		t.Fatalf("expected companion helper materialized at %q alongside %q", companionPath, formPath)
	}

	// 2. On-disk candidate root beats embedded.
	diskRoot := t.TempDir()
	diskScript := writeMarkerAdapter(diskRoot, "disk")
	adapterCandidateRoots = func() []string { return []string{diskRoot} }
	if got := resolveAdapterScript("yoke", "dag"); got != diskScript {
		t.Fatalf("step 2 (on-disk > embedded): got %q, want %q", got, diskScript)
	}
	out, errStr, code := captureCommandAdapterRun(t, "yoke", "dag", "dag", []string{"arg1"})
	if code != 0 || strings.TrimSpace(out) != "winner=disk:arg1" {
		t.Fatalf("step 2 run: code=%d stderr=%q stdout=%q", code, errStr, out)
	}
	// Other verbs absent from diskRoot still fall back to embedded.
	if got := resolveAdapterScript("yoke", "podman"); !strings.Contains(filepath.ToSlash(got), "/embedded-adapters/") {
		t.Fatalf("step 2 fallback for yoke/podman: got %q, want embedded-adapters path", got)
	}

	// 3. A clean legacy checkout migrates before taking precedence.
	legacy, _ := seedSrcRepo(t, bashyHome, "bashy", map[string]string{
		"yoke/dag/dag.bsh": "#!/usr/bin/env bashy\necho winner=source-pin:$*\n",
	})
	pinScript := filepath.Join(bashyHome, "src", "local", "bashy", "yoke", "dag", "dag.bsh")
	if got := resolveAdapterScript("yoke", "dag"); got != pinScript {
		t.Fatalf("step 3 (source pin > on-disk > embedded): got %q, want %q", got, pinScript)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("adapter lookup left the clean flat checkout at %s: %v", legacy, err)
	}
	out, errStr, code = captureCommandAdapterRun(t, "yoke", "dag", "dag", []string{"arg2"})
	if code != 0 || strings.TrimSpace(out) != "winner=source-pin:arg2" {
		t.Fatalf("step 3 run: code=%d stderr=%q stdout=%q", code, errStr, out)
	}

	// 4. BASHY_ADAPTERS_ROOT override beats source pin, on-disk root, and embedded.
	overrideRoot := t.TempDir()
	overrideScript := writeMarkerAdapter(overrideRoot, "override")
	t.Setenv(adaptersRootEnv, overrideRoot)
	if got := resolveAdapterScript("yoke", "dag"); got != overrideScript {
		t.Fatalf("step 4 (override > source pin > on-disk > embedded): got %q, want %q", got, overrideScript)
	}
	out, errStr, code = captureCommandAdapterRun(t, "yoke", "dag", "dag", []string{"arg3"})
	if code != 0 || strings.TrimSpace(out) != "winner=override:arg3" {
		t.Fatalf("step 4 run: code=%d stderr=%q stdout=%q", code, errStr, out)
	}
	// Explicit override remains authoritative when an entry is absent from it.
	if got := resolveAdapterScript("optional", "jq"); got != "" {
		t.Fatalf("step 4 missing in override: got %q, want empty", got)
	}

	// 5. Active shape slot beats override, source pin, on-disk root, and embedded.
	slotBin := filepath.Join(t.TempDir(), "dag-slot")
	if err := os.WriteFile(slotBin, []byte("slot"), 0o755); err != nil {
		t.Fatal(err)
	}
	var launchedPath string
	var launchedArgs []string
	shapeSlotSelect = func(name string) (slot.Version, bool, error) {
		if name == "dag" {
			return slot.Version{Path: slotBin}, true, nil
		}
		return slot.Version{}, false, nil
	}
	shapeSlotLaunch = func(path string, args []string, _ []string) int {
		launchedPath = path
		launchedArgs = append([]string(nil), args...)
		return 0
	}
	code = runCommandAdapter("yoke", "dag", "dag", []string{"arg4"})
	if code != 0 || launchedPath != slotBin || strings.Join(launchedArgs, " ") != "dag arg4" {
		t.Fatalf("step 5 (shape slot > all): code=%d path=%q args=%v", code, launchedPath, launchedArgs)
	}
}

func TestStage0StatsAdapterEndToEndParity(t *testing.T) {
	root, ok := findBashySourceRoot(".")
	if !ok {
		t.Fatal("cannot locate bashy source root")
	}
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "bashy")
	if filepath.Separator == '\\' {
		bin += ".exe"
	}
	buildCmd := exec.Command("go", "build", "-o", bin, "./cmd/bashy")
	buildCmd.Dir = root
	buildCmd.Env = append(os.Environ(), "GOWORK=off")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build cmd/bashy: %v\n%s", err, out)
	}

	cacheDir := filepath.Join(tmp, "adapter-cache")
	run := func(stdin string, args ...string) (string, string, int) {
		c := exec.Command(bin, args...)
		c.Dir = tmp // outside the source tree to prove location independence
		c.Env = append(os.Environ(),
			"BASHY_ADAPTER_CACHE="+cacheDir,
			"BASHY_HINTS=off",
			"BASHY_HOME="+filepath.Join(tmp, "home"),
		)
		c.Stdin = strings.NewReader(stdin)
		var out, errBuf bytes.Buffer
		c.Stdout = &out
		c.Stderr = &errBuf
		err := c.Run()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatalf("exec %v: %v", args, err)
		}
		return out.String(), errBuf.String(), code
	}

	helpOut, helpErr, helpCode := run("", "stats", "--help")
	if helpCode != 0 || !strings.Contains(helpOut, "stats [command]") || helpErr != "" {
		t.Fatalf("stats --help: code=%d stderr=%q stdout=%q", helpCode, helpErr, helpOut)
	}

	subHelpOut, subHelpErr, subHelpCode := run("", "stats", "summary", "--help")
	if subHelpCode != 0 || !strings.Contains(subHelpOut, "stats summary") || subHelpErr != "" {
		t.Fatalf("stats summary --help: code=%d stderr=%q stdout=%q", subHelpCode, subHelpErr, subHelpOut)
	}

	sample := "{\"instance_id\":\"i1\",\"agent\":\"a1\",\"resolved\":true,\"cost_usd\":0.10}\n{\"instance_id\":\"i2\",\"agent\":\"a1\",\"resolved\":false,\"cost_usd\":0.20}\n"
	sumOut, sumErr, sumCode := run(sample, "stats", "summary", "--arm", "agent", "--cost", "cost_usd", "--json")
	if sumCode != 0 || sumErr != "" || !strings.Contains(sumOut, "\"bashy-stats-summary-v1\"") || !strings.Contains(sumOut, "\"a1\"") {
		t.Fatalf("stats summary --json: code=%d stderr=%q stdout=%q", sumCode, sumErr, sumOut)
	}

	expOut, expErr, expCode := run("", "stats", "summary", "--explain")
	if expCode != 0 || expErr != "" || !strings.Contains(expOut, "explain: stats summary (not executed)") {
		t.Fatalf("stats summary --explain: code=%d stderr=%q stdout=%q", expCode, expErr, expOut)
	}

	_, errStderr, errCode := run("", "stats", "summary")
	if errCode != 1 || !strings.Contains(errStderr, "bashy stats:") {
		t.Fatalf("stats summary on empty stdin: code=%d stderr=%q", errCode, errStderr)
	}

	_, fldStderr, fldCode := run("", "stats", "--fields=x", "summary")
	if fldCode != 2 || !strings.Contains(fldStderr, "--fields unsupported for stats summary") {
		t.Fatalf("stats --fields=x summary: code=%d stderr=%q", fldCode, fldStderr)
	}

	jqOut, jqErr, jqCode := run("{\"x\":42}\n", "jq", "-r", ".x")
	if jqCode != 0 || jqErr != "" || strings.TrimSpace(jqOut) != "42" {
		t.Fatalf("jq -r .x: code=%d stderr=%q stdout=%q", jqCode, jqErr, jqOut)
	}

	calOut, calErr, calCode := run("", "ncal", "1", "2026")
	if calCode != 0 || calErr != "" || !strings.Contains(calOut, "2026") {
		t.Fatalf("ncal 1 2026: code=%d stderr=%q stdout=%q", calCode, calErr, calOut)
	}

	b64Out, b64Err, b64Code := run("hello\n", "base64")
	if b64Code != 0 || b64Err != "" || strings.TrimSpace(b64Out) != "aGVsbG8K" {
		t.Fatalf("base64: code=%d stderr=%q stdout=%q", b64Code, b64Err, b64Out)
	}

	dirHelp, dirErr, dirCode := run("", "dir", "--help")
	if dirCode != 0 || dirErr != "" || !strings.Contains(dirHelp, "dir [OPTION]") {
		t.Fatalf("dir --help: code=%d stderr=%q stdout=%q", dirCode, dirErr, dirHelp)
	}

	cmakeOut, cmakeErr, cmakeCode := run("", "cmake", "--explain")
	if cmakeCode != 0 || cmakeErr != "" || !strings.Contains(cmakeOut, "explain: cmake (not executed)") {
		t.Fatalf("cmake --explain: code=%d stderr=%q stdout=%q", cmakeCode, cmakeErr, cmakeOut)
	}

	astOut, astErr, astCode := run("", "ast", "--help")
	if astCode != 0 || astErr != "" || !strings.Contains(astOut, "ast") {
		t.Fatalf("ast --help: code=%d stderr=%q stdout=%q", astCode, astErr, astOut)
	}

	todoOut, todoErr, todoCode := run("", "todo", "--help")
	if todoCode != 0 || todoErr != "" || !strings.Contains(todoOut, "todo") {
		t.Fatalf("todo --help: code=%d stderr=%q stdout=%q", todoCode, todoErr, todoOut)
	}

	dagOut, dagErr, dagCode := run("", "dag", "--help")
	if dagCode != 0 || dagErr != "" || !strings.Contains(dagOut, "dag") {
		t.Fatalf("dag --help: code=%d stderr=%q stdout=%q", dagCode, dagErr, dagOut)
	}

	// optional/ Group 1: binmgr-managed external CLIs
	for _, verb := range []string{"gh", "kubectl", "helm"} {
		out, errStr, code := run("", verb, "--explain")
		if code != 0 || errStr != "" || !strings.Contains(out, "explain: "+verb+" (not executed)") {
			t.Fatalf("%s --explain: code=%d stderr=%q stdout=%q", verb, code, errStr, out)
		}
	}

	// optional/ Group 2: declarative registry CLIs
	for _, verb := range []string{"aws", "gcloud", "doctl"} {
		out, errStr, code := run("", verb, "--explain")
		if code != 0 || errStr != "" || !strings.Contains(out, "explain: "+verb+" (not executed)") {
			t.Fatalf("%s --explain: code=%d stderr=%q stdout=%q", verb, code, errStr, out)
		}
	}

	// optional/ Group 3: lean otel
	otelOut, otelErr, otelCode := run("", "otel", "--help")
	if otelCode != 0 || otelErr != "" || !strings.Contains(otelOut, "serve") {
		t.Fatalf("otel --help: code=%d stderr=%q stdout=%q", otelCode, otelErr, otelOut)
	}

	// optional/ Group 4: steerable agent CLIs
	for _, tool := range []string{"claude", "codex", "agy", "copilot", "grok"} {
		out, errStr, code := run("", tool, "--help")
		if code != 0 || errStr != "" || !strings.Contains(out, "session:  "+tool) {
			t.Fatalf("%s --help: code=%d stderr=%q stdout=%q", tool, code, errStr, out)
		}
	}
}

func TestAppendAdapterEnvOnlyPassesBashySelfToAdapterScript(t *testing.T) {
	base := []string{
		"PATH=/usr/bin",
		"BASHY_SELF=/stale/bashy",
		adapterExecEnv + "=1",
		adapterInprocEnv + "=1",
		adapterSelfEnv + "=/stale/bashy",
		invokedAsEnv + "=old",
	}
	slotEnv := appendAdapterEnv(base, "go", false)
	for _, kv := range slotEnv {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "BASHY_SELF", adapterExecEnv, adapterInprocEnv, adapterSelfEnv:
			t.Fatalf("non-script adapter env unexpectedly retained %q", kv)
		}
	}

	scriptEnv := appendAdapterEnv(base, "go", true)
	sawSelf := false
	sawExec := false
	for _, kv := range scriptEnv {
		switch {
		case strings.HasPrefix(kv, "BASHY_SELF=") && kv != "BASHY_SELF=/stale/bashy":
			sawSelf = true
		case kv == adapterExecEnv+"=1":
			sawExec = true
		case strings.HasPrefix(kv, adapterInprocEnv+"="), strings.HasPrefix(kv, adapterSelfEnv+"="):
			t.Fatalf("script adapter env unexpectedly retained %q", kv)
		}
	}
	if !sawSelf || !sawExec {
		t.Fatalf("script adapter env missing BASHY_SELF or %s: %v", adapterExecEnv, scriptEnv)
	}
}

func TestToolchainGoAdapterStripsBashySelfFromGoTestChild(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go executable unavailable")
	}
	gorootOut, err := exec.Command(goBin, "env", "GOROOT").Output()
	if err != nil {
		t.Fatalf("go env GOROOT: %v", err)
	}
	realGoroot := strings.TrimSpace(string(gorootOut))
	if realGoroot == "" {
		realGoroot = runtime.GOROOT()
	}

	binCache := t.TempDir()
	const ver = "99.0.0-e2e"
	stageParent := filepath.Join(binCache, "go", ver)
	if err := os.MkdirAll(stageParent, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realGoroot, filepath.Join(stageParent, "go")); err != nil {
		t.Skipf("symlink GOROOT unavailable: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stageParent, ".binmgr-tree-complete"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	modDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(modDir, "go.mod"), []byte("module example.com/gotestchild\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testSrc := `package gotestchild

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoAdapterEnvLeaksIntoGoTestBinary(t *testing.T) {
	for _, k := range []string{
		"BASHY_SELF",
		"BASHY_ADAPTER_SELF",
		"BASHY_ADAPTER_EXEC",
		"BASHY_ADAPTER_INPROC",
		"BASHY_INVOKED_AS",
	} {
		if v, ok := os.LookupEnv(k); ok {
			t.Fatalf("adapter env %s=%q leaked into go test child", k, v)
		}
	}
	if got := os.Getenv("BASHY_HINTS"); got == "off" {
		t.Fatalf("BASHY_HINTS=off leaked from adapter script into go test child")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(strings.TrimSuffix(filepath.Base(exe), ".exe"), ".test") {
		t.Fatalf("expected .test binary, got %q", exe)
	}
}
`
	if err := os.WriteFile(filepath.Join(modDir, "child_test.go"), []byte(testSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("BASHY_ADAPTER_CACHE", filepath.Join(t.TempDir(), "adapter-cache"))
	t.Setenv("BASHY_BIN_CACHE", binCache)
	t.Setenv("BASHY_GO_VERSION", ver)
	t.Setenv(adaptersRootEnv, "")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("BASHY_SELF", buildPart2Bashy(t))
	t.Setenv("BASHY_HINTS", "on")
	t.Chdir(modDir)

	out, errStr, code := captureCommandAdapterRun(t, "toolchain", "go", "go", []string{"test", "-v", "-count=1", "."})
	if code != 0 {
		t.Fatalf("runCommandAdapter(toolchain, go, test): code=%d\nstdout:\n%s\nstderr:\n%s", code, out, errStr)
	}
	if !strings.Contains(out, "TestNoAdapterEnvLeaksIntoGoTestBinary") {
		t.Fatalf("expected child test execution in stdout, got:\n%s", out)
	}
}

func TestAdapterBuildStderrStreamsAtExec(t *testing.T) {
	marker := adapterExecMarker("test")
	for split := 0; split <= len(marker); split++ {
		var out bytes.Buffer
		w := &adapterBuildStderr{marker: marker, out: &out}
		w.Write(append([]byte("go: downloading fixture\n"), marker[:split]...))
		if out.Len() != 0 {
			t.Fatalf("split %d: premature output %q", split, &out)
		}
		w.Write(append(bytes.Clone(marker[split:]), []byte("session banner")...))
		if got := out.String(); got != "session banner" {
			t.Fatalf("split %d: live stderr = %q", split, got)
		}
	}
}

func TestColdGoAdapterBuildStderr(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "yoke", "schedule")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"go.mod": "module example.com/adapter\n\ngo 1.21\n",
		"main.go": `package main
import ("os"; "strconv")
func main() {
	os.Stderr.WriteString("go: downloading payload diagnostic\r\nunterminated")
	code, _ := strconv.Atoi(os.Args[1])
	os.Exit(code)
}`,
		"schedule.bsh": `set -eu
bin="$BASHY_ADAPTER_CACHE/yoke/schedule"
[[ ${OS:-} != Windows_NT ]] || bin="$bin.exe"
mkdir -p "${bin%/*}"
echo 'go: downloading fixture v1.0.0' >&2
if [[ $1 == build-failure ]]; then
  echo 'go: command not found' >&2
  exit 17
fi
(cd "${BASH_SOURCE[0]%/*}" && go build -o "$bin" .)
exec "$bin" "$1"
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GOWORK", "off")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv(adaptersRootEnv, root)
	for _, arg := range []string{"0", "7", "build-failure"} {
		t.Run(arg, func(t *testing.T) {
			t.Setenv(adapterCacheEnvKey, filepath.ToSlash(t.TempDir()))
			_, stderr, code := captureCommandAdapterRun(t, "yoke", "schedule", "schedule", []string{arg})
			if arg == "build-failure" {
				if code != 17 || !strings.Contains(stderr, "go: downloading fixture v1.0.0\ngo: command not found") || !strings.Contains(stderr, "bashy go version") {
					t.Fatalf("build failure: code=%d stderr=%q", code, stderr)
				}
			} else if strconv.Itoa(code) != arg || stderr != "go: downloading payload diagnostic\r\nunterminated" {
				t.Fatalf("payload: code=%d stderr=%q", code, stderr)
			}
		})
	}
}

func TestSprintReadyAdapterUsesInstalledCommit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX executable fixture")
	}
	old := srcPinReleaseCommit
	t.Cleanup(func() { srcPinReleaseCommit = old })
	srcPinReleaseCommit = func() string { return strings.Repeat("a", 40) }
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_SRC_COMMIT", "")
	t.Setenv(adapterCacheEnvKey, home)
	t.Setenv(adaptersRootEnv, "")
	bin := filepath.Join(home, "yoke", "sprint")
	if err := os.MkdirAll(filepath.Dir(bin), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s' \"$BASHY_SRC_COMMIT\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"ready", "board"} {
		out, stderr, code := captureCommandAdapterRun(t, "yoke", "sprint", "sprint", []string{verb, "--json"})
		want := ""
		if verb == "ready" {
			want = srcPinReleaseCommit()
		}
		if code != 0 || out != want {
			t.Errorf("%s revision %q, want %q, exit %d: %s", verb, out, want, code, stderr)
		}
	}
}

func TestTodayStewardDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_STEWARD_DIR", "")
	dir, err := stewardStateDir()
	if err != nil {
		t.Fatal(err)
	}
	if got := withTodayStewardDir(nil, "today"); len(got) != 1 || got[0] != "BASHY_STEWARD_DIR="+dir {
		t.Fatalf("wrong snapshot location: %v", got)
	}
	if got := withTodayStewardDir([]string{"BASHY_STEWARD_DIR=custom"}, "today"); len(got) != 1 || got[0] != "BASHY_STEWARD_DIR=custom" {
		t.Fatal("overrode explicit directory")
	}
	if got := withTodayStewardDir(nil, "other"); len(got) != 0 {
		t.Fatal("unexpected export")
	}
}
