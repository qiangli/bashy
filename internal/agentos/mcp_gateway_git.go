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
	if len(argv) < 2 || argv[0] != "git" {
		return false
	}
	i := 1
	for i < len(argv) {
		a := argv[i]
		if a == "--" {
			i++
			break
		}
		if a == "-C" || a == "-c" || a == "--git-dir" || a == "--work-tree" || a == "--namespace" || a == "--config-env" {
			i += 2
			continue
		}
		if !strings.HasPrefix(a, "-") {
			break
		}
		i++
	}
	if i >= len(argv) {
		return false
	}
	args := argv[i+1:]
	switch argv[i] {
	case "merge", "pull", "rebase", "cherry-pick", "reset", "am", "update-ref":
		return true
	case "branch":
		if len(args) == 0 {
			return false
		}
		listing := slices.Contains(args, "--list")
		for _, a := range args {
			if a == "--list" || a == "--show-current" || a == "-a" || a == "-r" || a == "-v" || a == "-vv" || (listing && !strings.HasPrefix(a, "-")) {
				continue
			}
			return true
		}
		return false
	case "push":
		// A remote name can resolve to a local path in Git configuration.
		// Gate pushes unless Git is only asked to report what it would do.
		return !slices.Contains(args, "--dry-run") && !slices.Contains(args, "-n")
	}
	return false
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

// gatewayAwayMask masks an answer that leaves the machine through the
// gateway: credential shapes by the shared rule. The redactor is not told
// where its text goes, so it reads by the stricter rule: lines of a key
// that come without its header are masked too, with what else has that
// form.
func gatewayAwayMask(body string) string {
	shapes := secrets.NewRedactor()
	if err := shapes.SetShapeMode(secrets.ShapeMask); err != nil {
		return body
	}
	registerSprintLeaseTokens(shapes)
	return string(shapes.Redact([]byte(body)))
}

// gatewayGitReadOutput makes a lowered read safe to hand to a vendor
// assistant. Host secrets and credential shapes are masked first; the shared rule sees through
// terminal control text by itself. Then only the control bytes are dropped:
// the visible text of a change stays, whatever sequence it seems to belong
// to, because somebody who says yes to a change must see all of it. Dropping
// may join two halves, so the answer is masked once more. The size is
// bounded with the cut said aloud.
func gatewayGitReadOutput(stdout, stderr string) (string, string) {
	scrub := onceScrubber()
	mask := func(body string) string {
		if scrub != nil {
			body = scrub.String(body)
		}
		return gatewayAwayMask(body)
	}
	clean := func(body string) string {
		body = mask(body)
		if dropped := dropControl(body); dropped != body {
			body = mask(dropped)
		}
		if len(body) > gitReadOutputLimit {
			cut := trimPartialRune(body[:gitReadOutputLimit])
			body = fmt.Sprintf("%s\n[cut: git output limited to %d bytes, remaining output omitted. Run git at the machine.]\n", strings.TrimRight(cut, "\r\n"), gitReadOutputLimit)
		}
		return body
	}
	return clean(stdout), clean(stderr)
}

// dropControl removes the terminal control characters themselves from an
// answer a model reads, and nothing after them; line feeds and tabs stay.
func dropControl(body string) string {
	control := func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }
	if !strings.ContainsFunc(body, control) {
		return body
	}
	var b strings.Builder
	b.Grow(len(body))
	for _, r := range body {
		if !control(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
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
