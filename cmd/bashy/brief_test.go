//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

func localBrief(t *testing.T) {
	t.Setenv("USER", "alice")
	t.Setenv("BASHY_AGENT", "owner")
	t.Setenv("BASHY_PRINCIPAL", "alice")
}

func TestBareBrief(t *testing.T) {
	localBrief(t)
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv(asBashyMainEnv, "1")
	t.Setenv(fixtureShellEnv, "1")
	run := func(in *os.File, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], args...)
		if in != nil {
			cmd.Stdin = in
		}
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%v: %v, %q", args, err, out)
		}
		return string(out)
	}
	if out := run(nil); !strings.Contains(out, "bashy brief") || !strings.Contains(out, "bashy -i") || !strings.Contains(out, "bashy skill show bashy") {
		t.Errorf("first look %q", out)
	}
	dir := filepath.Join(home, "apps", "today", "cache")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "brief.json"), []byte(`["Work — review\u001b[31m changes"]`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"", "echo intact\n"} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		go func() { time.Sleep(100 * time.Millisecond); w.WriteString(body); w.Close() }()
		out := run(r)
		r.Close()
		if body == "" && (!strings.Contains(out, "review") || strings.Contains(out, "\x1b")) || body != "" && out != "intact\n" {
			t.Errorf("pipe %q: %q", body, out)
		}
	}
	if out := run(nil, "-c", "echo explicit"); out != "explicit\n" {
		t.Errorf("-c: %q", out)
	}
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	if out := run(slave); !strings.Contains(out, "review") {
		t.Errorf("tty %q", out)
	}
}

func TestBriefScope(t *testing.T) {
	localBrief(t)
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	dir := filepath.Join(home, "apps", "today", "cache")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "brief.json"), []byte(`["personal"]`), 0600); err != nil {
		t.Fatal(err)
	}
	render := func() string { var out strings.Builder; printBrief(&out); return out.String() }
	if out := render(); !strings.Contains(out, "personal") || !strings.Contains(out, "from ") || !strings.Contains(out, "bashy brief") {
		t.Errorf("saved look %q", out)
	}
	t.Run("owner agent", func(t *testing.T) {
		t.Setenv("BASHY_AGENT", "pool-worker")
		for _, principal := range []string{"", "alice", "dhnt:agent/worker"} {
			t.Setenv("BASHY_PRINCIPAL", principal)
			if out := render(); !strings.Contains(out, "personal") {
				t.Errorf("agent %q output %q", principal, out)
			}
		}
	})
	for _, tc := range []struct{ key, value string }{
		{"BASHY_GATEWAY_CAP", "pure"},
		{"BASHY_APP_BOUNDARY", "today"},
		{"BASHY_GATEWAY_CALLER", "peer:alice"},
		{"BASHY_HOSTED", "1"},
		{"BASHY_PRINCIPAL", "mallory"},
		{"BASHY_PRINCIPAL", "dhnt:agent/worker"},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			if out := render(); strings.Count(out, "\n") != 3 || !strings.Contains(out, "Run bashy brief for the page.") || !strings.Contains(out, "bashy -i") || !strings.Contains(out, "bashy skill show bashy") {
				t.Errorf("restricted output %q", out)
			}
		})
	}
	for _, path := range []string{filepath.Join(dir, "brief.json"), dir} {
		if err := os.Chmod(path, 0755); err != nil {
			t.Fatal(err)
		}
		if out := render(); strings.Contains(out, "personal") || !strings.Contains(out, "chmod") || strings.Count(out, "\n") != 3 {
			t.Errorf("open %s: %q", path, out)
		}
		if err := os.Chmod(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBriefPOSIX(t *testing.T) {
	for key, value := range map[string]string{"POSIXLY_CORRECT": "", "POSIX_PEDANTIC": "1", "SHELLOPTS": "errexit:posix"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			if wantsBrief([]string{"bashy"}, nil) {
				t.Error("POSIX shell intercepted")
			}
		})
	}
}

func TestBriefRoutes(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, args := range [][]string{{"bash"}, {"sh"}, {"-bashy"}, {"/bin/-bashy"}, {"bashy", "-c", "true"}, {"bashy", "-l"}, {"bashy", "-i"}, {"bashy", "script.sh"}} {
		if wantsBrief(args, f) {
			t.Errorf("unexpected brief for %q", args)
		}
	}
	if !wantsBrief([]string{"bashy"}, f) {
		t.Error("empty file missed")
	}
	if _, err := f.WriteAt([]byte("echo hello"), 0); err != nil {
		t.Fatal(err)
	}
	if wantsBrief([]string{"bashy"}, f) {
		t.Error("redirected file intercepted")
	}
}

// Use a recording stand-in for the existing registration. A person or
// assistant using the former page name must reach the same runner.
func TestBriefCommands(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BASHY_HOME", home)
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), os.Args[0], args...)
		cmd.Env = append(fixtureEnv(), asBashyMainEnv+"=1", "BASHY_OFFLINE=1", "BASHY_COMMANDS_DIR="+filepath.Join(home, "commands"))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("%q: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("commands", "add", "today", "--set", "exec.0=/bin/echo", "--set", "exec.1=page")
	if got := run("help", "brief"); !strings.HasPrefix(got, "bashy brief ") {
		t.Errorf("help for Brief: %q", got)
	}
	for _, name := range []string{"today", "brief", "Today"} {
		if got := run(name, "--topic", "fruit", "--json"); got != "page --topic fruit --json" {
			t.Errorf("%s reached %q", name, got)
		}
	}
}

func TestBriefNamePrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_COMMANDS_DIR", filepath.Join(home, "commands"))
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), os.Args[0], args...)
		cmd.Dir = home
		cmd.Env = append(os.Environ(), asBashyMainEnv+"=1", "BASHY_OFFLINE=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("commands", "add", "today", "--set", "exec.0=/bin/echo", "--set", "exec.1=page")
	for _, name := range []string{"brief", "Today"} {
		if err := os.WriteFile(filepath.Join(home, name), []byte("echo script\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if got := run(name); got != "script" {
			t.Errorf("%s script: %q", name, got)
		}
		os.Remove(filepath.Join(home, name))
	}
	run("commands", "add", "brief", "--set", "exec.0=/bin/echo", "--set", "exec.1=personal")
	if got := run("brief"); got != "personal" {
		t.Errorf("registered: %q", got)
	}
	if got := run("today"); got != "page" {
		t.Errorf("today: %q", got)
	}
}
