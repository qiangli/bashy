package agentos

import (
	"context"
	"strings"
	"testing"
	"time"
)

// The gateway's git-read helpers decide before the engine runs and shape
// what comes back. These tests hold that line: a caller GIT_* message with
// the next step, a refusal that names the harm, and output that is bounded,
// control-free and said aloud when cut.

func TestGatewayGitEnvRefusal(t *testing.T) {
	if got := gatewayGitEnvRefusal(map[string]string{"PATH": "/usr/bin"}); got != "" {
		t.Errorf("plain env refused: %q", got)
	}
	for _, key := range []string{"GIT_DIR", "git_dir", "GIT_CONFIG_COUNT", "GIT_EXTERNAL_DIFF", "GIT_PAGER"} {
		got := gatewayGitEnvRefusal(map[string]string{key: "x"})
		if got == "" || !strings.Contains(got, key) || !strings.Contains(got, "at the machine") {
			t.Errorf("%s: got %q", key, got)
		}
	}
}

func TestGatewayGitReadRefusal(t *testing.T) {
	if got := gatewayGitReadRefusal([]string{"git", "status", "--porcelain"}); got != "" {
		t.Errorf("plain status refused: %q", got)
	}
	cases := map[string][]string{
		"ext-diff":    {"git", "diff", "--ext-diff"},
		"output":      {"git", "diff", "--output=/tmp/x"},
		"no-index":    {"git", "diff", "--no-index", "/etc/passwd"},
		"config-flag": {"git", "diff", "--config-env=K"},
		"at-file":     {"git", "show", "@file"},
	}
	for name, argv := range cases {
		got := gatewayGitReadRefusal(argv)
		if got == "" || !strings.Contains(got, "at the machine") {
			t.Errorf("%s %v: want refusal with next step, got %q", name, argv, got)
		}
	}
	// A global flag before the subcommand, or a non-reading subcommand,
	// is never lowered; the gate's generic never-group message names the
	// next step (gatewayGitReadRefusal stays silent by design).
	for _, argv := range [][]string{
		{"git", "-c", "core.fsmonitor=touch /tmp/x", "status"},
		{"git", "push"},
	} {
		if got := gatewayGitReadRefusal(argv); got != "" {
			t.Errorf("%v: unexpected gate message %q", argv, got)
		}
	}
}

func TestGatewayGitReadOutputBounds(t *testing.T) {
	in := strings.Repeat("a", gitReadOutputLimit+100) + "\n\x1b[31mred\n"
	out, _ := gatewayGitReadOutput(in, "")
	if len(out) > gitReadOutputLimit+140 {
		t.Errorf("output not bounded: %d bytes", len(out))
	}
	if !strings.Contains(out, "[cut:") || !strings.Contains(out, "Run git at the machine") {
		t.Errorf("cut not said aloud: %q", out[len(out)-140:])
	}
	if strings.Contains(out, "\x1b") {
		t.Error("control character kept")
	}
}

func TestServeGitReadTimeout(t *testing.T) {
	root := t.TempDir()
	ctx := context.WithValue(context.Background(), gatewayGitConfineKey{}, root)
	runCtx, cancel := gatewayGitReadContext(ctx, gatewayGitConfineRoot(ctx))
	defer cancel()
	if got := gatewayGitConfineRoot(runCtx); got != root {
		t.Errorf("confine root lost: %q", got)
	}
	deadline, ok := runCtx.Deadline()
	if !ok {
		t.Fatal("no deadline on git read context")
	}
	if until := time.Until(deadline); until <= 0 || until > gitReadTimeLimit+time.Second {
		t.Errorf("deadline in %v, want within %v", until, gitReadTimeLimit)
	}
}

// A GIT_* variable ambient in the service's own environment must not reach
// the git child; gatewayChildEnv drops every GIT_* from os.Environ().
func TestGatewayGitChildHostEnvStripped(t *testing.T) {
	t.Setenv("GIT_DIR", "/tmp/outside")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_EXTERNAL_DIFF", "/tmp/marker")
	for _, kv := range gatewayChildEnv(nil) {
		k, _, _ := strings.Cut(kv, "=")
		if len(k) > 4 && strings.EqualFold(k[:4], "GIT_") {
			t.Errorf("host GIT_* leaked to child: %q", kv)
		}
	}
}
