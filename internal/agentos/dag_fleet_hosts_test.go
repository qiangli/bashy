package agentos

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func extractDagTargetSection(t *testing.T, doc, target string) string {
	t.Helper()
	re := regexp.MustCompile(`(?m)^### ` + regexp.QuoteMeta(target) + `\n`)
	loc := re.FindStringIndex(doc)
	if loc == nil {
		t.Fatalf("dag.md has no `### %s` target", target)
	}
	rest := doc[loc[0]:]
	bodyAfterHeading := doc[loc[1]:]
	if next := regexp.MustCompile(`(?m)^### `).FindStringIndex(bodyAfterHeading); next != nil {
		rest = doc[loc[0] : loc[1]+next[0]]
	}
	return strings.TrimSpace(rest) + "\n"
}

func readRepoDagMd(t *testing.T) (string, string) {
	t.Helper()
	dagPath := filepath.Join("..", "..", "dag.md")
	data, err := os.ReadFile(dagPath)
	if err != nil {
		t.Fatal(err)
	}
	return dagPath, strings.ReplaceAll(string(data), "\r\n", "\n")
}

func TestDagMdFleetTargetsDescribeRolesAndHaveNoHostDefaults(t *testing.T) {
	dagPath, doc := readRepoDagMd(t)

	var out, errOut bytes.Buffer
	if code := runDagDispatch([]string{"--file", dagPath, "--list"}, &out, &errOut); code != 0 {
		t.Fatalf("dag --list exit = %d\nstdout=%s\nstderr=%s", code, out.String(), errOut.String())
	}
	listing := out.String()
	for _, target := range []string{
		"dag-fanout",
		"test-bash-chunks",
		"test-bash-fleet-check",
		"test-bash-fleet-prepare",
		"test-bash-chunks-fleet",
		"test-posix-shell",
		"release-dist", "release-publish", "release-qa", "release-promote",
	} {
		if !strings.Contains(listing, target) {
			t.Errorf("dag --list missing target %q:\n%s", target, listing)
		}
	}

	forbiddenPatterns := []struct {
		desc string
		re   *regexp.Regexp
	}{
		{desc: "release host default", re: regexp.MustCompile(`\$\{BASHY_(QA_(LINUX|MACOS|WINDOWS)|RELEASE_GATE_HOST):?-[^}]+\}`)},
		{desc: "Windows user home path", re: regexp.MustCompile(`(?i)[A-Z]:[/\\]Users[/\\]`)},
		{desc: "macOS user home path", re: regexp.MustCompile(`/Users/[A-Za-z0-9._-]+`)},
		{desc: "Unix user home path", re: regexp.MustCompile(`/home/[A-Za-z0-9._-]+`)},
		{desc: "$HOME checkout path default", re: regexp.MustCompile(`\$HOME/`)},
		{desc: "mDNS .local machine name", re: regexp.MustCompile(`[A-Za-z0-9_-]+\.local([^/A-Za-z0-9_-]|$)`)},
		{desc: "hardcoded multi-host default in HOSTS", re: regexp.MustCompile(`\$\{HOSTS:-local[ \t]+[^}]+\}`)},
	}
	// The build image's own unprivileged account, written into the image's
	// /etc/passwd by the roll (tools/bashy-build/Containerfile): the same on
	// every runner, not anyone's machine.
	allowed := map[string]bool{"/home/builder": true}
	// Apply the privacy guard to the executable parts of the release targets too.
	for _, name := range []string{"release-manager.sh", "release-dist-remote.sh", "release-qa-unix.sh", "release-qa-windows.ps1"} {
		body, err := os.ReadFile(filepath.Join("..", "..", "scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		doc += "\n" + string(body)
	}

	for _, pat := range forbiddenPatterns {
		for _, loc := range pat.re.FindAllString(doc, -1) {
			if !allowed[loc] {
				t.Errorf("dag.md contains %s (%q); public repo must use role names and unset variables", pat.desc, loc)
				break
			}
		}
	}

	for _, target := range []string{
		"test-bash-fleet-check",
		"test-bash-fleet-prepare",
		"test-bash-chunks-fleet",
	} {
		sec := extractDagTargetSection(t, doc, target)
		if !strings.Contains(sec, "BASHY_FLEET_HOSTS") {
			t.Errorf("target %s does not reference BASHY_FLEET_HOSTS:\n%s", target, sec)
		}
	}
}

func TestDagMdFleetTargetsFailWhenUnsetWithVariableAndForm(t *testing.T) {
	_, doc := readRepoDagMd(t)
	targets := []string{
		"test-bash-fleet-prepare",
		"test-bash-fleet-check",
		"test-bash-chunks-fleet",
	}
	allPrereqs := []string{
		"build",
		"test-bash-data",
		"test-bash-fleet-prepare",
		"test-bash-fleet-check",
		"test-bash-chunks-container",
	}

	for _, target := range targets {
		for _, tc := range []struct {
			name  string
			value string
			set   bool
		}{
			{name: "unset", set: false},
			{name: "whitespace", value: "   ", set: true},
		} {
			t.Run(target+"/"+tc.name, func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("DAG_CACHE_DIR", filepath.Join(dir, ".cache"))
				t.Setenv("HOSTS", "")
				if tc.set {
					t.Setenv("BASHY_FLEET_HOSTS", tc.value)
				} else {
					t.Setenv("BASHY_FLEET_HOSTS", "")
				}

				var sb strings.Builder
				sb.WriteString("## Tasks\n\n")
				for _, pre := range allPrereqs {
					if pre == target {
						continue
					}
					sb.WriteString("### " + pre + "\n```bash\n:\n```\n\n")
				}
				sb.WriteString(extractDagTargetSection(t, doc, target))

				tmpDag := filepath.Join(dir, "dag.md")
				if err := os.WriteFile(tmpDag, []byte(sb.String()), 0o644); err != nil {
					t.Fatal(err)
				}

				var out, errOut bytes.Buffer
				code := runDagDispatch([]string{"--no-journal", "--force", "--file", tmpDag, target}, &out, &errOut)
				combined := out.String() + errOut.String()
				if code == 0 {
					t.Fatalf("%s (%s) succeeded unexpectedly; output:\n%s", target, tc.name, combined)
				}
				for _, want := range []string{
					"BASHY_FLEET_HOSTS",
					"=/path/to/bashy",
				} {
					if !strings.Contains(combined, want) {
						t.Errorf("%s (%s) error message missing %q:\n%s", target, tc.name, want, combined)
					}
				}
			})
		}
	}
}

func TestDagMdFleetTargetsRunConfiguredRoleHosts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell stub scripts for ssh and bashy require a Unix-like test host")
	}
	_, doc := readRepoDagMd(t)
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	logFile := filepath.Join(dir, "calls.log")

	fakeSSH := filepath.Join(binDir, "ssh")
	sshScript := "#!/bin/sh\n" +
		"first_line=$(printf '%s' \"$2\" | head -n 1)\n" +
		"printf 'SSH %s %s\\n' \"$1\" \"$first_line\" >>'" + logFile + "'\n"
	if err := os.WriteFile(fakeSSH, []byte(sshScript), 0o755); err != nil {
		t.Fatal(err)
	}

	fakeBashy := filepath.Join(binDir, "bashy")
	bashyScript := "#!/bin/sh\n" +
		"case \"$1\" in\n" +
		"  pwd) pwd ;;\n" +
		"  -c) sh -c \"$2\" ;;\n" +
		"  dag)\n" +
		"    shift\n" +
		"    printf 'DAG %s HOSTS=%s REPO=%s\\n' \"$*\" \"${HOSTS:-}\" \"${BASH53_TESTDATA_REPO:-}\" >>'" + logFile + "'\n" +
		"    ;;\n" +
		"esac\n"
	if err := os.WriteFile(fakeBashy, []byte(bashyScript), 0o755); err != nil {
		t.Fatal(err)
	}

	if len(os.Args) > 0 {
		origArg0 := os.Args[0]
		os.Args[0] = fakeBashy
		t.Cleanup(func() { os.Args[0] = origArg0 })
	}

	var sb strings.Builder
	sb.WriteString("## Tasks\n\n")
	sb.WriteString("### build\n```bash\n:\n```\n\n")
	sb.WriteString("### test-bash-data\n```bash\n:\n```\n\n")
	sb.WriteString(extractDagTargetSection(t, doc, "test-bash-fleet-prepare"))
	sb.WriteString("\n")
	sb.WriteString(extractDagTargetSection(t, doc, "test-bash-fleet-check"))
	sb.WriteString("\n")
	sb.WriteString(extractDagTargetSection(t, doc, "test-bash-chunks-fleet"))

	tmpDag := filepath.Join(dir, "dag.md")
	if err := os.WriteFile(tmpDag, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	fleet := "local linux-host=/srv/bashy windows-host=C:/work/bashy"
	t.Setenv("DAG_CACHE_DIR", filepath.Join(dir, ".cache"))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOSTS", "")
	t.Setenv("BASHY_FLEET_HOSTS", fleet)
	t.Setenv("FLEET_REF", "v0.4.1")

	var out, errOut bytes.Buffer
	if code := runDagDispatch([]string{"--no-journal", "--force", "--file", tmpDag, "test-bash-chunks-fleet"}, &out, &errOut); code != 0 {
		t.Fatalf("test-bash-chunks-fleet exit = %d\nstdout:\n%s\nstderr:\n%s", code, out.String(), errOut.String())
	}

	callsBytes, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	calls := string(callsBytes)
	for _, want := range []string{
		"DAG build VERSION=v0.4.1",
		"SSH linux-host cd '/srv/bashy'",
		"SSH windows-host cd 'C:/work/bashy'",
		"DAG test-bash-chunks-container HOSTS=" + fleet,
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("missing expected call %q in log:\n%s", want, calls)
		}
	}
}
