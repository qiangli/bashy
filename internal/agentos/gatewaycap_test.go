// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/policy/advice"
)

// denyDestroyCap allows every atlas effect except destroy: the gateway
// cap of the S2 acceptance tests.
const denyDestroyCap = "cred,exec,net,persist,priv,pure,read,remote,send,spend,write"

func TestGatewayCapFromEnv(t *testing.T) {
	g, present, err := GatewayCapFromEnv([]string{"PATH=/bin", EnvGatewayCap + "=read,net", EnvGatewayCaller + "=dhnt:agent/dots"})
	if err != nil || !present {
		t.Fatalf("GatewayCapFromEnv = %v, %v, %v", g, present, err)
	}
	if got := g.Cap.String(); got != "net,read" {
		t.Fatalf("cap = %q, want net,read", got)
	}
	if g.Caller != "dhnt:agent/dots" {
		t.Fatalf("caller = %q", g.Caller)
	}
	if env := g.Env(); !slices.Contains(env, EnvGatewayCap+"=net,read") || !slices.Contains(env, EnvGatewayCaller+"=dhnt:agent/dots") {
		t.Fatalf("Env() = %v", env)
	}

	if _, present, err := GatewayCapFromEnv([]string{"PATH=/bin"}); present || err != nil {
		t.Fatalf("unset: present=%v err=%v", present, err)
	}
	if _, present, err := GatewayCapFromEnv([]string{EnvGatewayCap + "=bogus"}); !present || err == nil {
		t.Fatalf("malformed: present=%v err=%v, want a refusal error", present, err)
	}
	if _, _, err := GatewayCapFromEnv([]string{EnvGatewayCap + "="}); err == nil {
		t.Fatal("empty cap value must be malformed, never no cap")
	}
	// Narrow only: a second, wider occurrence can never widen the first.
	g, _, err = GatewayCapFromEnv([]string{EnvGatewayCap + "=read", EnvGatewayCap + "=read,write,destroy"})
	if err != nil {
		t.Fatal(err)
	}
	if got := g.Cap.String(); got != "read" {
		t.Fatalf("repeated cap = %q, want the intersection read", got)
	}
}

func TestGatewayCommandEffects(t *testing.T) {
	destroy := []string{atlas.EffDestroy}
	cases := []struct {
		argv []string
		want []string // nil means unclassified (a cap denies it as unknown)
	}{
		{[]string{"rm", "X"}, destroy},
		{[]string{"xargs", "rm"}, destroy},
		{[]string{"xargs", "-n", "1", "rm", "X"}, destroy},
		{[]string{"xargs"}, declaredEffects("echo")},
		{[]string{"find", ".", "-delete"}, destroy},
		{[]string{"find", ".", "-exec", "rm", "{}", ";"}, destroy},
		{[]string{"find", ".", "-name", "X"}, declaredEffects("find")},
		{[]string{"timeout", "5", "rm", "X"}, destroy},
		{[]string{"timeout", "-k", "5", "5", "rm", "X"}, destroy},
		{[]string{"nice", "rm", "X"}, destroy},
		{[]string{"nice", "-n", "5", "rm", "X"}, destroy},
		{[]string{"env", "rm", "X"}, destroy},
		{[]string{"env", "A=1", "rm", "X"}, destroy},
		{[]string{"env", "-i", "rm", "X"}, destroy},
		{[]string{"env", "-S", "rm X"}, destroy},
		{[]string{"sh", "-c", "rm X"}, destroy},
		{[]string{"bashy", "-c", "rm X"}, destroy},
		{[]string{"bashy", "rm", "X"}, destroy},
		{[]string{"env"}, declaredEffects("env")},
		{[]string{"no-such-command-xyz"}, nil},
	}
	for _, tc := range cases {
		if got := GatewayCommandEffects(tc.argv); !slices.Equal(got, tc.want) {
			t.Errorf("GatewayCommandEffects(%q) = %v, want %v", tc.argv, got, tc.want)
		}
	}
}

func TestGatewaySprintStartInstructionEffects(t *testing.T) {
	for _, argv := range [][]string{
		{"bashy", "sprint", "start", "5", "--owner", "X", "--instruction", "go"},
		{"bashy", "sprint", "start", "5", "--owner", "X", "--instruction=go"},
	} {
		got := GatewayCommandEffects(argv)
		for _, effect := range []string{atlas.EffExec, atlas.EffSpend} {
			if !slices.Contains(got, effect) {
				t.Errorf("GatewayCommandEffects(%q) = %v, missing %s", argv, got, effect)
			}
		}
	}
}

func TestGatewaySprintOtherEffectsUnchanged(t *testing.T) {
	for _, argv := range [][]string{
		{"sprint", "start", "5", "--owner", "X"},
		{"sprint", "take", "5", "--owner", "X"},
	} {
		entry, ok := gatewayEntry("sprint")
		if !ok {
			t.Fatal("sprint missing from gateway atlas")
		}
		want := atlas.NarrowEffects(argv, entry.Effects)
		if got := GatewayCommandEffects(argv); !slices.Equal(got, want) {
			t.Errorf("GatewayCommandEffects(%q) = %v, want %v", argv, got, want)
		}
	}
}

func TestGatewaySprintStartInstructionCapRefusal(t *testing.T) {
	status, out := runGatewayScript(t, "sprint start 5 --owner X --instruction go", "net,pure,read,write")
	if status != capDeniedStatus || !strings.Contains(out, "sprint") ||
		!strings.Contains(out, "run_tool with name \"sprint\" and the same arguments") {
		t.Fatalf("sprint start instruction: exit %d, output %q", status, out)
	}
}

func TestGatewaySprintStartInstructionLaunchers(t *testing.T) {
	for name, script := range map[string]string{
		"env":      "env sprint start 5 --owner X --instruction go",
		"bashy -c": "bashy -c 'sprint start 5 --owner X --instruction go'",
	} {
		t.Run(name, func(t *testing.T) {
			status, out := runGatewayScript(t, script, "net,pure,read,write")
			if status != capDeniedStatus || !strings.Contains(out, "sprint") ||
				!strings.Contains(out, "run_tool with name \"sprint\" and the same arguments") {
				t.Fatalf("%s: exit %d, output %q", script, status, out)
			}
		})
	}
}

func TestGatewayScriptEffects(t *testing.T) {
	if got := GatewayScriptEffects("echo hi; rm X"); !slices.Contains(got, atlas.EffDestroy) {
		t.Fatalf("script effects = %v, want destroy among them", got)
	}
	// Builtins alone govern nothing: tampering is the read-only
	// environment's refusal, and later commands stay classified.
	if got := GatewayScriptEffects("unset BASHY_GATEWAY_CAP; export BASHY_GATEWAY_CAP=read"); slices.Contains(got, atlas.EffDestroy) {
		t.Fatalf("builtin-only script effects = %v", got)
	}
	if got := GatewayScriptEffects("no-such-command-xyz --flag"); got != nil {
		t.Fatalf("unclassified script = %v, want nil (denied as unknown)", got)
	}
	if _, _, _, denied := GatewayScriptOffender("echo ok", mustCap(t, denyDestroyCap)); denied {
		t.Fatal("a benign script must not be refused")
	}
	argv, _, over, denied := GatewayScriptOffender("echo ok; xargs rm", mustCap(t, denyDestroyCap))
	if !denied || len(argv) == 0 || argv[0] != "rm" || !slices.Contains(over, atlas.EffDestroy) {
		t.Fatalf("offender = %v over %v denied %v, want rm/destroy", argv, over, denied)
	}
}

func mustCap(t *testing.T, spec string) advice.Cap {
	t.Helper()
	c, err := advice.ParseCap(spec)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// runGatewayScript runs script through wireExec with the cap carried only
// in the environment (the S2 carriage) and returns its exit status text.
func runGatewayScript(t *testing.T, script string, envCap string) (int, string) {
	t.Helper()
	env := map[string]string{}
	if envCap != "" {
		env[EnvGatewayCap] = envCap
		env[EnvGatewayCaller] = "gateway:test"
	}
	err, out := runWithGuard(t, script, env, "")
	status := 0
	if err != nil {
		s, ok := exitStatusOf(err)
		if !ok {
			t.Fatalf("run %q: %v (output %q)", script, err, out.String())
		}
		status = s
	}
	return status, out.String()
}

func TestGatewayCapRefusesChildLaunchers(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "X")
	scripts := map[string]string{
		"plain rm":     "rm " + target,
		"xargs rm":     "echo " + target + " | xargs rm",
		"find -delete": "find " + dir + " -delete",
		"find -exec":   "find " + dir + " -exec rm {} +",
		"timeout rm":   "timeout 5 rm " + target,
		"sh -c rm":     "sh -c 'rm " + target + "'",
		"bashy -c rm":  "bashy -c 'rm " + target + "'",
		"env rm":       "env rm " + target,
		"nice rm":      "nice rm " + target,
	}
	for name, script := range scripts {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(target, []byte("keep\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			status, out := runGatewayScript(t, script, denyDestroyCap)
			if status != capDeniedStatus {
				t.Fatalf("%s: exit %d, want %d; output %q", name, status, capDeniedStatus, out)
			}
			if _, err := os.Stat(target); err != nil {
				t.Fatalf("%s: the file did not survive: %v", name, err)
			}
			if !strings.Contains(out, "refused by the gateway cap") || !strings.Contains(out, "run_tool") {
				t.Fatalf("%s: refusal must name the cause and the fix, got %q", name, out)
			}
		})
	}
}

func TestGatewayCapAllowsBenignAndKeepsVariable(t *testing.T) {
	status, out := runGatewayScript(t, "echo hello", denyDestroyCap)
	if status != 0 || !strings.Contains(out, "hello") {
		t.Fatalf("echo under cap: exit %d out %q", status, out)
	}
	// The cap variable is read-only inside a capped shell: unset and
	// export of a different value are refused, the value survives.
	status, out = runGatewayScript(t, "unset "+EnvGatewayCap+"; echo \"cap=[$"+EnvGatewayCap+"]\"", denyDestroyCap)
	if !strings.Contains(out, "cap=["+mustCap(t, denyDestroyCap).String()+"]") {
		t.Fatalf("unset moved the cap: exit %d out %q", status, out)
	}
	status, out = runGatewayScript(t, "export "+EnvGatewayCap+"=read; echo \"cap=[$"+EnvGatewayCap+"]\"", denyDestroyCap)
	if !strings.Contains(out, "cap=["+mustCap(t, denyDestroyCap).String()+"]") {
		t.Fatalf("export moved the cap: exit %d out %q", status, out)
	}
	// A child started with a wider value still runs under the parent's cap.
	dir := t.TempDir()
	target := filepath.Join(dir, "X")
	if err := os.WriteFile(target, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wide := "cred,destroy,exec,net,persist,priv,pure,read,remote,send,spend,write"
	status, _ = runGatewayScript(t, "env "+EnvGatewayCap+"="+wide+" bashy -c 'rm "+target+"'", denyDestroyCap)
	if status != capDeniedStatus {
		t.Fatalf("crafted wider child: exit %d, want %d", status, capDeniedStatus)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("crafted wider child removed the file: %v", err)
	}
}

func TestGatewayCapNarrowsContextCap(t *testing.T) {
	// A wider environment cap cannot widen a narrower context cap, and
	// the reverse: the effective cap is the intersection.
	dir := t.TempDir()
	target := filepath.Join(dir, "X")
	if err := os.WriteFile(target, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wide := "cred,destroy,exec,net,persist,priv,pure,read,remote,send,spend,write"
	err, _ := runWithGuard(t, "rm "+target, map[string]string{EnvGatewayCap: wide}, "read")
	if err == nil {
		t.Fatal("rm under a read context cap ran despite a wide env cap")
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("the file did not survive: %v", err)
	}
}

func TestNoGatewayCapUnchanged(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "X")
	if err := os.WriteFile(target, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	status, _ := runGatewayScript(t, "rm "+target, "")
	if status != 0 {
		t.Fatalf("uncapped rm: exit %d", status)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("uncapped rm left the file: %v", err)
	}
}

func TestCheckGatewayProcessStart(t *testing.T) {
	var errBuf bytes.Buffer
	if code, handled := CheckGatewayProcessStart("/usr/local/bin/bashy", []string{"-c", "echo hi"}, &errBuf); handled {
		t.Fatalf("no cap set: handled with %d", code)
	}
	t.Setenv(EnvGatewayCap, denyDestroyCap)
	t.Setenv(EnvGatewayCaller, "gateway:test")
	cases := []struct {
		name    string
		argv0   string
		args    []string
		handled bool
	}{
		{"bashy -c rm", "/usr/local/bin/bashy", []string{"-c", "rm X"}, true},
		{"bashy -c echo", "/usr/local/bin/bashy", []string{"-c", "echo hi"}, false},
		{"bashy verb destroy", "/usr/local/bin/bashy", []string{"rm", "X"}, true},
		{"multicall rm", "/usr/local/bin/rm", []string{"X"}, true},
		{"multicall echo", "/usr/local/bin/echo", []string{"hi"}, false},
		{"sh -c rm", "/bin/sh", []string{"-c", "rm X"}, true},
		{"sh -c echo", "/bin/sh", []string{"-c", "echo hi"}, false},
		{"bare bashy", "/usr/local/bin/bashy", nil, false},
	}
	for _, tc := range cases {
		errBuf.Reset()
		code, handled := CheckGatewayProcessStart(tc.argv0, tc.args, &errBuf)
		if handled != tc.handled {
			t.Errorf("%s: handled=%v, want %v (code %d, stderr %q)", tc.name, handled, tc.handled, code, errBuf.String())
			continue
		}
		if handled && code != capDeniedStatus {
			t.Errorf("%s: code=%d, want %d", tc.name, code, capDeniedStatus)
		}
		if handled && !strings.Contains(errBuf.String(), "run_tool") {
			t.Errorf("%s: refusal must name the fix, got %q", tc.name, errBuf.String())
		}
	}
}

func TestCheckGatewayProcessStartMalformed(t *testing.T) {
	t.Setenv(EnvGatewayCap, "bogus")
	var errBuf bytes.Buffer
	code, handled := CheckGatewayProcessStart("/usr/local/bin/bashy", []string{"-c", "echo hi"}, &errBuf)
	if !handled || code != capDeniedStatus {
		t.Fatalf("malformed cap: code=%d handled=%v, want a %d refusal", code, handled, capDeniedStatus)
	}
	if !strings.Contains(errBuf.String(), EnvGatewayCap) {
		t.Fatalf("malformed refusal must name the variable, got %q", errBuf.String())
	}
}

// A Bash# file starts under the cap (its fences are not shell commands); its
// commands are checked as they run. A plain sh file is still pre-scanned.
func TestCheckGatewayProcessStartBashSharpFile(t *testing.T) {
	dir := t.TempDir()
	bsh := filepath.Join(dir, "app.bsh")
	if err := os.WriteFile(bsh, []byte("#!/usr/bin/env -S bashy --bashsharp\n~~~skill as guide\n---\nname: app\n---\n~~~\necho hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvGatewayCap, "pure,read")
	var stderr strings.Builder
	if code, handled := CheckGatewayProcessStart("bashy", []string{"--bashsharp", bsh}, &stderr); handled {
		t.Fatalf("Bash# file refused at start: %d %q", code, stderr.String())
	}
	sh := filepath.Join(dir, "x.sh")
	if err := os.WriteFile(sh, []byte("rm "+filepath.Join(dir, "victim")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, handled := CheckGatewayProcessStart("bashy", []string{sh}, &stderr); !handled {
		t.Fatal("a plain sh file that removes a file must be refused at start")
	}
}

// The skill fence's discovery listing reads; running a skill does not.
func TestGatewaySkillsListIsRead(t *testing.T) {
	if got := GatewayCommandEffects([]string{"bashy", "skills", "run", "skill", "--list", "--json"}); !slices.Equal(got, []string{"read"}) {
		t.Fatalf("skills run skill --list = %v", got)
	}
	if got := GatewayCommandEffects([]string{"skills", "run", "deploy"}); slices.Equal(got, []string{"read"}) {
		t.Fatalf("skills run deploy must keep its run effects, got %v", got)
	}
}
