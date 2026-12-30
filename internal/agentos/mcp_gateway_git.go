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

// Only the sync gate creates this request-local decision. Pull plans and
// other commands in the same runner keep their ordinary classification.
type gatewayGitRead struct {
	root          string
	argv, effects []string
}

func (p *gatewayPlan) classifyCall(ctx context.Context, argv []string) (string, []string) {
	if read, ok := ctx.Value(gatewayGitConfineKey{}).(gatewayGitRead); ok && read.root != "" && slices.Equal(read.argv, argv) {
		return p.table.Group("git", read.effects), read.effects
	}
	return p.classify(argv)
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
		if len(key) >= 4 && strings.EqualFold(key[:4], "GIT_") {
			return fmt.Sprintf("run_tool: the environment variable %s is not allowed with a git call. Set what you need at the machine.\n", key)
		}
	}
	return ""
}

const gatewayGitMergeAdvice = `bashy sprint comment N "OK, merge run REPO#ID"`

func gatewayGitMerge(argv []string) bool {
	return len(argv) > 1 && argv[0] == "git" && argv[1] == "merge"
}

func (p *gatewayPlan) gitReadContext(ctx context.Context, argv []string, dir string) (context.Context, string) {
	entry, _ := atlas.Lookup("git")
	effects, reason := atlas.GatewayGitReadEffects(argv, entry.Effects)
	if reason != "" {
		return ctx, fmt.Sprintf("run_tool: git: %s. Remote reads support git status, diff, log and show. Run this command at the machine.\n", reason)
	}
	root, _, err := p.table.WorkspaceRoot(dir)
	if err != nil {
		return ctx, "run_tool: " + err.Error() + "\n"
	}
	read := gatewayGitRead{root: root, argv: slices.Clone(argv), effects: effects}
	return context.WithValue(ctx, gatewayGitConfineKey{}, read), ""
}

// serveGitRead wraps one lowered git read: bounded time, confined
// repository (through the root in the context), shaped output.
func serveGitRead(ctx context.Context, run func(context.Context) (string, string, int)) (string, string, int) {
	runCtx, cancel := context.WithTimeout(ctx, gitReadTimeLimit)
	defer cancel()
	stdout, stderr, exit := run(runCtx)
	stdout, stderr = gatewayGitReadOutput(stdout, stderr)
	return stdout, stderr, exit
}

// gatewayGitConfineRoot returns the workspace root a gate vetted for this
// call, or "" when none did.
func gatewayGitConfineRoot(ctx context.Context) string {
	read, _ := ctx.Value(gatewayGitConfineKey{}).(gatewayGitRead)
	return read.root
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
			body = fmt.Sprintf("%s\n[cut: git output limited to %d bytes, remaining output omitted. Run git at the machine.]\n", strings.TrimRight(cut, "\r\n"), gitReadOutputLimit)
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
