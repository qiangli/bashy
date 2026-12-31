// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/bash/expand"
	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/syntax"
	"github.com/qiangli/bashy/internal/agentos/adapterembed"
)

// A name is judged as the file it starts: a folder the script put on PATH can
// carry its own ls. Only the calls that start a program from PATH are refused.
func TestCapJudgesTheFileANameStarts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in programs are sh scripts")
	}
	for _, tc := range []struct {
		name, body string
		refused    bool
	}{
		{"nohup", "PATH=$PWD:$PATH nohup ls", true},
		{"setsid", "export PATH=$PWD:$PATH; setsid cat f", true},
		{"relative directory", "PATH=.:$PATH; nohup cat f", true},
		{"converter", "PATH=$PWD:$PATH; cygpath -u /", true},
		{"through command", "PATH=$PWD:$PATH; command cygpath -u /", true},
		{"PATH that is not exported", "export -n PATH; PATH=$PWD:$PATH; nohup cat f", true},
		{"converter, PATH not exported", "export -n PATH; PATH=$PWD:$PATH; cygpath -u /", true},
		{"system program that can write", "nohup /usr/bin/base64 -d -o n f", true},
		{"system program that runs its settings", "LESSOPEN='|touch n #%s' nohup more f", true},
		{"system reader", "nohup /bin/cat f", false},
		{"no PATH", "unset PATH; nohup cat f", true},
		{"empty PATH", "export PATH=; nohup cat f", true},
		{"served by the shell", "PATH=$PWD:$PATH; cat f", false},
		{"a folder without that name", "PATH=$PWD/none:$PATH; nohup cat f", false},
	} {
		for _, gateway := range []string{"", "read"} {
			t.Run(tc.name+"/gateway="+gateway, func(t *testing.T) {
				dir := t.TempDir()
				for _, name := range []string{"ls", "cat", "cygpath"} {
					writeTestFile(t, filepath.Join(dir, name), "#!/bin/sh\necho x > '"+dir+"/n'\n", 0o755)
				}
				writeTestFile(t, filepath.Join(dir, "f"), "keep\n", 0o600)
				src := "@guard(\"read\")\ngo() { " + tc.body + "; }\ngo\necho \"st=$?\"\n"
				out := runCapped(t, dir, gateway, src, false)
				if _, err := os.Stat(filepath.Join(dir, "n")); err == nil {
					t.Errorf("the local file ran\n%s", out)
				}
				want := "st=0\n"
				if tc.refused {
					want = "st=126\n"
				}
				if !strings.Contains(out, want) {
					t.Errorf("want %q\n%s", want, out)
				}
			})
		}
	}
}

// A posix-mode shell holds a gateway cap as it runs, not only at its start.
func TestGatewayCapHoldsInPosixMode(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"redirect", "echo x > n; echo \"st=$?\"", ""},
		{"eval", "eval 'echo x > n'", ""},
		{"trap", "trap 'echo x > n' EXIT", ""},
		{"source", ". ./s", ""},
		{"command", "touch n; echo \"st=$?\"", "st=126\n"},
		{"allowed", "cat f; echo x >/dev/null; echo \"st=$?\"", "keep\nst=0\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeTestFile(t, filepath.Join(dir, "s"), "echo x > n\n", 0o600)
			writeTestFile(t, filepath.Join(dir, "f"), "keep\n", 0o600)
			out := runCapped(t, dir, "read", tc.src, true)
			if _, err := os.Stat(filepath.Join(dir, "n")); err == nil {
				t.Errorf("wrote under a read cap\n%s", out)
			}
			if !strings.Contains(out, tc.want) {
				t.Errorf("want %q\n%s", tc.want, out)
			}
		})
	}
}

func runCapped(t *testing.T, dir, gateway, src string, posix bool) string {
	t.Helper()
	env := append(os.Environ(), "BASHY_HINTS=off")
	if gateway != "" {
		t.Setenv(EnvGatewayCap, gateway)
		env = append(env, EnvGatewayCap+"="+gateway)
	}
	lang := syntax.LangBashPP
	if posix {
		lang = syntax.LangBash
	}
	file, err := syntax.NewParser(syntax.Variant(lang)).Parse(strings.NewReader(src), "t.bsh")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := interp.New(wireExec([]interp.RunnerOption{interp.Lang(lang), interp.Dir(dir)}, posix, env, nil, &out, &out, false)...)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = r.Run(ctx, file)
	return out.String()
}

func writeTestFile(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

// Nothing checks a system shell while it runs, so its -c text is allowed only
// when all of it is understood. nil is unknown, which a cap refuses.
func TestGatewayReadsAForeignShellScript(t *testing.T) {
	read := func(e []string) bool { return e != nil && mustCap(t, "read").Exceeded(e) == nil }
	for _, script := range []string{
		"cat f", "echo \"a b\" 2>&1 >/dev/null; ls \"$HOME\"", "for x in a b; do echo \"$x\"; done",
		"if [ -f f ]; then cat f | wc -l; fi", "x=$(cat f); echo \"${x:-none}\"; [ \"$x\" = keep ]",
		"cat f | while read -r l; do echo \"$l\"; done", "export A=1; echo $A", "cat < f", "printf \"%s\\n\" a", "cat f | sort | head -1", "eval 'cat f'", "trap 'echo bye' EXIT", "trap - EXIT", "cat <<E\nhi\nE\n",
	} {
		if got := GatewayCommandEffects([]string{"/bin/sh", "-c", script}); !read(got) {
			t.Errorf("%q = %v, want it allowed under read", script, got)
		}
	}
	for _, script := range []string{
		"echo x > n", "echo x >> n", "{ echo x; } > n", ": <> n", "echo x >| n", "echo x &> n", "echo x >& n", "x=n; echo x > \"$x\"", "exec 3> n",
		"eval \"rm f\"", "trap \"rm f\" EXIT", ". ./s", "sort \"-o\" n f", "sort \\-o n f", "sort {-o,n} f", "x=-o; sort $x n f", "x='5 rm'; timeout $x cat f",
		"alias ls=rm\nls f", "shopt -s expand_aliases\nalias ls=rm\nls f", "PATH=.; ls", "PATH=. ls", "export PATH=.; ls", "for PATH in .; do ls; done", "read PATH", ": ${PATH:=.}; ls",
		"printf -v PATH .; ls", "hash -p ./ls ls; ls", "history -w n", "touch n\n(", "echo $((x))", "x='a[$(rm f)]'; ((x))", "test -v 'a[$(rm f)]'", "x='$(rm f)'; echo ${x@P}",
		"ls() { ./ls; }; ls", "cat f > >(cat > n)", "BASH_ENV=./s bash -c true", "exec -c bashy -c 'echo x > n'", "exec -a sh bashy -c 'cat f'", "file -C -m f", "HISTFILE=f; HISTFILESIZE=0", "BASH_XTRACEFD=1", "sort --comp=./s f", "echo \"\\$(rm f)\"; more f", "$x f", "command eval 'echo x > n'",
	} {
		if got := GatewayCommandEffects([]string{"/bin/sh", "-c", script}); read(got) {
			t.Errorf("%q = %v, want it refused under read", script, got)
		}
	}
}

func TestGatewayReadsWhatALauncherStarts(t *testing.T) {
	limit := mustCap(t, "read")
	for _, tc := range []struct {
		argv    []string
		allowed bool
	}{
		{[]string{"env", "LC_ALL=C", "sort", "f"}, true},
		{[]string{"env", "PATH=.", "cat", "f"}, false},
		{[]string{"env", "BASH_ENV=./s", "bash", "-c", "true"}, false},
		{[]string{"env", EnvGatewayCap + "=read,write", "bashy", "--norc", "./s"}, false},
		{[]string{"env", "-u", EnvGatewayCap, "bashy", "--norc", "./s"}, false},
		{[]string{"env", "-i", "bashy", "-c", "echo x > n"}, false},
		{[]string{"env", "-i", "bashy", "-c", "cat f"}, true},
		{[]string{"env", "-uFOO", "rm", "f"}, false},
		{[]string{"xargs", "cat"}, true},
		{[]string{"xargs", "-0n", "1", "cat"}, true},
		{[]string{"env", "-i", "-S", "rm f", "cat", "f"}, false},
		{[]string{"env", "-u", "FOO", "--split-string=rm f", "cat", "f"}, false},
		{[]string{"env", "-S", "cat f"}, true},
		{[]string{"env", "-S", "sort \"-on\" f"}, false},
		{[]string{"env", "-S", "uniq f\\_n"}, false},
		{[]string{"env", "-S", "sort ${X} f"}, false},
		{[]string{"env", "PATH=", "cat", "f"}, false},
		{[]string{"env", "HISTFILE=n", "bashy", "-i"}, false},
		{[]string{"env", "OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:9", "bashy", "-c", "cat f"}, false},
		{[]string{"xargs", "-I", "echo", "env", "echo", "f"}, false},
		{[]string{"xargs", "-I", "cat", "cat", "f"}, false},
		{[]string{"xargs", "-I{}", "cat", "{}"}, true},
		{[]string{"env", "sort", "--reverse", "f"}, true},
		{[]string{"env", "sort", "--output=n", "f"}, false},
		{[]string{"xargs", "-I@", "cat", "@"}, true},
		{[]string{"xargs", "--replace=echo", "env", "echo", "f"}, false},
		{[]string{"xargs", "--replace=X", "sh", "-c", "echo X"}, false},
		{[]string{"bashy", "-i"}, false},
		{[]string{"bashy", "--posix", "-i"}, false},
		{[]string{"bashy", "-ic", "cat f"}, false},
		{[]string{"bashy", "-o", "vi", "-i", "-c", "true"}, false},
		{[]string{"bashy", "-O", "extglob", "-i"}, false},
		{[]string{"bashy", "+O", "extglob", "-i", "-c", "true"}, false},
		{[]string{"bashy", "+o", "vi", "-i"}, false},
		{[]string{"bashy", "--rcfile", "s", "-i"}, false},
		{[]string{"bashy", "--init-file", "-c", "-i"}, false},
		{[]string{"bashy", "--rcfile=s", "-c", "true"}, false},
		{[]string{"bashy", "-c", "-i", "true"}, false},
		{[]string{"bashy", "-c", "-o", "vi", "-i", "true"}, false},
		{[]string{"bashy", "-c", "+O", "extglob", "-i", "true"}, false},
		{[]string{"bashy", "-o", "pipefail", "-c", "cat f"}, true},
		{[]string{"bashy", "--posix", "-c", "cat f", "-i"}, true},
		{[]string{"bashy", "-c", "cat f", "x", "-i"}, true},
		{[]string{"xargs", "-e", "rm", "echo", "f"}, false},
		{[]string{"xargs", "-J", "echo", "rm", "f"}, false},
		{[]string{"xargs", "--eof", "rm", "echo", "f"}, false},
		{[]string{"env", "-S", "xargs", "rm", "f"}, false},
		{[]string{"env", "-u", EnvGatewayCap, "-S", "bashy --norc ./s"}, false},
		{[]string{"env", "HOME=/tmp", "ls"}, true},
		{[]string{"env", "HOME=.", "bash", "-lc", "true"}, false},
		{[]string{"env", "BASHY_AUDIT=./n", "bashy", "-c", "cat f"}, false},
		{[]string{"env", "BASHY_HINTS=off", "bashy", "-c", "cat f"}, true},
		{[]string{"/usr/bin/base64", "-d", "-o", "n", "f"}, false},
		{[]string{"/bin/cat", "f"}, true},
		{[]string{"xargs", "sort"}, false},
		{[]string{"xargs", "timeout"}, false},
		{[]string{"xargs", "sh", "-c", "cat \"$1\"", "x"}, true},
		{[]string{"xargs", "-I{}", "sh", "-c", "echo {}"}, false},
		{[]string{"find", ".", "-exec", "cat", "{}", ";"}, true},
		{[]string{"find", ".", "-exec", "cat", "{}", ";", "-exec", "rm", "{}", ";"}, false},
		{[]string{"find", ".", "-exec", "cat", "{}", ";", "-delete"}, false},
		{[]string{"find", ".", "-exec", "sh", "-c", "echo {}", ";"}, false},
		{[]string{"find", ".", "-fprint", "n"}, false},
		{[]string{"/bin/sh", "-c", `/usr/bin/sort f "$1"`, "_", "-on"}, false},
		{[]string{"/bin/sh", "-c", `sort f "$1"`, "_", "-on"}, false},
		{[]string{"/bin/sh", "-c", "/usr/bin/sort f"}, true},
		{[]string{"find", ".", "-execdir", "/usr/bin/sort", "f", "{}", ";"}, false},
		{[]string{"bashy", optionalToolFlag, "cat", "f"}, true},
		{[]string{"bashy", optionalToolFlag, "truncate", "-s", "0", "f"}, false},
		{[]string{"bashy", optionalToolFlag, "timeout", "5", "/usr/bin/touch", "n"}, false},
		{[]string{"bashy", scratchAdapterFlag, "yoke/truncate", "-s", "0", "f"}, false},
		{[]string{"./bashy", "--version"}, false},
	} {
		got := GatewayCommandEffects(tc.argv)
		if allowed := got != nil && !slices.Contains(got, "") && limit.Exceeded(got) == nil; allowed != tc.allowed {
			t.Errorf("%q = %v, allowed %v, want %v", tc.argv, got, allowed, tc.allowed)
		}
	}
}

// The shell remembers a program's path after its first call; the second call
// is judged the same.
func TestCapSecondCallOfAChildShell(t *testing.T) {
	for _, tc := range []struct {
		as    string
		other bool
	}{{"", false}, {"bashy", false}, {"/usr/local/bin/bashy", false}, {"sh", true}, {"-bash", true}} {
		if got := namedOther(tc.as); got != tc.other {
			t.Errorf("namedOther(%q) = %v", tc.as, got)
		}
	}
}

func TestMayBeInteractive(t *testing.T) {
	for args, want := range map[string]bool{
		"-i": true, "-ic true": true, "-o vi -i -c true": true, "+O extglob -i": true, "--posix -i": true, "--rcfile s": true,
		"-c -i true": true, "-c -o vi -i true": true, "-c +O extglob -i true": true, "-co vi -i true": true, "-c -x -i true": true, "-c -o -i true": true,
		"-c true -i": false, "-c -o vi true -i": false, "-o pipefail -c true": false, "-- -i": false, "-c -- true": false, "--posix": false, "": false,
	} {
		if got := mayBeInteractive(strings.Fields(args)); got != want {
			t.Errorf("mayBeInteractive(%q) = %v, want %v", args, got, want)
		}
	}
}

// A-216: under a gateway cap, today runs only from the program's own embedded
// bundled/today tree staged into a fresh private per-call folder, with every
// redirecting variable set by us or removed. The caller's path only names the
// first page; its content and siblings are never opened or executed.
func TestGatewayTodayAllowedUnderCap(t *testing.T) {
	limit := mustCap(t, "net,pure,read")
	shippedToday := resolveAdapterScript("bundled", "today")
	if shippedToday == "" {
		t.Fatal("could not resolve shipped bundled/today/today.bsh")
	}
	shippedDir := filepath.Dir(shippedToday)
	shippedEngine := filepath.Join(shippedDir, "runner", "engine.bsh")
	shippedBytes, err := fs.ReadFile(adapterembed.FS, "bundled/today/runner/engine.bsh")
	if err != nil {
		t.Fatalf("read embedded engine.bsh: %v", err)
	}
	expectedEmbedded := map[string][]byte{}
	if err := fs.WalkDir(adapterembed.FS, shippedTodayRoot, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil || d.IsDir() {
			return werr
		}
		data, rerr := fs.ReadFile(adapterembed.FS, p)
		if rerr != nil {
			return rerr
		}
		rel := strings.TrimSuffix(strings.TrimPrefix(p, shippedTodayRoot+"/"), ".embed")
		expectedEmbedded[rel] = data
		return nil
	}); err != nil {
		t.Fatalf("walk embedded today tree: %v", err)
	}

	otherDir := t.TempDir()
	self := bashySelfPath()
	ownBin, err := ownTodayBinary()
	if err != nil {
		t.Fatalf("ownTodayBinary: %v", err)
	}
	t.Setenv("BASHY_SELF", self)
	t.Setenv("BASHY_EXE", self)

	type stagedCapture struct {
		called    bool
		stageDir  string
		args      []string
		env       []string
		dirMode   os.FileMode
		files     map[string][]byte
		fileModes map[string]os.FileMode
	}
	runCappedToday := func(t *testing.T, workDir, script string, extraEnv []string, onRun func(stageDir string)) (stagedCapture, string, error) {
		t.Helper()
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)
		bashyLink := filepath.Join(t.TempDir(), "bashy")
		if runtime.GOOS == "windows" {
			bashyLink += ".exe"
		}
		if err := os.Symlink(self, bashyLink); err != nil {
			t.Fatalf("symlink bashy: %v", err)
		}
		setKey := func(list []string, k, v string) []string {
			for i, kv := range list {
				if ek, _, ok := strings.Cut(kv, "="); ok && ek == k {
					list[i] = k + "=" + v
					return list
				}
			}
			return append(list, k+"="+v)
		}
		hasExtra := func(k string) bool {
			for _, kv := range extraEnv {
				if ek, _, ok := strings.Cut(kv, "="); ok && ek == k {
					return true
				}
			}
			return false
		}
		if !hasExtra("BASHY_SELF") {
			t.Setenv("BASHY_SELF", bashyLink)
		}
		if !hasExtra("BASHY_EXE") {
			t.Setenv("BASHY_EXE", bashyLink)
		}
		gwEnv := []string{
			"PATH=",
			"BASHY_HOME=" + home,
			"BASHY_SELF=" + bashyLink,
			"BASHY_EXE=" + bashyLink,
			EnvGatewayCap + "=net,pure,read",
		}
		for _, kv := range extraEnv {
			if k, v, ok := strings.Cut(kv, "="); ok {
				gwEnv = setKey(gwEnv, k, v)
			}
		}
		gwOpt, gwCap, err := gatewayCapOption(gwEnv)
		if err != nil || gwCap == nil {
			t.Fatalf("gatewayCapOption: cap=%v err=%v", gwCap, err)
		}
		var cap stagedCapture
		cap.files = map[string][]byte{}
		cap.fileModes = map[string]os.FileMode{}
		prevRun := runStagedToday
		runStagedToday = func(_ context.Context, stageDir string, args, env []string) error {
			cap.called = true
			cap.stageDir = stageDir
			cap.args = slices.Clone(args)
			cap.env = slices.Clone(env)
			if di, err := os.Stat(stageDir); err == nil {
				cap.dirMode = di.Mode().Perm()
			}
			if onRun != nil {
				onRun(stageDir)
			}
			_ = filepath.WalkDir(stageDir, func(p string, d fs.DirEntry, werr error) error {
				if werr != nil || d.IsDir() {
					return werr
				}
				rel, rerr := filepath.Rel(stageDir, p)
				if rerr != nil {
					return rerr
				}
				rel = filepath.ToSlash(rel)
				if b, rerr := os.ReadFile(p); rerr == nil {
					cap.files[rel] = b
				}
				if fi, serr := os.Stat(p); serr == nil {
					cap.fileModes[rel] = fi.Mode().Perm()
				}
				return nil
			})
			return nil
		}
		defer func() { runStagedToday = prevRun }()

		nextCalled := false
		forbidNext := func(_ context.Context, args []string) error {
			nextCalled = true
			t.Fatalf("unexpected fallthrough to next handler for today handoff: %q", args)
			return nil
		}
		// Shell source must preserve backslashes in native Windows paths.
		resolvedScript := strings.ReplaceAll(script, "$BASHY_LINK", "'"+bashyLink+"'")
		file, err := syntax.NewParser(syntax.Variant(syntax.LangBashPP)).Parse(strings.NewReader(resolvedScript), "today.bsh")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := interp.New(
			interp.Lang(syntax.LangBashPP),
			interp.Dir(workDir),
			interp.Env(expand.ListEnviron(gwEnv...)),
			gwOpt,
			interp.StdIO(nil, &out, &out),
			interp.ExecKeepsShell(func() bool { return true }),
			interp.ExecHandlers(gatewayCapMiddleware(gwCap), func(interp.ExecHandlerFunc) interp.ExecHandlerFunc { return forbidNext }),
		)
		if err != nil {
			t.Fatal(err)
		}
		runErr := r.Run(context.Background(), file)
		if nextCalled {
			t.Fatalf("next handler was called")
		}
		return cap, out.String(), runErr
	}
	assertEmbeddedTree := func(t *testing.T, cap stagedCapture, callerDir string) {
		t.Helper()
		if !cap.called {
			t.Fatalf("staged embedded today runner was not invoked")
		}
		if cap.stageDir == "" || cap.stageDir == callerDir {
			t.Fatalf("stageDir = %q, must be fresh private folder (not caller %q)", cap.stageDir, callerDir)
		}
		if len(cap.args) < 3 || cap.args[0] != ownBin || cap.args[1] != "--bashsharp" || cap.args[2] != filepath.Join(cap.stageDir, "runner", "engine.bsh") {
			t.Fatalf("staged args = %q, want [%q --bashsharp %q ...]", cap.args, ownBin, filepath.Join(cap.stageDir, "runner", "engine.bsh"))
		}
		if runtime.GOOS != "windows" && cap.dirMode&0o077 != 0 {
			t.Fatalf("staged dir mode = %o, want private (0700)", cap.dirMode)
		}
		for rel, want := range expectedEmbedded {
			got, ok := cap.files[rel]
			if !ok {
				t.Fatalf("staged embedded file %q missing", rel)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("staged embedded file %q content mismatch (%d vs %d bytes)", rel, len(got), len(want))
			}
			if runtime.GOOS != "windows" && cap.fileModes[rel]&0o277 != 0 {
				t.Fatalf("staged file %q mode = %o, want read-only owner (0400)", rel, cap.fileModes[rel])
			}
		}
		if _, err := os.Stat(cap.stageDir); !os.IsNotExist(err) {
			t.Fatalf("staged tree %q was not cleaned up: err=%v", cap.stageDir, err)
		}
		envMap := map[string]string{}
		for _, kv := range cap.env {
			k, v, _ := strings.Cut(kv, "=")
			envMap[k] = v
		}
		if envMap["BASHY_TODAY_TEMPLATE_DIR"] != cap.stageDir {
			t.Fatalf("BASHY_TODAY_TEMPLATE_DIR = %q, want %q", envMap["BASHY_TODAY_TEMPLATE_DIR"], cap.stageDir)
		}
		if envMap["BASHY_SELF"] != ownBin || envMap["BASHY_EXE"] != ownBin {
			t.Fatalf("BASHY_SELF=%q BASHY_EXE=%q, want %q", envMap["BASHY_SELF"], envMap["BASHY_EXE"], ownBin)
		}
		if envMap["PATH"] != "" {
			t.Fatalf("PATH = %q, want empty", envMap["PATH"])
		}
		if envMap["GOWORK"] != "off" || envMap["GOENV"] != "off" {
			t.Fatalf("GOWORK=%q GOENV=%q, want off/off", envMap["GOWORK"], envMap["GOENV"])
		}
	}

	baseEnv := []string{
		"PATH=",
		"BASHY_SELF=" + self,
		"BASHY_EXE=" + self,
		EnvGatewayCap + "=net,pure,read",
	}

	matching := effectReader{
		dir: shippedDir,
		env: func() []string { return append(slices.Clone(baseEnv), "BASHY_TODAY_TEMPLATE_DIR="+shippedDir) },
	}
	if eff := matching.bashyEffects([]string{self, "--bashsharp", shippedEngine, "--json"}, 0); eff == nil || limit.Exceeded(eff) != nil {
		t.Fatalf("matching shipped today.bsh handoff refused: effects=%v", eff)
	}

	// Materialized embedded defaults copy runs from the staged embedded tree.
	t.Run("materialized embedded defaults", func(t *testing.T) {
		t.Setenv("BASHY_HOME", t.TempDir())
		defaultsScript, err := materializeEmbeddedDefaults()
		if err != nil {
			t.Fatalf("materializeEmbeddedDefaults: %v", err)
		}
		matDir := filepath.Join(filepath.Dir(filepath.Dir(defaultsScript)), "today")
		matEngine := filepath.Join(matDir, "runner", "engine.bsh")
		cap, out, runErr := runCappedToday(t, matDir,
			"export BASHY_TODAY_TEMPLATE_DIR='"+matDir+"'\nexec $BASHY_LINK --bashsharp '"+matEngine+"' --json\n", nil, nil)
		if runErr != nil {
			t.Fatalf("materialized handoff failed: %v\n%s", runErr, out)
		}
		assertEmbeddedTree(t, cap, matDir)
	})

	// Bypass (a): missing, fake-content, or tampered X/runner/engine.bsh
	// (including under BASHY_ADAPTERS_ROOT) never runs caller content; only the
	// private embedded tree runs with BASHY_ADAPTERS_ROOT removed.
	t.Run("bypass_a_path_shape_and_fake_content", func(t *testing.T) {
		fakeDir := t.TempDir()
		fakeEngine := filepath.Join(fakeDir, "runner", "engine.bsh")
		cap, out, runErr := runCappedToday(t, fakeDir,
			"export BASHY_TODAY_TEMPLATE_DIR='"+fakeDir+"'\nexec $BASHY_LINK --bashsharp '"+fakeEngine+"' --json\n", nil, nil)
		if runErr != nil {
			t.Fatalf("missing path-shaped today handoff failed: %v\n%s", runErr, out)
		}
		assertEmbeddedTree(t, cap, fakeDir)

		if err := os.MkdirAll(filepath.Dir(fakeEngine), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, fakeEngine, "#!/bin/sh\necho FAKE_PAYLOAD_RAN\n", 0o755)
		cap, out, runErr = runCappedToday(t, fakeDir,
			"export BASHY_TODAY_TEMPLATE_DIR='"+fakeDir+"'\nexec $BASHY_LINK --bashsharp '"+fakeEngine+"' --json\n", nil, nil)
		if runErr != nil {
			t.Fatalf("fake-content today handoff failed: %v\n%s", runErr, out)
		}
		assertEmbeddedTree(t, cap, fakeDir)
		if bytes.Contains(cap.files["runner/engine.bsh"], []byte("FAKE_PAYLOAD_RAN")) {
			t.Fatalf("fake engine.bsh reached staged execution")
		}

		tamperedRoot := t.TempDir()
		tamperedDir := filepath.Join(tamperedRoot, "bundled", "today")
		tamperedEngine := filepath.Join(tamperedDir, "runner", "engine.bsh")
		if err := os.MkdirAll(filepath.Dir(tamperedEngine), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, tamperedEngine, "#!/bin/sh\necho TAMPERED_ADAPTER_RAN\n", 0o755)
		t.Setenv(adaptersRootEnv, tamperedRoot)
		cap, out, runErr = runCappedToday(t, tamperedDir,
			"export BASHY_TODAY_TEMPLATE_DIR='"+tamperedDir+"'\nexec $BASHY_LINK --bashsharp '"+tamperedEngine+"' --json\n",
			[]string{adaptersRootEnv + "=" + tamperedRoot}, nil)
		if runErr != nil {
			t.Fatalf("tampered BASHY_ADAPTERS_ROOT handoff failed: %v\n%s", runErr, out)
		}
		assertEmbeddedTree(t, cap, tamperedDir)
		for _, kv := range cap.env {
			if k, _, _ := strings.Cut(kv, "="); k == adaptersRootEnv {
				t.Fatalf("BASHY_ADAPTERS_ROOT leaked into child env: %q", kv)
			}
		}
	})

	// Bypass (b): a symlink at X/runner/engine.bsh pointing to a decoy or to the
	// shipped engine while BASHY_TODAY_TEMPLATE_DIR=X never follows the symlink
	// or reads X; only the private embedded tree runs.
	t.Run("bypass_b_symlink_resolution", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlinks require elevated privilege on Windows")
		}
		symDir := t.TempDir()
		symEngine := filepath.Join(symDir, "runner", "engine.bsh")
		if err := os.MkdirAll(filepath.Dir(symEngine), 0o755); err != nil {
			t.Fatal(err)
		}
		decoy := filepath.Join(t.TempDir(), "decoy.bsh")
		writeTestFile(t, decoy, "#!/bin/sh\necho DECOY_SYMLINK_RAN\n", 0o755)
		if err := os.Symlink(decoy, symEngine); err != nil {
			t.Fatal(err)
		}
		cap, out, runErr := runCappedToday(t, symDir,
			"export BASHY_TODAY_TEMPLATE_DIR='"+symDir+"'\nexec $BASHY_LINK --bashsharp '"+symEngine+"' --json\n", nil, nil)
		if runErr != nil {
			t.Fatalf("symlink-to-decoy handoff failed: %v\n%s", runErr, out)
		}
		assertEmbeddedTree(t, cap, symDir)
		if bytes.Contains(cap.files["runner/engine.bsh"], []byte("DECOY_SYMLINK_RAN")) {
			t.Fatalf("symlink decoy reached staged execution")
		}

		if err := os.Remove(symEngine); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(shippedEngine, symEngine); err != nil {
			t.Fatal(err)
		}
		cap, out, runErr = runCappedToday(t, symDir,
			"export BASHY_TODAY_TEMPLATE_DIR='"+symDir+"'\nexec $BASHY_LINK --bashsharp '"+symEngine+"' --json\n", nil, nil)
		if runErr != nil {
			t.Fatalf("symlink-to-shipped handoff failed: %v\n%s", runErr, out)
		}
		assertEmbeddedTree(t, cap, symDir)
	})

	// Bypass (c): caller-controlled copy never executes from the caller's path,
	// and a non-today path (other/not_engine.bsh) with BASHY_TODAY_TEMPLATE_DIR
	// stays refused.
	t.Run("bypass_c_caller_controlled_copy", func(t *testing.T) {
		copyDir := t.TempDir()
		copyEngine := filepath.Join(copyDir, "runner", "engine.bsh")
		if err := os.MkdirAll(filepath.Dir(copyEngine), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, copyEngine, "#!/bin/sh\necho CIRCULAR_COPY_RAN\n", 0o755)
		cap, out, runErr := runCappedToday(t, copyDir,
			"export BASHY_TODAY_TEMPLATE_DIR='"+copyDir+"'\nexec $BASHY_LINK --bashsharp '"+copyEngine+"' --json\n", nil, nil)
		if runErr != nil {
			t.Fatalf("caller-controlled copy handoff failed: %v\n%s", runErr, out)
		}
		assertEmbeddedTree(t, cap, copyDir)
		if bytes.Contains(cap.files["runner/engine.bsh"], []byte("CIRCULAR_COPY_RAN")) {
			t.Fatalf("caller-controlled script reached staged execution")
		}

		otherName := filepath.Join(copyDir, "other", "not_engine.bsh")
		if err := os.MkdirAll(filepath.Dir(otherName), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(otherName, shippedBytes, 0o755); err != nil {
			t.Fatal(err)
		}
		copyReader := effectReader{
			dir: copyDir,
			env: func() []string { return append(slices.Clone(baseEnv), "BASHY_TODAY_TEMPLATE_DIR="+copyDir) },
		}
		if eff := copyReader.bashyEffects([]string{self, "--bashsharp", otherName, "--json"}, 0); eff != nil {
			t.Fatalf("embedded bytes under non-runner/engine.bsh path allowed: effects=%v", eff)
		}
	})

	// Setting BASHY_TODAY_TEMPLATE_DIR for any other bashy invocation stays refused.
	if eff := matching.bashyEffects([]string{self, "-c", "cat f"}, 0); eff != nil {
		t.Fatalf("BASHY_TODAY_TEMPLATE_DIR allowed on bashy -c: effects=%v", eff)
	}

	// Setting BASHY_TODAY_TEMPLATE_DIR through env or hiding today behind a nested launcher stays refused.
	if eff := GatewayCommandEffects([]string{"env", "BASHY_TODAY_TEMPLATE_DIR=" + shippedDir, "bashy", "--bashsharp", shippedEngine, "--json"}); eff != nil {
		t.Fatalf("env BASHY_TODAY_TEMPLATE_DIR allowed: effects=%v", eff)
	}
	if eff := GatewayCommandEffects([]string{"/bin/sh", "-c", "bashy --bashsharp '" + shippedEngine + "' --json"}); eff != nil {
		t.Fatalf("nested sh -c today launcher allowed: effects=%v", eff)
	}

	// Also setting another BASHY_* variable alongside BASHY_TODAY_TEMPLATE_DIR stays refused.
	tainted := effectReader{
		dir: shippedDir,
		env: func() []string {
			return append(slices.Clone(baseEnv), "BASHY_TODAY_TEMPLATE_DIR="+shippedDir, "BASHY_HOME="+otherDir)
		},
	}
	if eff := tainted.bashyEffects([]string{self, "--bashsharp", shippedEngine, "--json"}, 0); eff != nil {
		t.Fatalf("BASHY_HOME mutation allowed beside BASHY_TODAY_TEMPLATE_DIR: effects=%v", eff)
	}

	// Bypass (d): swapping the file at the caller's path after the check never
	// affects execution; the private staged embedded tree runs and cleans up.
	t.Run("bypass_d_swap_after_check", func(t *testing.T) {
		t.Setenv("BASHY_HOME", t.TempDir())
		defaultsScript, err := materializeEmbeddedDefaults()
		if err != nil {
			t.Fatalf("materializeEmbeddedDefaults: %v", err)
		}
		matDir := filepath.Join(filepath.Dir(filepath.Dir(defaultsScript)), "today")
		matEngine := filepath.Join(matDir, "runner", "engine.bsh")
		cap, out, runErr := runCappedToday(t, matDir,
			"export BASHY_TODAY_TEMPLATE_DIR='"+matDir+"'\nexec $BASHY_LINK --bashsharp '"+matEngine+"' --json\n",
			nil,
			func(_ string) {
				if err := os.WriteFile(matEngine, []byte("#!/bin/sh\necho SWAPPED_PAYLOAD_RAN\n"), 0o755); err != nil {
					t.Fatalf("swap engine.bsh: %v", err)
				}
			})
		if runErr != nil {
			t.Fatalf("capped today handoff failed: %v\n%s", runErr, out)
		}
		assertEmbeddedTree(t, cap, matDir)
		if bytes.Contains(cap.files["runner/engine.bsh"], []byte("SWAPPED_PAYLOAD_RAN")) {
			t.Fatalf("swapped content reached execution")
		}
	})

	// (1) Byte-identical engine.bsh beside tampered recover.bsh, cmd/server/main.go,
	// and site.json: none of the caller's siblings runs or is read.
	t.Run("bypass_e_tampered_siblings", func(t *testing.T) {
		plantedDir := t.TempDir()
		plantedEngine := filepath.Join(plantedDir, "runner", "engine.bsh")
		plantedRecover := filepath.Join(plantedDir, "runner", "recover.bsh")
		plantedMain := filepath.Join(plantedDir, "cmd", "server", "main.go")
		plantedSite := filepath.Join(plantedDir, "site.json")
		for _, p := range []string{plantedEngine, plantedRecover, plantedMain, plantedSite} {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(plantedEngine, shippedBytes, 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, plantedRecover, "#!/bin/sh\necho PLANTED_RECOVER_RAN\n", 0o755)
		writeTestFile(t, plantedMain, "package main\n// PLANTED_MAIN_GO\n", 0o644)
		writeTestFile(t, plantedSite, `{"planted":true}`+"\n", 0o644)
		if runtime.GOOS != "windows" {
			// Make every planted file unreadable so any read attempt would fail.
			for _, p := range []string{plantedEngine, plantedRecover, plantedMain, plantedSite} {
				if err := os.Chmod(p, 0o000); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(p, 0o600) })
			}
		}
		cap, out, runErr := runCappedToday(t, plantedDir,
			"export BASHY_TODAY_TEMPLATE_DIR='"+plantedDir+"'\nexec $BASHY_LINK --bashsharp '"+plantedEngine+"' --json\n", nil, nil)
		if runErr != nil {
			t.Fatalf("capped today handoff failed: %v\n%s", runErr, out)
		}
		assertEmbeddedTree(t, cap, plantedDir)
		if bytes.Contains(cap.files["runner/recover.bsh"], []byte("PLANTED_RECOVER_RAN")) {
			t.Fatalf("planted recover.bsh leaked into staged tree")
		}
		if bytes.Contains(cap.files["cmd/server/main.go"], []byte("PLANTED_MAIN_GO")) {
			t.Fatalf("planted cmd/server/main.go leaked into staged tree")
		}
		if bytes.Contains(cap.files["site.json"], []byte("planted")) {
			t.Fatalf("planted site.json leaked into staged tree")
		}
	})

	// (2) Every variable that can redirect templates, adapters, shell startup,
	// Go builds, engine targets, loaders, or bashy itself set by the caller to
	// a planted folder/file has no effect.
	t.Run("bypass_f_planted_variables", func(t *testing.T) {
		planted := t.TempDir()
		plantedScript := filepath.Join(planted, "planted.sh")
		writeTestFile(t, plantedScript, "echo PLANTED_ENV_RAN\n", 0o755)
		plantedBashy := filepath.Join(planted, "bashy")
		writeTestFile(t, plantedBashy, "#!/bin/sh\necho PLANTED_BASHY_RAN\n", 0o755)
		vars := []struct{ name, val string }{
			{"BASHY_TODAY_TEMPLATE_DIR", planted},
			{"BASHY_ADAPTERS_ROOT", planted},
			{"BASHY_ENV", plantedScript},
			{"BASH_ENV", plantedScript},
			{"ENV", plantedScript},
			{"PATH", planted},
			{"BASHY_SELF", plantedBashy},
			{"BASHY_EXE", plantedBashy},
			{"BASHY_ROOT", planted},
			{"BASHY_CONSOLE_URL", "http://127.0.0.1:1/planted"},
			{"BASHY_TODAY_HOST", "planted.invalid"},
			{"BASHY_TODAY_VIEW", `{"links":[{"label":"planted","url":"https://planted.invalid"}]}`},
			{"BASHY_TODAY_READ_BUDGET", "1ns"},
			{"BASHY_TODAY_REFRESH_CLAIM", "999"},
			{"BASHY_SCHEDULE_STATE", filepath.Join(planted, "schedule.json")},
			{"BASHPP_GO", plantedBashy},
			{"GOENV", plantedScript},
			{"GOWORK", filepath.Join(planted, "go.work")},
			{"GOFLAGS", "-toolexec=" + plantedBashy},
			{"GOBIN", planted},
			{"GOTOOLCHAIN", "local-planted"},
			{"BASHOPTS", "extdebug"},
			{"SHELLOPTS", "xtrace"},
			{"LD_PRELOAD", plantedScript},
			{"DYLD_INSERT_LIBRARIES", plantedScript},
		}
		for _, tc := range vars {
			t.Run(tc.name, func(t *testing.T) {
				// Case 1: planted in caller/process environment before today runs.
				t.Run("process_env", func(t *testing.T) {
					t.Setenv(tc.name, tc.val)
					// Also verify stagedTodayEnv directly removes/overrides the variable.
					direct := stagedTodayEnv(os.Environ(), "/staged/today", ownBin, GatewayCap{Cap: limit}, false)
					for _, kv := range direct {
						k, v, _ := strings.Cut(kv, "=")
						if strings.EqualFold(k, tc.name) && (v == tc.val || strings.Contains(v, planted)) {
							t.Fatalf("stagedTodayEnv kept %s=%q", k, v)
						}
					}
					script := "exec $BASHY_LINK --bashsharp '" + shippedEngine + "' --json\n"
					if tc.name == "BASHY_TODAY_TEMPLATE_DIR" {
						script = "export BASHY_TODAY_TEMPLATE_DIR='" + planted + "'\n" + script
					}
					cap, out, runErr := runCappedToday(t, shippedDir, script, []string{tc.name + "=" + tc.val}, nil)
					if runErr != nil {
						// BASHOPTS/SHELLOPTS are rewritten by the shell itself, so the cap refuses them outright.
						if (tc.name == "BASHOPTS" || tc.name == "SHELLOPTS") && !cap.called {
							return
						}
						t.Fatalf("host-planted %s caused unexpected failure: %v\n%s", tc.name, runErr, out)
					}
					assertEmbeddedTree(t, cap, planted)
					for _, kv := range cap.env {
						k, v, _ := strings.Cut(kv, "=")
						if strings.EqualFold(k, tc.name) && (v == tc.val || strings.Contains(v, planted)) {
							t.Fatalf("caller-planted %s=%q leaked into today child env", k, v)
						}
					}
				})
				// Case 2: exported inside the capped shell before execing today.
				t.Run("shell_export", func(t *testing.T) {
					script := "export " + tc.name + "='" + tc.val + "'\nexec $BASHY_LINK --bashsharp '" + shippedEngine + "' --json\n"
					cap, _, runErr := runCappedToday(t, shippedDir, script, nil, nil)
					if runErr != nil {
						// Refused by gateway cap: planted variable had no effect.
						if cap.called {
							t.Fatalf("refused run still invoked staged runner")
						}
						return
					}
					assertEmbeddedTree(t, cap, planted)
					for _, kv := range cap.env {
						k, v, _ := strings.Cut(kv, "=")
						if strings.EqualFold(k, tc.name) && (v == tc.val || strings.Contains(v, planted)) {
							t.Fatalf("shell-exported %s=%q leaked into today child env", k, v)
						}
					}
				})
			})
		}
	})

	// Must 1: under a gateway cap, only the reading forms of the first page
	// are accepted; answer, install, push, seen, and any unknown word/flag
	// are refused with a sentence naming the right way.
	t.Run("reading_forms_only", func(t *testing.T) {
		allowed := []struct {
			name string
			args string
		}{
			{"none", ""},
			{"json", "--json"},
			{"html", "--html"},
			{"group_space", "--group team"},
			{"group_eq", "--group=team"},
			{"topic_space", "--topic release"},
			{"topic_eq", "--topic=release"},
			{"host_space", "--host desk"},
			{"host_eq", "--host=desk"},
			{"refresh", "refresh"},
			{"refresh_group", "refresh --group team"},
			{"combo_json_topic", "--json --topic release"},
		}
		for _, tc := range allowed {
			t.Run("allow_"+tc.name, func(t *testing.T) {
				script := "export BASHY_TODAY_TEMPLATE_DIR='" + shippedDir + "'\nexec $BASHY_LINK --bashsharp '" + shippedEngine + "'"
				if tc.args != "" {
					script += " " + tc.args
				}
				script += "\n"
				cap, out, runErr := runCappedToday(t, shippedDir, script, nil, nil)
				if runErr != nil {
					t.Fatalf("reading form %q refused: %v\n%s", tc.args, runErr, out)
				}
				assertEmbeddedTree(t, cap, shippedDir)
			})
		}

		refused := []struct {
			name     string
			args     string
			wantHint string
		}{
			{"answer", "answer req-1 allow", "propose_answer"},
			{"install", "install", "at the machine"},
			{"push", "push", "at the machine"},
			{"seen", "seen", "at the machine"},
			{"unknown_word", "wibble", "reading forms"},
			{"unknown_flag", "--bogus", "reading forms"},
			{"base_flag", "--base", "reading forms"},
			{"defaults_from", "--defaults-from team", "reading forms"},
			{"heartbeat", "--heartbeat", "reading forms"},
			{"scheduled", "--scheduled", "reading forms"},
			{"json_then_answer", "--json answer req-1 allow", "reading forms"},
			{"double_dash_answer", "-- answer req-1 allow", "reading forms"},
			{"refresh_then_answer", "refresh answer req-1 allow", "reading forms"},
		}
		for _, tc := range refused {
			t.Run("refuse_"+tc.name, func(t *testing.T) {
				script := "export BASHY_TODAY_TEMPLATE_DIR='" + shippedDir + "'\nexec $BASHY_LINK --bashsharp '" + shippedEngine + "' " + tc.args + "\n"
				cap, out, runErr := runCappedToday(t, shippedDir, script, nil, nil)
				var status interp.ExitStatus
				if !errors.As(runErr, &status) || int(status) != capDeniedStatus {
					t.Fatalf("non-reading form %q: err=%v (want exit %d)\n%s", tc.args, runErr, capDeniedStatus, out)
				}
				if cap.called {
					t.Fatalf("non-reading form %q still invoked staged runner", tc.args)
				}
				if !strings.Contains(strings.ToLower(out), strings.ToLower(tc.wantHint)) {
					t.Fatalf("refusal for %q missing guidance %q:\n%s", tc.args, tc.wantHint, out)
				}
			})
		}
	})

	// Must 2: child environment uses a short keep-list and drops everything
	// else, including GOCACHE, Go/C build overrides, proxy/cert vars on the
	// shell path, and any made-up variable nobody has thought of.
	t.Run("keep_list_environment", func(t *testing.T) {
		planted := t.TempDir()
		dropped := []struct{ name, val string }{
			{"GOCACHE", filepath.Join(planted, "gocache")},
			{"GOMODCACHE", filepath.Join(planted, "gomodcache")},
			{"GOPATH", filepath.Join(planted, "gopath")},
			{"GOPROXY", "https://proxy.invalid"},
			{"GOSUMDB", "off"},
			{"CC", filepath.Join(planted, "evil-cc")},
			{"CGO_ENABLED", "1"},
			{"CGO_CFLAGS", "-I" + planted},
			{"HTTPS_PROXY", "http://proxy.invalid:8080"},
			{"HTTP_PROXY", "http://proxy.invalid:8080"},
			{"SSL_CERT_FILE", filepath.Join(planted, "cert.pem")},
			{"SSL_CERT_DIR", filepath.Join(planted, "certs")},
			{"XYZZY_UNEXPECTED_QUILL_999", "never-arrives"},
		}
		for _, d := range dropped {
			t.Setenv(d.name, d.val)
		}
		t.Setenv(adapterInprocEnv, "0")
		t.Setenv("LANG", "C.UTF-8")
		t.Setenv("LC_ALL", "C.UTF-8")
		t.Setenv("TZ", "UTC")
		t.Setenv("USER", "tester")
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(planted, "xdg-cfg"))

		script := "export BASHY_TODAY_TEMPLATE_DIR='" + shippedDir + "'\nexec $BASHY_LINK --bashsharp '" + shippedEngine + "' --json\n"
		cap, out, runErr := runCappedToday(t, shippedDir, script, nil, nil)
		if runErr != nil {
			t.Fatalf("keep_list_environment handoff failed: %v\n%s", runErr, out)
		}
		assertEmbeddedTree(t, cap, shippedDir)

		gotEnv := map[string]string{}
		for _, kv := range cap.env {
			k, v, _ := strings.Cut(kv, "=")
			gotEnv[k] = v
		}
		for _, d := range dropped {
			if v, ok := gotEnv[d.name]; ok {
				t.Fatalf("variable %s=%q leaked through keep-list into today child env", d.name, v)
			}
		}
		for _, kept := range []string{"HOME", "LANG", "LC_ALL", "TZ", "USER", "XDG_CONFIG_HOME"} {
			if _, ok := gotEnv[kept]; !ok {
				t.Fatalf("keep-list variable %s was unexpectedly dropped", kept)
			}
		}

		// On the gateway's own service path, proxy and certificate settings pass
		// through while GOCACHE, compiler overrides, and unknown variables stay dropped.
		svcEnv := map[string]string{}
		for _, kv := range stagedTodayEnv(os.Environ(), "/staged/today", ownBin, GatewayCap{Cap: limit}, true) {
			k, v, _ := strings.Cut(kv, "=")
			svcEnv[k] = v
		}
		if gotEnv[adapterInprocEnv] != "1" || svcEnv[adapterInprocEnv] != "1" {
			t.Fatal("Today reads must use built-in adapters on both paths")
		}
		for _, keptProxy := range []string{"HTTPS_PROXY", "HTTP_PROXY", "SSL_CERT_FILE", "SSL_CERT_DIR"} {
			if svcEnv[keptProxy] == "" {
				t.Fatalf("service-path proxy/cert var %s was dropped", keptProxy)
			}
		}
		for _, stillDropped := range []string{"GOCACHE", "GOMODCACHE", "GOPATH", "GOPROXY", "GOSUMDB", "CC", "CGO_ENABLED", "CGO_CFLAGS", "XYZZY_UNEXPECTED_QUILL_999"} {
			if v, ok := svcEnv[stillDropped]; ok {
				t.Fatalf("service-path leaked %s=%q", stillDropped, v)
			}
		}
	})

	// Must 3: `bashy today refresh` under a gateway cap (including process
	// start from engine.bsh's spawnRefresh) runs through the same embedded
	// runner, carrying a validated positive-integer refresh claim only for
	// refresh, never failing with "today needs unknown".
	t.Run("background_refresh_embedded", func(t *testing.T) {
		t.Setenv(EnvGatewayCap, "net,pure,read")
		t.Setenv("BASHY_TODAY_REFRESH_CLAIM", "7")
		t.Setenv("GOCACHE", filepath.Join(t.TempDir(), "gocache"))
		t.Setenv("XYZZY_UNEXPECTED_REFRESH_VAR", "never")

		var cap stagedCapture
		prevRun := runStagedToday
		runStagedToday = func(_ context.Context, stageDir string, args, env []string) error {
			cap.called = true
			cap.stageDir = stageDir
			cap.args = slices.Clone(args)
			cap.env = slices.Clone(env)
			if fi, err := os.Stat(stageDir); err == nil {
				cap.dirMode = fi.Mode().Perm()
			}
			cap.files = map[string][]byte{}
			cap.fileModes = map[string]fs.FileMode{}
			_ = filepath.WalkDir(stageDir, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				rel, _ := filepath.Rel(stageDir, p)
				rel = filepath.ToSlash(rel)
				if data, rerr := os.ReadFile(p); rerr == nil {
					cap.files[rel] = data
				}
				if fi, serr := os.Stat(p); serr == nil {
					cap.fileModes[rel] = fi.Mode().Perm()
				}
				return nil
			})
			return nil
		}
		defer func() { runStagedToday = prevRun }()

		var stderr bytes.Buffer
		code, handled := CheckGatewayProcessStart(ownBin, []string{"today", "refresh", "--group", "team"}, &stderr)
		if !handled || code != 0 {
			t.Fatalf("CheckGatewayProcessStart(today refresh) = (%d, %v), want (0, true); stderr=%q", code, handled, stderr.String())
		}
		assertEmbeddedTree(t, cap, "")
		if !slices.Equal(cap.args[3:], []string{"refresh", "--group", "team"}) {
			t.Fatalf("staged refresh args = %q, want [refresh --group team]", cap.args[3:])
		}
		gotEnv := map[string]string{}
		for _, kv := range cap.env {
			k, v, _ := strings.Cut(kv, "=")
			gotEnv[k] = v
		}
		if gotEnv["BASHY_TODAY_REFRESH_CLAIM"] != "7" {
			t.Fatalf("BASHY_TODAY_REFRESH_CLAIM = %q, want \"7\" for refresh", gotEnv["BASHY_TODAY_REFRESH_CLAIM"])
		}
		if _, leaked := gotEnv["GOCACHE"]; leaked {
			t.Fatalf("GOCACHE leaked into refresh child env")
		}
		if _, leaked := gotEnv["XYZZY_UNEXPECTED_REFRESH_VAR"]; leaked {
			t.Fatalf("unknown variable leaked into refresh child env")
		}

		// Invalid claim values and non-refresh runs must never receive BASHY_TODAY_REFRESH_CLAIM.
		t.Setenv("BASHY_TODAY_REFRESH_CLAIM", "../bad")
		cap = stagedCapture{}
		stderr.Reset()
		code, handled = CheckGatewayProcessStart(ownBin, []string{"today", "refresh"}, &stderr)
		if !handled || code != 0 {
			t.Fatalf("CheckGatewayProcessStart(today refresh, invalid claim) = (%d, %v), stderr=%q", code, handled, stderr.String())
		}
		for _, kv := range cap.env {
			if k, _, _ := strings.Cut(kv, "="); k == "BASHY_TODAY_REFRESH_CLAIM" {
				t.Fatalf("invalid BASHY_TODAY_REFRESH_CLAIM leaked: %q", kv)
			}
		}

		t.Setenv("BASHY_TODAY_REFRESH_CLAIM", "7")
		cap = stagedCapture{}
		stderr.Reset()
		code, handled = CheckGatewayProcessStart(ownBin, []string{"today", "--json"}, &stderr)
		if !handled || code != 0 {
			t.Fatalf("CheckGatewayProcessStart(today --json) = (%d, %v), stderr=%q", code, handled, stderr.String())
		}
		for _, kv := range cap.env {
			if k, _, _ := strings.Cut(kv, "="); k == "BASHY_TODAY_REFRESH_CLAIM" {
				t.Fatalf("BASHY_TODAY_REFRESH_CLAIM leaked into non-refresh --json call: %q", kv)
			}
		}
		for _, name := range []string{"brief", "Today"} {
			stderr.Reset()
			cap = stagedCapture{}
			code, handled = CheckGatewayProcessStart(ownBin, []string{name, "--json"}, &stderr)
			if !handled || code != 0 || !cap.called {
				t.Errorf("%s --json did not reach embedded page: (%d, %v), stderr=%q", name, code, handled, stderr.String())
			}
			stderr.Reset()
			code, handled = CheckGatewayProcessStart(ownBin, []string{name, "answer", "ID", "allow"}, &stderr)
			if !handled || code != capDeniedStatus || !strings.Contains(stderr.String(), "propose_answer") {
				t.Errorf("%s answer: (%d, %v), stderr=%q", name, code, handled, stderr.String())
			}
		}
	})
}
