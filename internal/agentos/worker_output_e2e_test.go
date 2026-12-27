//go:build e2e && !windows

package agentos

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWorkerTranscriptMasksPipedOutput(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".config", "bashy"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".config", "bashy", "secrets.map"), []byte("FIXTURE_PRIVATE=@private\n"), 0600); err != nil {
		t.Fatal(err)
	}
	fixtures := []string{
		"GITHUB_TOKEN=ghp_abcdefghijklmnopqrstuvwxyz0123456789",
		"OPENAI_API_KEY=sk-proj-abcdefghijklmnopqrstuvwxyz0123456789",
		"FIXTURE_PRIVATE=fixture-secret-from-map",
		"BASHY_FLEET_TOKEN=fixture-only-fleet-credential",
	}
	file := filepath.Join(home, "fixture")
	if err := os.WriteFile(file, []byte(strings.Join(fixtures, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, script := range []string{"/usr/bin/env", `cat "$HOME/fixture"`} {
		t.Run(script, func(t *testing.T) {
			cmd := exec.Command(bashyBinary(t), "-c", script)
			cmd.Env = append([]string{"PATH=/usr/bin:/bin", "HOME=" + home, "BASHY_HOME=" + filepath.Join(home, ".bashy"), "CLAUDECODE=1", "BASHY_ADAPTER_CACHE=" + t.TempDir()}, fixtures...)
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			for _, fixture := range fixtures {
				name, value, _ := strings.Cut(fixture, "=")
				if bytes.Contains(out, []byte(value)) || !bytes.Contains(out, []byte(name+"=")) {
					t.Errorf("transcript did not preserve the name and mask the value of %s", name)
				}
			}
		})
	}
}

func TestBashyPreservesAdapterControls(t *testing.T) {
	bin := bashyBinary(t)
	home := t.TempDir()
	cmd := exec.Command(bin, "-c", `echo "$BASHY_SELF $BASHY_ADAPTER_INPROC"`)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "BASHY_SELF=/fake/self", "BASHY_ADAPTER_INPROC=1", "BASHY_ADAPTER_CACHE=" + t.TempDir()}
	out, err := cmd.Output()
	if err != nil || string(out) != "/fake/self 1\n" {
		t.Fatalf("shell lost adapter controls (exit error %v)", err)
	}

	// Detach from any agent driving the test, so sprint sees an owner shell.
	// With an empty adapter root, only the in-process parser can reject list.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	result := filepath.Join(home, "sprint-status")
	cmd = exec.CommandContext(ctx, "/bin/sh", "-c", `
		(
			while kill -0 "$$" 2>/dev/null; do sleep 0.01; done
			"$1" sprint list
			echo "$?" > "$2"
		) &
	`, "sprint-test", bin, result)
	cmd.Dir = home
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "BASHY_ADAPTERS_ROOT=" + t.TempDir(), "BASHY_ADAPTER_CACHE=" + t.TempDir(), "BASHY_ADAPTER_INPROC=1"}
	cmd.WaitDelay = time.Second
	out, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("launch sprint list: %v (%s)", err, out)
	}
	status, err := os.ReadFile(result)
	if err != nil || string(status) != "2\n" || !bytes.Contains(out, []byte(`sprint: unknown command "list" for "sprint"`)) {
		t.Fatalf("sprint list did not reach the in-process parser (status %q, %v, output %q)", status, err, out)
	}
}

func TestE2EOutputRedactsOpaqueCredentialFromExternalProgram(t *testing.T) {
	home := t.TempDir()
	const fake = "fixture-opaque-fleet-credential"
	env := isolatedOutputEnv(home, "BASHY_AGENTIC=1", "HOME="+home, "BASHY_FLEET_TOKEN="+fake)
	out, errOut, code := runOutputBinary(t, bashyBinary(t), env, "-c", `
		/usr/bin/printenv BASHY_FLEET_TOKEN > "$HOME/credential-data"
		[[ "$(/bin/cat "$HOME/credential-data")" == "$BASHY_FLEET_TOKEN" ]] || exit 8
		/usr/bin/printenv BASHY_FLEET_TOKEN | /usr/bin/cmp - "$HOME/credential-data" || exit 9
		/usr/bin/printenv BASHY_FLEET_TOKEN
		/usr/bin/printenv BASHY_FLEET_TOKEN >&2
	`)
	if code != 0 || bytes.Contains(out, []byte(fake)) || bytes.Contains(errOut, []byte(fake)) ||
		!bytes.Contains(out, []byte("redacted")) || !bytes.Contains(errOut, []byte("redacted")) {
		t.Fatalf("external transcript masking failed (exit %d)", code)
	}
}

func TestE2EWorkerCredentialOutputIsByteExact(t *testing.T) {
	bin := bashyBinary(t)
	const fixture = "fixture-only-owner-token"
	env := isolatedOutputEnv(t.TempDir(), "HOME="+t.TempDir(), "BASHY_FLEET_TOKEN="+fixture)
	for _, mode := range []string{"raw", "off"} {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.Command(bin, "-c", "printenv BASHY_FLEET_TOKEN")
			cmd.Env = append(slices.Clone(env), "BASHY_OUTPUT_REDUCE="+mode)
			if mode == "raw" {
				cmd.Env = append(cmd.Env, "BASHY_AGENTIC=1")
			}
			out, err := cmd.Output()
			if err != nil || string(out) != fixture+"\n" {
				t.Fatal("parent did not read the exact bytes from the pipe")
			}
			file, err := os.Create(filepath.Join(t.TempDir(), "redirected"))
			if err != nil {
				t.Fatal(err)
			}
			cmd = exec.Command(bin, "-c", "printenv BASHY_FLEET_TOKEN")
			cmd.Env = append(slices.Clone(env), "BASHY_OUTPUT_REDUCE="+mode)
			if mode == "raw" {
				cmd.Env = append(cmd.Env, "BASHY_AGENTIC=1")
			}
			cmd.Stdout = file
			if err := errors.Join(cmd.Run(), file.Close()); err != nil {
				t.Fatal(err)
			}
			out, err = os.ReadFile(file.Name())
			if err != nil || string(out) != fixture+"\n" {
				t.Fatal("redirection did not preserve the exact bytes")
			}
		})
	}
}
