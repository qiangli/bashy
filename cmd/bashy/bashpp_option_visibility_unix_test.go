//go:build unix

package main

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func runOptionVisibilityCLI(t *testing.T, binary, selector, envSelector, script string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	args := []string{"--noprofile", "--norc"}
	if selector != "" {
		args = append(args, selector)
	}
	args = append(args, "-c", script)
	cmd := exec.CommandContext(ctx, binary, args...)
	dir := t.TempDir()
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "TMPDIR=" + dir, "LC_ALL=C"}
	if envSelector != "" {
		cmd.Env = append(cmd.Env, "BASHY_BASHPP="+envSelector)
	}
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("CLI option visibility command timed out: %v", ctx.Err())
	}
	return string(out), err
}

func TestCLIBashyExplicitBashPPOptionRemainsDiscoverable(t *testing.T) {
	binary := builtBashyBin(t)
	for _, script := range []string{"set -o", "set +o", "shopt -o", "shopt -po", "compgen -A setopt"} {
		t.Run(script, func(t *testing.T) {
			got, err := runOptionVisibilityCLI(t, binary, "--bashpp", "", script)
			if err != nil || !strings.Contains(got, "bashpp") {
				t.Fatalf("Bashy explicit selector lost discovery: output=%q err=%v", got, err)
			}
			got, err = runOptionVisibilityCLI(t, binary, "--no-bashpp", "1", script)
			if err != nil || strings.Contains(got, "bashpp") {
				t.Fatalf("Bashy disabled selector remained listed: output=%q err=%v", got, err)
			}
		})
	}
	got, err := runOptionVisibilityCLI(t, binary, "--bashpp", "", "type Sprint119BashyProof int\nprintf '%s\\n' typed-mode-active\n")
	if err != nil || got != "typed-mode-active\n" {
		t.Fatalf("Bashy discovery changed grammar activation: output=%q err=%v", got, err)
	}
}
