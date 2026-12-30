package agentos

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/secrets"
)

// A lowered git read is a look at one change the owner already reaches
// through a workspace. These helpers gate exactly that: no caller
// environment, no directory outside an allowed workspace, no form the
// option allow-list refuses, and output a vendor can be handed safely.
// The engine does its own refusals (yoke/git); this layer decides before
// the call and shapes what comes back.

// gitReadTimeLimit bounds one lowered read; a repository cannot make the
// gateway hang on it.
const gitReadTimeLimit = 30 * time.Second

// gitReadOutputLimit bounds each output stream of a lowered read. The cut
// is said aloud, with the next step named.
const gitReadOutputLimit = 256 * 1024

// gatewayGitConfineKey carries the vetted workspace root to the runner, so
// the git child reads the repository with every pointer confined to it.
type gatewayGitConfineKey struct{}

// gitReadSubcommand is the four reading subcommands, spelled locally so a
// change to the atlas list cannot silently change gateway handling. The
// atlas decides the effects; the gateway decides the handling around them.
func gitReadSubcommand(name string) bool {
	switch name {
	case "status", "diff", "log", "show":
		return true
	}
	return false
}

// gatewayGitEnvRefusal refuses every GIT_* variable a caller sends. One of
// them can redirect the repository (GIT_DIR), the config (GIT_CONFIG_*),
// the object store or the diff program; none of it is the caller's to set
// on this host.
func gatewayGitEnvRefusal(env map[string]string) string {
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		if len(key) > 4 && strings.EqualFold(key[:4], "GIT_") {
			return fmt.Sprintf("run_tool: the environment variable %s is not allowed with a git call. Set what you need at the machine.\n", key)
		}
	}
	return ""
}

// gatewayGitReadRefusal names the form that keeps git's worst case, with
// the next step. The atlas decided the same thing; this only says it.
func gatewayGitReadRefusal(argv []string) string {
	if len(argv) < 2 || argv[0] != "git" || !gitReadSubcommand(argv[1]) {
		return ""
	}
	if reason := atlas.GitReadRefusal(argv); reason != "" {
		return fmt.Sprintf("run_tool: git %s: %s. Run it at the machine.\n", argv[1], reason)
	}
	return ""
}

// gatewayGitReadContext bounds the time of a lowered read and carries the
// workspace root the child confines its repository to.
func gatewayGitReadContext(ctx context.Context, root string) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithValue(ctx, gatewayGitConfineKey{}, root), gitReadTimeLimit)
}

// serveGitRead wraps one lowered git read: bounded time, confined
// repository (through the root in the context), shaped output.
func serveGitRead(ctx context.Context, run func(context.Context) (string, string, int)) (string, string, int) {
	runCtx, cancel := gatewayGitReadContext(ctx, gatewayGitConfineRoot(ctx))
	defer cancel()
	stdout, stderr, exit := run(runCtx)
	stdout, stderr = gatewayGitReadOutput(stdout, stderr)
	return stdout, stderr, exit
}

// gatewayGitConfineRoot returns the workspace root a gate vetted for this
// call, or "" when none did.
func gatewayGitConfineRoot(ctx context.Context) string {
	root, _ := ctx.Value(gatewayGitConfineKey{}).(string)
	return root
}

// gatewayGitReadOutput makes a lowered read safe to hand to a vendor
// assistant: host secrets and credential shapes are masked with the
// existing redaction, terminal control characters are dropped, and the
// size is bounded with the cut said aloud.
func gatewayGitReadOutput(stdout, stderr string) (string, string) {
	scrub := onceScrubber()
	shapes := secrets.NewRedactor()
	if err := shapes.SetShapeMode(secrets.ShapeMask); err != nil {
		shapes = nil
	}
	clean := func(body string) string {
		if scrub != nil {
			body = scrub.String(body)
		}
		if shapes != nil {
			body = string(shapes.Redact([]byte(body)))
		}
		body = dropControl(body)
		if len(body) > gitReadOutputLimit {
			cut := trimPartialRune(body[:gitReadOutputLimit])
			body = fmt.Sprintf("%s\n[cut: git read output is bounded at %d bytes; the rest stayed unread. Run git at the machine.]\n", strings.TrimRight(cut, "\r\n"), gitReadOutputLimit)
		}
		return body
	}
	return clean(stdout), clean(stderr)
}

func trimPartialRune(cut string) string {
	for len(cut) > 0 {
		if r, size := utf8.DecodeLastRuneInString(cut); r != utf8.RuneError || size != 1 {
			return cut
		}
		cut = cut[:len(cut)-1]
	}
	return cut
}

// dropControl removes terminal control characters (ESC sequences included)
// from output a model reads, keeping newlines and tabs.
func dropControl(body string) string {
	if !strings.ContainsFunc(body, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return body
	}
	var b strings.Builder
	b.Grow(len(body))
	for _, r := range body {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
