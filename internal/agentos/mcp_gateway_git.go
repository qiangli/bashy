package agentos

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	gitconfig "github.com/go-git/go-git/v5/config"
	gitformat "github.com/go-git/go-git/v5/plumbing/format/config"
	outgit "github.com/qiangli/yoke/git"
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

// gatewayGitMerge recognizes only known reads; uncertain forms take the
// request path. dir is where the call would run.
func gatewayGitMerge(dir string, argv []string) bool {
	if len(argv) < 2 || argv[0] != "git" {
		return false
	}
	// here: only -C moved the call, so dir still names the repository whose
	// configuration decides a push or a fetch.
	here := true
	i := 1
	for i < len(argv) {
		a := argv[i]
		switch {
		case strings.HasPrefix(a, "-c") || strings.HasPrefix(a, "--config-env"):
			// One configuration value can name a program (alias, pager,
			// fsmonitor, ssh command) or a destination.
			return true
		case a == "-C":
			if i+1 >= len(argv) {
				return true
			}
			if filepath.IsAbs(argv[i+1]) {
				dir = argv[i+1]
			} else {
				dir = filepath.Join(dir, argv[i+1])
			}
			i += 2
		case a == "--git-dir" || a == "--work-tree" || a == "--namespace":
			if i+1 >= len(argv) {
				return true
			}
			here = false
			i += 2
		case strings.HasPrefix(a, "--git-dir=") || strings.HasPrefix(a, "--work-tree=") || strings.HasPrefix(a, "--namespace=") || a == "--bare":
			here = false
			i++
		case a == "--no-pager" || a == "--paginate" || a == "-p":
			i++
		case strings.HasPrefix(a, "-"):
			return true
		default:
			goto command
		}
	}
	return true
command:
	args := argv[i+1:]
	switch argv[i] {
	case "branch":
		return !gatewayGitBranchRead(args)
	case "stash":
		// Bare stash saves; list and show take the reading options of log and show.
		return !(len(args) > 0 && (args[0] == "list" && gatewayGitReadOptions("log", args[1:]) || args[0] == "show" && gatewayGitReadOptions("show", args[1:])))
	case "remote":
		return !(len(args) == 0 || len(args) == 1 && args[0] == "-v")
	case "tag":
		return !gatewayGitTagRead(args)
	case "worktree":
		return !(len(args) > 0 && args[0] == "list" && gatewayGitOnly(args[1:], "-v", "--verbose", "--porcelain", "-z"))
	case "reflog":
		return !(len(args) == 0 || args[0] == "show" && gatewayGitReadOptions("log", args[1:]))
	case "push":
		return !here || gatewayGitPushLocal(dir, args)
	case "fetch":
		return !here || !gatewayGitFetchRead(dir, args)
	case "status", "diff", "log", "show":
		return false
	default:
		return true
	}
}

// gatewayGitReadOptions holds the tail of a read form to the option list the
// lowered read of sub already has; no second list is kept here.
func gatewayGitReadOptions(sub string, args []string) bool {
	return atlas.GitReadRefusal(append([]string{"git", sub}, args...)) == ""
}

// gatewayGitOnly reports whether every argument is one of the listed options.
func gatewayGitOnly(args []string, options ...string) bool {
	for _, a := range args {
		if !slices.Contains(options, a) {
			return false
		}
	}
	return true
}

func gatewayGitTagRead(args []string) bool {
	if len(args) == 0 || (args[0] != "-l" && args[0] != "--list") {
		return false
	}
	for _, a := range args[1:] {
		if strings.HasPrefix(a, "-") {
			return false
		}
	}
	return true
}

// gatewayGitPushLocal reports whether a push may land in a repository on this
// computer, which moves a branch here and so is a merge request. A push that
// only reports (--dry-run) or goes to another computer keeps the normal rule.
// An unknown option, an unreadable configuration and a push that names no
// destination are all treated as local.
func gatewayGitPushLocal(dir string, args []string) bool {
	dry, dest, named := false, "", false
	for _, a := range args {
		switch {
		case a == "--dry-run" || a == "-n":
			dry = true
		case strings.HasPrefix(a, "-"):
			if !gatewayGitOnly([]string{a}, "-u", "--set-upstream", "-f", "--force", "--force-with-lease", "--tags", "--follow-tags", "--all", "--branches", "--prune", "--delete", "-d", "--atomic", "-q", "--quiet", "-v", "--verbose", "--porcelain", "--progress", "--no-verify") {
				return true
			}
		case !named:
			dest, named = a, true
		}
	}
	if dry {
		return false
	}
	conf, ok := gatewayGitConfig(dir)
	if !ok || !named {
		return true
	}
	var urls, pushURLs []string
	for _, o := range conf {
		switch {
		case o.section == "url" && gatewayGitLocalURL(o.sub):
			// insteadOf and pushInsteadOf rewrite an address to this base.
			return true
		case o.section != "remote" || o.sub != dest:
		case o.key == "url":
			urls = append(urls, o.value)
		case o.key == "pushurl":
			pushURLs = append(pushURLs, o.value)
		case o.key == "vcs":
			return true
		}
	}
	if len(pushURLs) > 0 {
		urls = pushURLs
	}
	if len(urls) == 0 {
		urls = []string{dest}
	}
	return slices.ContainsFunc(urls, gatewayGitLocalURL)
}

// gatewayGitLocalURL follows Git's own reading of an address: scheme://
// is a URL and only file is local; otherwise host:path is another computer
// when the colon comes before any slash. A path, a drive letter, a transport
// helper (name::address) and anything unclear are local.
func gatewayGitLocalURL(u string) bool {
	if scheme, _, ok := strings.Cut(u, "://"); ok && scheme != "" && strings.Trim(strings.ToLower(scheme), "abcdefghijklmnopqrstuvwxyz0123456789+.-") == "" {
		return strings.EqualFold(scheme, "file")
	}
	colon := strings.IndexByte(u, ':')
	return colon < 2 || strings.ContainsAny(u[:colon], `/\`) || strings.HasPrefix(u[colon:], "::") || strings.EqualFold(u[:colon], "file")
}

// gatewayGitFetchRead admits a fetch that fills remote-tracking references
// only: known reading options, and no refspec, given or configured, that
// writes outside refs/remotes/.
func gatewayGitFetchRead(dir string, args []string) bool {
	writes := func(spec string) bool {
		_, dst, ok := strings.Cut(spec, ":")
		return ok && dst != "" && !strings.HasPrefix(dst, "refs/remotes/")
	}
	repository := false
	for _, a := range args {
		switch {
		case strings.HasPrefix(a, "-"):
			if !gatewayGitOnly([]string{a}, "--all", "--multiple", "--dry-run", "-t", "--tags", "-n", "--no-tags", "-q", "--quiet", "-v", "--verbose", "--progress", "--no-progress", "--porcelain", "--no-recurse-submodules") {
				return false
			}
		case !repository:
			repository = true
		case writes(a):
			return false
		}
	}
	conf, ok := gatewayGitConfig(dir)
	for _, o := range conf {
		if o.section == "remote" && o.key == "fetch" && writes(o.value) {
			return false
		}
	}
	return ok
}

type gatewayGitOption struct{ section, sub, key, value string }

// gatewayGitConfig reads the configuration files of the repository at dir
// themselves, so no hook, helper or network call runs. ok is false when the
// files cannot speak for the whole configuration: no repository, a Git
// variable that moves it, an include, a per-worktree file, or a file that
// does not read.
func gatewayGitConfig(dir string) (conf []gatewayGitOption, ok bool) {
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if key = strings.ToUpper(key); strings.HasPrefix(key, "GIT_CONFIG") || slices.Contains([]string{"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_NAMESPACE"}, key) {
			return nil, false
		}
	}
	res, err := outgit.Exec(context.Background(), dir, []string{"rev-parse", "--git-common-dir"})
	if err != nil || res == nil || res.ExitCode != 0 {
		return nil, false
	}
	common := strings.TrimSpace(res.Stdout)
	if !filepath.IsAbs(common) {
		common = filepath.Join(dir, common)
	}
	system, err1 := gitconfig.ReadPaths(gitconfig.SystemScope)
	global, err2 := gitconfig.ReadPaths(gitconfig.GlobalScope)
	if err1 != nil || err2 != nil {
		return nil, false
	}
	local := filepath.Join(common, "config")
	for _, path := range append(append(system, global...), local) {
		f, err := os.Open(path)
		if errors.Is(err, fs.ErrNotExist) && path != local {
			continue
		}
		if err != nil {
			return nil, false
		}
		err = gitformat.ReadWithCallback(f, func(section, sub, key, value string, _ bool) error {
			section, key = strings.ToLower(section), strings.ToLower(key)
			if section == "include" || section == "includeif" || section == "extensions" && key == "worktreeconfig" {
				return errors.New("more configuration elsewhere")
			}
			conf = append(conf, gatewayGitOption{section, sub, key, value})
			return nil
		})
		f.Close()
		if err != nil {
			return nil, false
		}
	}
	return conf, true
}

func gatewayGitBranchRead(args []string) bool {
	listing := false
	positional := 0
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "-a", "-r", "-v", "-vv", "--list", "--show-current":
			if a == "--list" {
				listing = true
			}
		case "--contains", "--no-contains", "--merged", "--no-merged":
			listing = true
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
			}
		case "--points-at", "--format", "--sort":
			listing = true
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return false
			}
			i++
		default:
			if strings.HasPrefix(a, "--contains=") || strings.HasPrefix(a, "--no-contains=") || strings.HasPrefix(a, "--merged=") || strings.HasPrefix(a, "--no-merged=") || strings.HasPrefix(a, "--points-at=") || strings.HasPrefix(a, "--format=") || strings.HasPrefix(a, "--sort=") {
				listing = true
			} else if strings.HasPrefix(a, "-") {
				return false
			} else {
				positional++
			}
		}
	}
	return positional == 0 || listing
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
