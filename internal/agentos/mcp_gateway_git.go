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

// gatewayGitAdvice answers a form gatewayGitMerge holds back: the refused
// option when the form is a plain read, the request to make otherwise.
func gatewayGitAdvice(argv []string) string {
	if len(argv) > 1 && (atlas.GitReadSubcommand(argv[1]) || strings.HasPrefix(argv[1], "-")) {
		return fmt.Sprintf(gatewayGitReadAdvice, atlas.GitReadRefusal(argv))
	}
	return gatewayGitMergeAdvice
}

// gatewayGitMerge lets a few exact forms through and makes every other one a
// request, an option before the subcommand included. dir is where the call
// would run.
func gatewayGitMerge(dir string, argv []string) bool {
	if len(argv) < 2 || argv[0] != "git" {
		return false
	}
	args := argv[2:]
	// The tail of a read is held to the option list the lowered read of sub
	// already has; no second list is kept here.
	read := func(sub string, args []string) bool {
		return atlas.GitReadRefusal(append([]string{"git", sub}, args...)) == ""
	}
	only := func(args []string, options ...string) bool {
		return !slices.ContainsFunc(args, func(a string) bool { return !slices.Contains(options, a) })
	}
	switch argv[1] {
	case "status", "diff", "log", "show":
		return !read(argv[1], args)
	case "stash":
		// Bare stash saves. show also takes -p, the short form of --patch.
		return !(len(args) > 0 && (args[0] == "list" && read("log", args[1:]) ||
			args[0] == "show" && read("show", slices.DeleteFunc(slices.Clone(args[1:]), func(a string) bool { return a == "-p" }))))
	case "reflog":
		return !(len(args) == 0 || args[0] == "show" && read("log", args[1:]))
	case "worktree":
		return !(len(args) > 0 && args[0] == "list" && only(args[1:], "-v", "--verbose", "--porcelain", "-z"))
	case "remote":
		return !(len(args) == 0 || len(args) == 1 && only(args, "-v", "--verbose"))
	case "branch":
		return !gatewayGitListing(args, "-a", "--all", "-r", "--remotes", "-v", "-vv", "--verbose", "--show-current")
	case "tag":
		return !gatewayGitListing(args)
	case "fetch":
		return !gatewayGitAway(dir, false, args, "--no-tags", "--quiet", "--verbose", "--dry-run")
	case "push":
		return !gatewayGitAway(dir, true, args, "-u", "--set-upstream", "--dry-run", "-n")
	}
	return true
}

// gatewayGitListing admits branch and tag only as a listing: the plain
// options of the command, the filters, and a name only beside an option that
// makes Git list. --format and --sort do not, so a name beside them alone
// would be created.
func gatewayGitListing(args []string, plain ...string) bool {
	listing, names := false, 0
	for i := 0; i < len(args); i++ {
		switch option, _, attached := strings.Cut(args[i], "="); {
		case slices.Contains(plain, args[i]):
		case args[i] == "-l" || args[i] == "--list" || slices.Contains([]string{"--contains", "--no-contains", "--merged", "--no-merged", "--points-at"}, option):
			listing = true
		case option == "--format" || option == "--sort":
			if !attached {
				i++ // Git takes the next argument as the value, whatever it looks like.
			}
		case strings.HasPrefix(args[i], "-"):
			return false
		default:
			names++
		}
	}
	return names == 0 || listing
}

// gatewayGitAway admits `git fetch [REMOTE]` and `git push REMOTE BRANCH`
// with the listed options only, when REMOTE is a configured remote and the
// configuration shows that the call talks to another computer and changes
// nothing here but remote-tracking references; the person's own prune setting
// removes only those. What it cannot show is a request: an address typed in
// the command, an unreadable configuration, an address that is not http,
// https, ssh, git or host:path, in the remote or in a url.*.insteadOf base, a
// helper or a program named for the remote, and for a fetch pruneTags, tagOpt
// or a refspec outside refs/remotes/.
//
// Not refused: core.sshCommand, core.askPass, core.gitProxy and
// credential.helper in the person's own configuration. They are how an
// ordinary push signs in, and who can write that file can already run
// programs. The assistant cannot set them: -c, --config-env, GIT_* and
// `git config` are requests.
func gatewayGitAway(dir string, push bool, args []string, options ...string) bool {
	var names []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			names = append(names, a)
		} else if !slices.Contains(options, a) {
			return false
		}
	}
	conf, ok := gatewayGitConfig(dir)
	if !ok || push && len(names) != 2 || !push && len(names) > 1 {
		return false
	}
	// A fetch that names no remote takes origin or the remote of a branch.
	refused, want := []string{"vcs", "uploadpack", "prunetags", "tagopt"}, []string{"origin"}
	if push {
		refused = []string{"vcs", "receivepack"}
	}
	if len(names) > 0 {
		want = names[:1]
	}
	remotes := map[string]bool{}
	for _, o := range conf {
		_, into, _ := strings.Cut(o.value, ":")
		switch {
		case o.section == "url" && !gatewayGitNetURL(o.sub), o.section == "fetch" && !push && slices.Contains(refused, o.key):
			return false
		case o.section == "branch" && o.key == "remote" && len(names) == 0:
			want = append(want, o.value)
		case o.section != "remote" || len(names) > 0 && o.sub != names[0]:
		case o.key == "url" || o.key == "pushurl":
			if !gatewayGitNetURL(o.value) {
				return false
			}
			remotes[o.sub] = true
		case slices.Contains(refused, o.key), o.key == "fetch" && !push && !strings.HasPrefix(into, "refs/remotes/"):
			return false
		}
	}
	return !slices.ContainsFunc(want, func(name string) bool { return !remotes[name] })
}

// gatewayGitNetURL reports whether Git reaches u over the network with its
// own transports. Any other scheme runs a git-remote-<scheme> program, and a
// path, a drive letter, file: and name::address stay on this computer.
func gatewayGitNetURL(u string) bool {
	if scheme, _, ok := strings.Cut(u, "://"); ok {
		return slices.Contains([]string{"http", "https", "ssh", "git"}, scheme)
	}
	host, path, ok := strings.Cut(u, ":")
	return ok && len(host) > 1 && host != "file" && !strings.ContainsAny(host, `/\`) && !strings.HasPrefix(path, ":")
}

type gatewayGitOption struct{ section, sub, key, value string }

// gatewayGitConfig reads the configuration files of the repository at dir
// themselves, so no hook, helper or network call runs. ok is false when the
// files cannot speak for the whole configuration: no repository, a Git
// variable that moves it, an include, a per-worktree file, a remote kept in
// .git/remotes or .git/branches, or a file that does not read.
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
	for _, old := range []string{"remotes", "branches"} {
		// A file here is a remote the configuration does not show.
		if files, err := os.ReadDir(filepath.Join(common, old)); len(files) > 0 || err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, false
		}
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

const gatewayGitReadAdvice = "run_tool: git: %s. Remote reads support git status, diff, log and show. Run this command at the machine."

func (p *gatewayPlan) gitReadContext(ctx context.Context, argv []string, dir string) (context.Context, string) {
	entry, _ := atlas.Lookup("git")
	effects, reason := atlas.GatewayGitReadEffects(argv, entry.Effects)
	if reason != "" {
		return ctx, fmt.Sprintf(gatewayGitReadAdvice, reason) + "\n"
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
// gateway: the values this machine knows as its own (its sign-in variables,
// what a vault projects, what an app minted), then credential shapes by the
// shared rule. The redactor is not told where its text goes, so it reads by
// the stricter rule: lines of a key that come without its header are masked
// too, with what else has that form.
func gatewayAwayMask(body string) string { return gatewayMaskText(body) }

// gatewayMaskText is the shared rule the gateway asks. It is a variable so
// that a test can put a weaker rule in its place and see the gateway's own
// steps.
var gatewayMaskText = func(body string) string {
	redactor := secrets.EnvValueRedactor(os.Environ())
	registerSprintLeaseTokens(redactor)
	return string(redactor.Redact([]byte(body)))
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
