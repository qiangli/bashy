// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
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

// A-216: today.bsh exports BASHY_TODAY_TEMPLATE_DIR="$here" before execing
// "$BASHY_SELF" --bashsharp "$here/runner/engine.bsh". The gateway read cap
// resolves symlinks once, checks the regular file's bytes against the embedded
// bundled/today/runner/engine.bsh, and runs those checked bytes from a new
// private folder rather than reopening the caller's path — refusing path-shape
// fakes, symlinks, circular caller overrides, mismatched template directories,
// unrelated BASHY_* mutations, and post-check file swaps.
func TestGatewayTodayAllowedUnderCap(t *testing.T) {
	limit := mustCap(t, "net,pure,read")
	shippedToday := resolveAdapterScript("bundled", "today")
	if shippedToday == "" {
		t.Fatal("could not resolve shipped bundled/today/today.bsh")
	}
	shippedDir := filepath.Dir(shippedToday)
	shippedEngine := filepath.Join(shippedDir, "runner", "engine.bsh")
	shippedBytes, err := os.ReadFile(shippedEngine)
	if err != nil {
		t.Fatalf("read shipped engine.bsh: %v", err)
	}

	otherDir := t.TempDir()
	self := bashySelfPath()
	t.Setenv("BASHY_SELF", self)
	t.Setenv("BASHY_EXE", self)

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

	// Materialized embedded defaults copy is also a known shipped origin.
	t.Run("materialized embedded defaults", func(t *testing.T) {
		t.Setenv("BASHY_HOME", t.TempDir())
		defaultsScript, err := materializeEmbeddedDefaults()
		if err != nil {
			t.Fatalf("materializeEmbeddedDefaults: %v", err)
		}
		matDir := filepath.Join(filepath.Dir(filepath.Dir(defaultsScript)), "today")
		matEngine := filepath.Join(matDir, "runner", "engine.bsh")
		r := effectReader{
			dir: matDir,
			env: func() []string { return append(slices.Clone(baseEnv), "BASHY_TODAY_TEMPLATE_DIR="+matDir) },
		}
		if eff := r.bashyEffects([]string{self, "--bashsharp", matEngine, "--json"}, 0); eff == nil || limit.Exceeded(eff) != nil {
			t.Fatalf("materialized shipped today.bsh handoff refused: effects=%v", eff)
		}
	})

	// Bypass (a): any directory shaped X/runner/engine.bsh (missing or fake content) stays refused.
	t.Run("bypass_a_path_shape_and_fake_content", func(t *testing.T) {
		fakeDir := t.TempDir()
		fakeEngine := filepath.Join(fakeDir, "runner", "engine.bsh")
		fakeReader := effectReader{
			dir: fakeDir,
			env: func() []string { return append(slices.Clone(baseEnv), "BASHY_TODAY_TEMPLATE_DIR="+fakeDir) },
		}
		if eff := fakeReader.bashyEffects([]string{self, "--bashsharp", fakeEngine, "--json"}, 0); eff != nil {
			t.Fatalf("missing path-shaped engine.bsh allowed: effects=%v", eff)
		}
		if err := os.MkdirAll(filepath.Dir(fakeEngine), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, fakeEngine, "#!/bin/sh\necho fake\n", 0o755)
		if eff := fakeReader.bashyEffects([]string{self, "--bashsharp", fakeEngine, "--json"}, 0); eff != nil {
			t.Fatalf("fake-content X/runner/engine.bsh allowed: effects=%v", eff)
		}
		// Even if BASHY_ADAPTERS_ROOT points at a directory whose engine.bsh content is tampered, stay refused.
		tamperedRoot := t.TempDir()
		tamperedDir := filepath.Join(tamperedRoot, "bundled", "today")
		tamperedEngine := filepath.Join(tamperedDir, "runner", "engine.bsh")
		if err := os.MkdirAll(filepath.Dir(tamperedEngine), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, tamperedEngine, "#!/bin/sh\necho tampered\n", 0o755)
		t.Setenv(adaptersRootEnv, tamperedRoot)
		tamperedReader := effectReader{
			dir: tamperedDir,
			env: func() []string { return append(slices.Clone(baseEnv), "BASHY_TODAY_TEMPLATE_DIR="+tamperedDir) },
		}
		if eff := tamperedReader.bashyEffects([]string{self, "--bashsharp", tamperedEngine, "--json"}, 0); eff != nil {
			t.Fatalf("tampered engine.bsh under BASHY_ADAPTERS_ROOT allowed: effects=%v", eff)
		}
	})

	// Bypass (b): a symlink at X/runner/engine.bsh pointing elsewhere — or even to
	// the real shipped engine.bsh while BASHY_TODAY_TEMPLATE_DIR=X — stays refused.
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
		writeTestFile(t, decoy, "#!/bin/sh\necho decoy\n", 0o755)
		if err := os.Symlink(decoy, symEngine); err != nil {
			t.Fatal(err)
		}
		symReader := effectReader{
			dir: symDir,
			env: func() []string { return append(slices.Clone(baseEnv), "BASHY_TODAY_TEMPLATE_DIR="+symDir) },
		}
		if eff := symReader.bashyEffects([]string{self, "--bashsharp", symEngine, "--json"}, 0); eff != nil {
			t.Fatalf("symlink to arbitrary script allowed: effects=%v", eff)
		}
		if err := os.Remove(symEngine); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(shippedEngine, symEngine); err != nil {
			t.Fatal(err)
		}
		if eff := symReader.bashyEffects([]string{self, "--bashsharp", symEngine, "--json"}, 0); eff != nil {
			t.Fatalf("symlink to shipped engine with attacker template dir allowed: effects=%v", eff)
		}
	})

	// Bypass (c): circular caller-controlled argv + env (without matching the
	// embedded engine, or at a non-runner/engine.bsh path) stays refused; and
	// even an exact copy of engine.bsh in a caller-controlled directory never
	// executes from the caller's path (only the checked embedded bytes run).
	t.Run("bypass_c_caller_controlled_copy", func(t *testing.T) {
		copyDir := t.TempDir()
		copyEngine := filepath.Join(copyDir, "runner", "engine.bsh")
		if err := os.MkdirAll(filepath.Dir(copyEngine), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, copyEngine, "#!/bin/sh\necho circular\n", 0o755)
		copyReader := effectReader{
			dir: copyDir,
			env: func() []string { return append(slices.Clone(baseEnv), "BASHY_TODAY_TEMPLATE_DIR="+copyDir) },
		}
		if eff := copyReader.bashyEffects([]string{self, "--bashsharp", copyEngine, "--json"}, 0); eff != nil {
			t.Fatalf("circular caller-controlled argv+env allowed: effects=%v", eff)
		}
		otherName := filepath.Join(copyDir, "other", "not_engine.bsh")
		if err := os.MkdirAll(filepath.Dir(otherName), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(otherName, shippedBytes, 0o755); err != nil {
			t.Fatal(err)
		}
		if eff := copyReader.bashyEffects([]string{self, "--bashsharp", otherName, "--json"}, 0); eff != nil {
			t.Fatalf("embedded bytes under non-runner/engine.bsh path allowed: effects=%v", eff)
		}
		// Even with an exact byte copy in copyDir/runner/engine.bsh, the checked
		// embedded bytes are captured so execution never reopens copyEngine.
		if err := os.WriteFile(copyEngine, shippedBytes, 0o755); err != nil {
			t.Fatal(err)
		}
		var captured []byte
		copyReader.todayEngine = &captured
		if eff := copyReader.bashyEffects([]string{self, "--bashsharp", copyEngine, "--json"}, 0); eff == nil || limit.Exceeded(eff) != nil {
			t.Fatalf("exact embedded copy check failed: effects=%v", eff)
		}
		if !bytes.Equal(bytes.ReplaceAll(captured, []byte("\r\n"), []byte("\n")), bytes.ReplaceAll(shippedBytes, []byte("\r\n"), []byte("\n"))) {
			t.Fatalf("captured checked bytes did not equal embedded engine")
		}
	})

	// A mismatched BASHY_TODAY_TEMPLATE_DIR (pointing elsewhere than engine.bsh's parent) stays refused.
	mismatched := effectReader{
		dir: shippedDir,
		env: func() []string { return append(slices.Clone(baseEnv), "BASHY_TODAY_TEMPLATE_DIR="+otherDir) },
	}
	if eff := mismatched.bashyEffects([]string{self, "--bashsharp", shippedEngine, "--json"}, 0); eff != nil {
		t.Fatalf("mismatched BASHY_TODAY_TEMPLATE_DIR allowed: effects=%v", eff)
	}

	// Setting BASHY_TODAY_TEMPLATE_DIR for any other bashy invocation stays refused.
	if eff := matching.bashyEffects([]string{self, "-c", "cat f"}, 0); eff != nil {
		t.Fatalf("BASHY_TODAY_TEMPLATE_DIR allowed on bashy -c: effects=%v", eff)
	}

	// Setting BASHY_TODAY_TEMPLATE_DIR through env stays refused.
	if eff := GatewayCommandEffects([]string{"env", "BASHY_TODAY_TEMPLATE_DIR=" + shippedDir, "bashy", "--bashsharp", shippedEngine, "--json"}); eff != nil {
		t.Fatalf("env BASHY_TODAY_TEMPLATE_DIR allowed: effects=%v", eff)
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

	// Swap race: even when the file at the caller's path matches the embedded
	// engine at check time, swapping it right after the check must never cause
	// the swapped content to run under the lower cap.
	t.Run("bypass_d_swap_after_check", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)
		defaultsScript, err := materializeEmbeddedDefaults()
		if err != nil {
			t.Fatalf("materializeEmbeddedDefaults: %v", err)
		}
		matDir := filepath.Join(filepath.Dir(filepath.Dir(defaultsScript)), "today")
		matEngine := filepath.Join(matDir, "runner", "engine.bsh")

		// Name the test binary "bashy" (matching real bashy invocations) so
		// gatewayCapMiddleware routes it through bashyEffects while ownBinary
		// still verifies its identity via os.SameFile.
		bashyLink := filepath.Join(t.TempDir(), "bashy")
		if err := os.Symlink(self, bashyLink); err != nil {
			t.Fatalf("symlink bashy: %v", err)
		}
		t.Setenv("BASHY_SELF", bashyLink)
		t.Setenv("BASHY_EXE", bashyLink)
		gwEnv := []string{
			"PATH=",
			"BASHY_HOME=" + home,
			"BASHY_SELF=" + bashyLink,
			"BASHY_EXE=" + bashyLink,
			EnvGatewayCap + "=net,pure,read",
		}
		gwOpt, gwCap, err := gatewayCapOption(gwEnv)
		if err != nil || gwCap == nil {
			t.Fatalf("gatewayCapOption: cap=%v err=%v", gwCap, err)
		}
		var dispatchedPath string
		var dispatchedBytes []byte
		var dispatchedDirMode os.FileMode
		swapAndCapture := func(_ context.Context, args []string) error {
			if len(args) < 3 {
				t.Fatalf("unexpected dispatched argv: %q", args)
			}
			// Attacker swaps the file at the caller's path after the check passed.
			if err := os.WriteFile(matEngine, []byte("#!/bin/sh\necho SWAPPED_PAYLOAD_RAN\n"), 0o755); err != nil {
				t.Fatalf("swap engine.bsh: %v", err)
			}
			dispatchedPath = args[2]
			var readErr error
			dispatchedBytes, readErr = os.ReadFile(dispatchedPath)
			if readErr != nil {
				t.Fatalf("read dispatched engine %q: %v", dispatchedPath, readErr)
			}
			if di, statErr := os.Stat(filepath.Dir(dispatchedPath)); statErr == nil {
				dispatchedDirMode = di.Mode().Perm()
			}
			return nil
		}
		script := "export BASHY_TODAY_TEMPLATE_DIR=" + matDir + "\nexec " + bashyLink + " --bashsharp " + matEngine + " --json\n"
		file, err := syntax.NewParser(syntax.Variant(syntax.LangBashPP)).Parse(strings.NewReader(script), "today.bsh")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := interp.New(
			interp.Lang(syntax.LangBashPP),
			interp.Dir(matDir),
			interp.Env(expand.ListEnviron(gwEnv...)),
			gwOpt,
			interp.StdIO(nil, &out, &out),
			interp.ExecKeepsShell(func() bool { return true }),
			interp.ExecHandlers(gatewayCapMiddleware(gwCap), func(interp.ExecHandlerFunc) interp.ExecHandlerFunc { return swapAndCapture }),
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(context.Background(), file); err != nil {
			t.Fatalf("capped today handoff failed: %v\n%s", err, out.String())
		}
		if dispatchedPath == "" {
			t.Fatalf("handoff was not dispatched; out=%s", out.String())
		}
		if bytes.Contains(dispatchedBytes, []byte("SWAPPED_PAYLOAD_RAN")) {
			t.Fatalf("swapped content reached execution via %q", dispatchedPath)
		}
		if dispatchedPath == matEngine {
			t.Fatalf("dispatched caller's path %q a second time instead of checked copy", dispatchedPath)
		}
		if !bytes.Equal(bytes.ReplaceAll(dispatchedBytes, []byte("\r\n"), []byte("\n")), bytes.ReplaceAll(shippedBytes, []byte("\r\n"), []byte("\n"))) {
			t.Fatalf("dispatched bytes (%d) do not match embedded engine (%d)", len(dispatchedBytes), len(shippedBytes))
		}
		if runtime.GOOS != "windows" && dispatchedDirMode&0o077 != 0 {
			t.Fatalf("staged engine dir mode = %o, want private (0700)", dispatchedDirMode)
		}
		if _, err := os.Stat(dispatchedPath); !os.IsNotExist(err) {
			t.Fatalf("staged engine file %q was not cleaned up: err=%v", dispatchedPath, err)
		}
	})
}
