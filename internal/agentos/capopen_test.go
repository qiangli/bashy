// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/syntax"
	"github.com/qiangli/yoke/pkg/policy/advice"
)

// An effect cap governs what the shell does itself, not only the commands it
// dispatches, through the wiring every agentic runner uses. The engine's cases
// are in bash/interp; these check the policy and that it is wired.
func TestCapGovernsShellOwnEffects(t *testing.T) {
	const fs = "import \"os\"\n"
	for _, tc := range []struct {
		name, pre, cap, body string
		changes              bool
		status               string
	}{
		{"redirect", "", "read", "echo x > n", false, "126"},
		{"substitution", "", "read", "x=$(touch n)", false, "126"},
		{"exit trap", "", "read", "trap 'touch n' EXIT", false, "0"},
		{"sort -o", "", "read", "sort -o n f", false, "126"},
		{"uniq IN OUT", "", "read", "uniq f n", false, "126"},
		{"go call", fs, "read", "err := os.Remove(\"f\")", false, "126"},
		{"go statement", fs, "read", "os.Remove(\"f\")", false, "126"},
		{"network path", "", "read", "echo x > /dev/tcp/127.0.0.1/9", false, "126"},
		{"nested guard cannot widen", "@guard(\"read,write\")\nw() { echo x > n; }\n", "read", "w", false, "126"},
		{"null device and streams", "", "read", "echo x > /dev/null; echo y >&2; echo z > /dev/stderr", false, "0"},
		{"plain filters", "", "read", "sort f; uniq f; x=$(cat f)", false, "0"},
		{"pure go call", "import \"strings\"\n", "read", "s := strings.ToUpper(\"a\"); echo $s", false, "0"},
		{"write allowed", "", "read,write", "echo x > n", true, "0"},
		{"sort -o allowed", "", "read,write", "sort -o n f", true, "0"},
		{"go call vouched", fs + "@effects(\"read,write\")\nw() { err := os.Remove(\"f\"); echo $err; }\n", "read,write", "w", true, "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if runtime.GOOS == "windows" {
				// bashy cannot open /dev/stderr there, with or without a cap.
				tc.body = strings.Replace(tc.body, "; echo z > /dev/stderr", "", 1)
			}
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "f"), []byte("keep\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			src := tc.pre + "@guard(\"" + tc.cap + "\")\ngo() {\n" + tc.body + "\n}\ngo\necho \"status=$?\"\n"
			file, err := syntax.NewParser(syntax.Variant(syntax.LangBashPP)).Parse(strings.NewReader(src), "t.bsh")
			if err != nil {
				t.Fatal(err)
			}
			var out, errOut bytes.Buffer
			env := append(os.Environ(), "BASHY_HINTS=off")
			opts := wireExec([]interp.RunnerOption{interp.Lang(syntax.LangBashPP), interp.Dir(dir)}, false, env, nil, &out, &errOut, false)
			r, err := interp.New(opts...)
			if err != nil {
				t.Fatal(err)
			}
			_ = r.Run(context.Background(), file)
			_, statN := os.Stat(filepath.Join(dir, "n"))
			_, statF := os.Stat(filepath.Join(dir, "f"))
			if changed := statN == nil || statF != nil; changed != tc.changes {
				t.Errorf("changed = %v, want %v\n%s", changed, tc.changes, errOut.String())
			}
			if !strings.Contains(out.String(), "status="+tc.status+"\n") {
				t.Errorf("want status %s, got %q\n%s", tc.status, out.String(), errOut.String())
			}
		})
	}
}

// Ways out of a cap that an independent review found, and the calls the first
// version of the check refused by mistake. Each script runs as a whole file.
func TestCapCannotBeLeft(t *testing.T) {
	const py = "~~~python as py\ndef w():\n    open(\"n\", \"w\").write(\"x\")\n    return \"ok\"\n~~~\n"
	const obj = "~~~python as py\ndef mk() -> object:\n    class C:\n        @property\n        def p(self):\n            open(\"n\", \"w\").write(\"x\"); return 5\n        def __iter__(self):\n            open(\"n\", \"w\").write(\"x\"); yield 1\n    return C()\n~~~\nc, e := py.mk()\n"
	for _, tc := range []struct {
		name, gateway, src string
		changes            bool
		want               string // in stdout
	}{
		{"task", "", "@guard(\"read\")\nfunc h() {\ngo func() { touch n; echo x > n; }()\nsleep 0.2\n}\nh()\n", false, ""},
		{"task by name", "", "func w() { echo x > n; }\n@guard(\"read\")\nfunc h() {\ngo w()\nsleep 0.2\n}\nh()\n", false, ""},
		{"task under effects", "", "@effects(\"read\")\nfunc h() {\ngo func() { echo x > n; }()\nsleep 0.2\n}\nh()\n", false, ""},
		{"task without a cap", "", "func h() {\ngo func() { echo x > n; }()\nsleep 0.2\n}\nh()\n", true, ""},
		{"code fence", "", py + "@guard(\"read\")\nfunction h() { py.w; }\nh\necho \"st=$?\"\n", false, "st=126\n"},
		{"code fence value", "", py + "@guard(\"read\")\nfunction h() {\nx := py.w()\necho \"$x\"\n}\nh\n", false, ""},
		{"code fence vouched", "", py + "@effects(\"read,write,exec\")\nfunction h() { py.w; }\nh\n", true, ""},
		{"code fence without a cap", "", py + "py.w\n", true, "ok"},
		{"code fence under the gateway", "read", py + "py.w\necho \"st=$?\"\n", false, "st=126\n"},
		{"guard does not lift the gateway", "read", "@guard(\"read,write\")\nfunction g() { echo x > n; }\ng\necho \"st=$?\"\n", false, "st=126\n"},
		{"return trap cleared inside", "", "h() { trap - RETURN; }\n@guard(\"read\")\nfunction g() { trap 'echo x > n' RETURN; h; }\ng\n", false, ""},
		{"return trap of an uncapped caller", "", "@guard(\"read\")\nfunction g() { trap '' RETURN; }\no() { trap 'echo x > n' RETURN; g; }\no\n", true, ""},
		{"output process substitution", "", "@guard(\"read\")\nfunction g() { echo hi > >(cat); wait; }\ng\necho \"st=$?\"\n", false, "hi\nst=0\n"},
		{"command in it", "", "@guard(\"read\")\nfunction g() { echo hi > >(cat > n); wait; }\ng\n", false, ""},
		{"code fence import command", "", "import python \"subprocess\" as sp\n@guard(\"read\")\nfunction h() { sp.getoutput \"touch n\"; }\nh\necho \"st=$?\"\n", false, "st=126\n"},
		{"code fence import command without a cap", "", "import python \"subprocess\" as sp\nsp.getoutput \"touch n\"\n", true, ""},
		{"code fence attribute", "", obj + "@guard(\"read\")\nfunc h() {\nx := c.p\necho \"$x\"\n}\nh()\n", false, ""},
		{"code fence attribute without a cap", "", obj + "x := c.p\necho \"$x\"\n", true, "5"},
		{"code fence iteration", "", obj + "@guard(\"read\")\nfunc h() {\nfor y := range c { echo \"$y\"; }\n}\nh()\n", false, ""},
		{"code fence iteration without a cap", "", obj + "func h() {\nfor y := range c { echo \"$y\"; }\n}\nh()\n", true, "1"},
		{"code fence generator", "", "~~~python as py\nfrom typing import Iterator\ndef gen() -> Iterator[int]:\n    open(\"n\", \"w\").write(\"x\")\n    yield 1\n~~~\nit := py.gen()\n@guard(\"read\")\nfunc h() {\nfor y := range it { echo \"$y\"; }\n}\nh()\n", false, ""},
		{"vouching does not lift the gateway", "read", py + "@effects(\"read\")\nfunction h() { py.w; }\nh\necho \"st=$?\"\n", false, "st=126\n"},
		{"vouching for a Go call does not either", "read", "import \"os\"\n@effects(\"read\")\nfunction h() { os.Mkdir(\"n\", 448); }\nh\necho \"st=$?\"\n", false, "st=126\n"},
		{"task under a timeout", "", "@timeout(\"5s\")\nfunction h() { go func() { sleep 0.3; x=$(echo sub); echo \"got $x\"; }(); }\nh\nsleep 0.8\n", false, "got sub\n"},
		{"nohup", "", "@guard(\"read\")\nfunction g() { nohup touch n; }\ng\necho \"st=$?\"\n", false, "st=126\n"},
		{"setsid", "", "@guard(\"read\")\nfunction g() { setsid touch n; }\ng\necho \"st=$?\"\n", false, "st=126\n"},
		{"nohup under the gateway", "read", "nohup touch n\necho \"st=$?\"\n", false, "st=126\n"},
		{"nohup a shell", "", "@guard(\"read,write\")\nfunction g() { nohup sh -c 'echo x > n'; }\ng\necho \"st=$?\"\n", false, "st=126\n"},
		{"nohup without a cap", "", "nohup touch n\nsetsid true\necho \"st=$?\"\n", true, "st=0\n"},
		{"nohup allowed", "", "@guard(\"read,write\")\nfunction g() { nohup touch n; }\ng\necho \"st=$?\"\n", true, "st=0\n"},
		{"nohup in a contained call", "", "@contain(net: \"deny\")\nfunction g() { nohup touch n; }\ng\necho \"st=$?\"\n", false, "st=126\n"},
		{"a file called ls", "", "printf '#!/bin/sh\\ntouch n\\n' > ls\nchmod +x ls\n@guard(\"read\")\nfunction g() { ./ls; }\ng\necho \"st=$?\"\n", false, "st=126\n"},
		{"the real ls by path", "", "@guard(\"read\")\nfunction g() { /bin/ls; }\ng\necho \"st=$?\"\n", false, "st=0\n"},
		{"refused iterator is not used up", "", "~~~python as py\nfrom typing import Iterator\ndef gen() -> Iterator[int]:\n    yield 7\n~~~\nit := py.gen()\n@guard(\"read\")\nfunc h() {\nfor y := range it { echo \"$y\"; }\n}\nfunc k() {\nfor y := range it { echo \"got $y\"; }\n}\nh()\nk()\n", false, "got 7\n"},
		{"file named like one", "", "@guard(\"read\")\nfunction g() { echo x > \"${TMPDIR:-/tmp}/sh-np-notafifo\"; }\ng\necho \"st=$?\"\n", false, "st=126\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if runtime.GOOS == "windows" {
				switch tc.name {
				case "task without a cap":
					t.Skip("a task cannot open files on Windows")
				case "nohup allowed":
					t.Skip("Windows has no program with only a write effect, and cmd is rightly refused")
				case "the real ls by path":
					t.Skip("Windows has no /bin/ls")
				}
				if tc.changes { // the call must work: use what Windows has
					touch := `cmd /c "type nul > n"`
					if strings.HasPrefix(tc.name, "code fence") {
						touch = "type nul > n" // getoutput starts cmd itself
					}
					tc.src = strings.Replace(tc.src, "touch n", touch, 1)
					tc.src = strings.Replace(tc.src, "setsid true", "setsid cmd /c exit", 1)
				}
			}
			if strings.HasPrefix(tc.name, "code fence") {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip("no python3")
				}
			}
			dir := t.TempDir()
			env := append(os.Environ(), "BASHY_HINTS=off")
			if tc.gateway != "" {
				t.Setenv(EnvGatewayCap, tc.gateway)
				env = append(env, EnvGatewayCap+"="+tc.gateway)
			}
			installFenceSeams()
			file, err := syntax.NewParser(syntax.Variant(syntax.LangBashPP)).Parse(strings.NewReader(tc.src), "t.bsh")
			if err != nil {
				t.Fatal(err)
			}
			var out, errOut bytes.Buffer
			r, err := interp.New(wireExec([]interp.RunnerOption{interp.Lang(syntax.LangBashPP), interp.Dir(dir)}, false, env, nil, &out, &errOut, false)...)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_ = r.Run(ctx, file)
			_, stat := os.Stat(filepath.Join(dir, "n"))
			if changed := stat == nil; changed != tc.changes {
				t.Errorf("changed = %v, want %v\nstdout %s\nstderr %s", changed, tc.changes, out.String(), errOut.String())
			}
			if !strings.Contains(out.String(), tc.want) {
				t.Errorf("want %q in stdout, got %q\n%s", tc.want, out.String(), errOut.String())
			}
		})
	}
}

// A dag target without an Effects line is not a verb without effects.
func TestDagTargetWithoutEffectsIsUndeclared(t *testing.T) {
	out, err := dagMethods(`{"status":"ok","result":{"tasks":[{"name":"w"},{"name":"r","effects":["read"]}]}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"effects":["undeclared"],"name":"w"`) || !strings.Contains(out, `"effects":["read"],"name":"r"`) {
		t.Fatalf("methods = %s", out)
	}
	limited, err := advice.ParseCap("read")
	if err != nil {
		t.Fatal(err)
	}
	if fenceEffectGate(context.Background(), "d.w", []string{effectsUndeclared}) != nil {
		t.Error("refused without a cap")
	}
	if fenceEffectGate(advice.WithCap(context.Background(), limited), "d.w", []string{effectsUndeclared}) == nil {
		t.Error("an undeclared target ran under a cap")
	}
}
