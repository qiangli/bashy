package agentos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/qiangli/yoke/external/gitscm"
	outgit "github.com/qiangli/yoke/git"
)

// bashy git … — embedded git client. Pure-Go go-git backend so the
// command works without a system `git` binary, which is the load-
// bearing case on Windows. Scope is the development cycle (clone →
// edit → add → commit → push), the read/inspect verbs (status, diff,
// log, branch, show, remote, fetch, merge-base, rev-list, ls-files,
// blame, grep), and local writes (merge ff, tag, reset, rm, config).
// Conflict-resolution machinery — rebase, submodules,
// bisect — is intentionally out of scope: a half-applied replay is
// worse than no support. The engine additionally serves cherry,
// revert, stash, worktree, clean and apply (sprint 252), dispatched
// automatically for verbs without a dedicated subcommand.
//
// `bashy git ...` always resolves to the native implementation by
// default; only --external permits the host binary as a fallback,
// so the default path stays hermetic with or without system git.

func init() {
	// Hint messages inside the shared git package ("run \"<CLIName>
	// config user.name ...\"") should name our spelling of the command.
	outgit.CLIName = "bashy git"
	// `git submodule foreach` hands its command to a shell. The engine has
	// none; bashy is one, so the command runs in this executable.
	outgit.SubmoduleShell = gitSubmoduleShell
}

// gitSubmoduleShell runs one `submodule foreach` command as `bashy -c` in dir.
func gitSubmoduleShell(ctx context.Context, dir, script string, env []string) (string, string, int, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", "", 0, fmt.Errorf("locate the bashy executable: %w", err)
	}
	cmd := exec.CommandContext(ctx, exe, "-c", script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return stdout.String(), stderr.String(), ee.ExitCode(), nil
	}
	return stdout.String(), stderr.String(), 0, err
}

// Yoke's engine decides which forms require PATH git. It inherits the process
// environment for those children. At the limit, still serve native commands.
func gitExecOrExternal(ctx context.Context, dir string, args []string, external bool) (*outgit.ExecResult, error) {
	delegate, guardErr := nextDelegation("git")
	if guardErr != nil {
		res, err := outgit.Exec(ctx, dir, args)
		if err == outgit.ErrUnsupported && !external {
			return nil, outgit.ErrNeedsExternal(args)
		}
		if errors.Is(err, outgit.ErrUnsupported) {
			return &outgit.ExecResult{Stderr: guardErr.Error() + "\n", ExitCode: 128}, nil
		}
		return res, err
	}
	defer delegate.enter()()
	return outgit.ExecOrExternal(outgit.WithHostReads(ctx), dir, args, external)
}

func gitCmd() *cobra.Command {
	var external bool
	cmd := &cobra.Command{
		Use:   "git",
		Short: "Embedded git client (clone, pull, status, commit, push, …)",
		Long: `bashy git is a small, self-contained git client for the typical
development cycle: clone → edit → add → commit → push, the common
read paths (status, diff, log, branch, show, remote, fetch,
merge-base, rev-list, ls-files, blame, grep), and local writes
(merge fast-forward, tag, reset, rm, config).

It is implemented on top of go-git/v5 and does NOT require a system
'git' binary — that's the point: bashy stays self-sufficient on
Windows machines where setting up real git is painful. Local-path
remotes are served in-process too.

pull and merge integrate fast-forwards only; local changes that don't
conflict with the incoming commits survive, like real git. Diverged
histories are an error — bashy git does not do conflict resolution.
Beyond the verbs below, the native engine also serves cherry, revert,
stash, worktree, clean and apply (dispatched automatically); still
out of scope (use --external where a host git exists): rebase,
bisect, submodules and the other verbs named below.

--external permits the host git binary as a fallback: verbs the
native engine cannot serve run against system git with the verbatim
arguments (stdout/stderr stream through; a missing binary fails
loudly). Without the flag, unserved verbs fail with a workaround
hint instead. Built-in verbs always run native.

Authentication for HTTPS remotes uses --username/--password when
supplied, otherwise falls back to $GITHUB_TOKEN or $GIT_TOKEN as the
basic-auth password (with user "oauth2", which GitHub accepts).

Ordinary git commands run the hooks supported by their Git engine.
Native commands refuse ref or index writes when the applicable
reference-transaction or post-index-change hook is executable.
A direct git call under # Writes only: refuses hooks.
@guard and @effects make no promises about programs a hook starts.`,
	}
	cmd.PersistentFlags().BoolVar(&external, "external", false, "allow falling back to the host git binary for verbs the native engine cannot serve (native remains the default)")
	cmd.AddCommand(
		gitCloneCmd(),
		gitInitCmd(),
		gitAddCmd(),
		gitCommitCmd(),
		gitStatusCmd(&external),
		gitLogCmd(&external),
		gitPushCmd(),
		gitPullCmd(),
		gitFetchCmd(),
		gitBranchCmd(&external),
		gitCheckoutCmd(),
		gitDiffCmd(&external),
		gitRemoteCmd(&external),
		gitShowCmd(&external),
		gitRevParseCmd(&external),
		gitMergeCmd(),
		gitMergeBaseCmd(&external),
		gitRevListCmd(&external),
		gitConfigCmd(),
		gitTagCmd(),
		gitResetCmd(),
		gitNativeWriteCmd("restore", "Restore working tree or index paths"),
		gitNativeWriteCmd("reflog", "Show reference log entries"),
		gitNativeWriteCmd("mv", "Move tracked paths"),
		gitNativeWriteCmd("read-tree", "Read a tree into the index"),
		gitNativeWriteCmd("update-index", "Refresh the index"),
		gitNativeWriteCmd("write-tree", "Write a tree from the index"),
		gitRmCmd(&external),
		gitLsFilesCmd(&external),
		gitBlameCmd(&external),
		gitGrepCmd(&external),
		gitEngineCmd("symbolic-ref", "Read or set symbolic references", "  bashy git symbolic-ref -q --short HEAD", &external, nil),
		gitEngineCmd("diff-tree", "Compare trees or a commit and its parent", "  bashy git diff-tree --no-commit-id --name-status -r HEAD", &external, nil),
		gitEngineCmd("diff-index", "Compare a tree to the index or working tree", "  bashy git diff-index --cached --quiet HEAD", &external, nil),
		gitEngineCmd("diff-files", "Compare the index and working tree", "  bashy git diff-files --quiet", &external, nil),
	)
	// Runtime git errors (diverged pull, dirty merge, bad revision …)
	// are conditions, not usage mistakes — don't dump help text after
	// them. Same convention as connect/ssh/sshd.
	cmd.SilenceUsage = true
	for _, sub := range cmd.Commands() {
		sub.SilenceUsage = true
	}
	// Unmatched subcommands land here and dispatch through the native
	// engine; only --external permits the host binary as a fallback.
	// Verbs neither serves get a workaround hint instead of cobra's
	// generic "unknown command".
	cmd.Args = cobra.ArbitraryArgs
	// The engine owns the flags of verbs without a dedicated command.
	// pflag's unknown-flags whitelist discards the switch and its operand.
	cmd.DisableFlagParsing = true
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 || len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
			return cmd.Help()
		}
		res, err := gitExecOrExternal(outgit.WithCommandInput(cmd.Context(), cmd.InOrStdin()), ".", args, external)
		if err == nil {
			return renderGitResult(cmd, res)
		}
		if !errors.Is(err, outgit.ErrUnsupported) {
			return err
		}
		verb := args[0]
		if hint, ok := unimplementedGitVerbs[verb]; ok {
			if external {
				return fmt.Errorf("git %s is not served by the native engine, and no host git binary took it.\n%s", verb, hint)
			}
			return fmt.Errorf("git %s is not served by bashy's native git engine.\n%s\n(retry with --external=true where a host git binary exists)", verb, hint)
		}
		return err
	}
	return cmd
}

// gitNeverExternal is what a run with limits adds to a call of git: no host git
// starts, not even for the reading forms that otherwise need no --external.
const gitNeverExternal = "--external=never"

// splitGitExternal extracts the one-door selector from a `bashy git`
// argv: `--external` (or --external=true/false before the path separator) is
// consumed, everything else passes through verbatim. A malformed
// --external= value fails loudly; it is never forwarded to real git,
// where it would die as "unknown option".
func splitGitExternal(args []string) (external bool, rest []string, err error) {
	for i, a := range args {
		if a == "--" {
			rest = append(rest, args[i:]...)
			break
		}
		if a == "--external" {
			external = true
			continue
		}
		if a == gitNeverExternal {
			// The engine starts no host git while this is set.
			if err := os.Setenv(outgit.HostFallbackEnv, "refused in a run with limits"); err != nil {
				return false, nil, err
			}
			continue
		}
		if v, ok := strings.CutPrefix(a, "--external="); ok {
			b, perr := strconv.ParseBool(v)
			if perr != nil {
				return false, nil, fmt.Errorf("invalid --external value %q: want true or false", v)
			}
			external = b
			continue
		}
		rest = append(rest, a)
	}
	return external, rest, nil
}

// gitExitError carries a host-faithful exit code (128 fatal, 1
// no-match/quiet-dirty, ...) from the native door to the front-door
// dispatch, which maps it to the process status. The message is the
// same text the plain error carried, so string assertions are unaffected.
type gitExitError struct {
	code int
	msg  string
	// silent: git already wrote its own stderr (or, like diff --quiet,
	// deliberately nothing); the dispatcher sets only the exit status.
	silent bool
}

func (e *gitExitError) Error() string { return e.msg }

// renderGitResult streams an engine result to the command outputs. A
// non-zero exit becomes a typed error (the CLI's usual error path, like
// every other verb's typed error); stdout/stderr already streamed through.
func renderGitResult(cmd *cobra.Command, res *outgit.ExecResult) error {
	if res.Stdout != "" {
		fmt.Fprint(cmd.OutOrStdout(), res.Stdout)
	}
	if res.Stderr != "" {
		fmt.Fprint(cmd.ErrOrStderr(), res.Stderr)
	}
	if res.ExitCode != 0 {
		msg := fmt.Sprintf("git: exit status %d", res.ExitCode)
		if stderr := strings.TrimSpace(res.Stderr); stderr != "" {
			msg += ": " + stderr
		}
		return &gitExitError{code: res.ExitCode, msg: msg, silent: true}
	}
	return nil
}

// unimplementedGitVerbs maps git verbs the native engine cannot serve
// to a workaround hint. Verbs the engine HAS started serving (cherry,
// revert, stash, worktree, clean, apply) are dispatched before this map
// is consulted; their entries below cover only the flag combinations
// the engine still rejects. Keep in sync with yoke/git/GAPS.md.
var unimplementedGitVerbs = map[string]string{
	"rebase":      "it needs conflict resolution. Bring your branch up to date with \"bashy git merge <base>\" (fast-forward), or recreate it: checkout the base, \"checkout -b\" a fresh branch, and re-apply your changes",
	"cherry-pick": "linear conflict-free picks run natively; --continue/--abort/--skip and conflicts need a host git (--external) or a by-hand re-apply (\"bashy git show <commit>\" prints the patch)",
	"revert":      "single-commit reverts run natively; merges and sequencer flags need a host git (--external) or a by-hand inversion (\"bashy git show <commit>\" prints the patch)",
	"stash":       "push/pop/apply/list/drop/show/clear run natively for supported forms; --index and conflict-producing application require a host git (--external)",
	"apply":       "unified patches apply natively; binary patches and -R/--cached/--index need a host git (--external)",
	"am":          "mailbox patch application is out of scope. Make the edits directly and commit",
	"clean":       "clean -fd/-n runs natively; -x/-X/-e/-i need a host git (--external)",
	"submodule":   "update --init [--recursive] [PATH...], status [--cached] [--recursive] [PATH...] and foreach [--quiet] [--recursive] CMD run natively; sync, add, deinit and the other forms need a host git (--external)",
	"worktree":    "add/remove/list run natively; exotic flags need a host git (--external)",
	"bisect":      "bisect is out of scope. \"bashy git checkout <commit>\" lets you test revisions manually",
	"mergetool":   "interactive conflict resolution is out of scope",
	"gc":          "object-store maintenance is unnecessary here — go-git repos work without it",
	"fsck":        "object-store verification is out of scope",
	"archive":     "archive export is out of scope. \"bashy git checkout <rev>\" then copy the tree",
}

func gitCloneCmd() *cobra.Command {
	var (
		depth        int
		branch       string
		singleBranch bool
		username     string
		password     string
		sshKey       string
		sshKeyPass   string
		quiet        bool
		noCheckout   bool
		shared       bool
		local        bool
	)
	cmd := &cobra.Command{
		Use:   "clone <url> [directory]",
		Short: "Clone a repository",
		Args:  cobra.RangeArgs(1, 2),
		Example: `  bashy git clone https://github.com/user/repo.git
  bashy git clone https://github.com/user/repo.git ./my-project
  bashy git clone https://github.com/user/repo.git --depth 1
  bashy git clone https://github.com/user/repo.git --branch v1.2.3 --single-branch
  GITHUB_TOKEN=ghp_xxx bashy git clone https://github.com/org/private.git`,
		RunE: func(cmd *cobra.Command, args []string) error {
			url := args[0]
			var path string
			if len(args) > 1 {
				path = args[1]
			}
			var progress io.Writer = cmd.ErrOrStderr()
			if quiet {
				progress = nil
			}
			result, err := outgit.Clone(outgit.CloneOptions{
				RunHooks:     true,
				URL:          url,
				Path:         path,
				Depth:        depth,
				Branch:       branch,
				SingleBranch: singleBranch,
				NoCheckout:   noCheckout,
				Shared:       shared,
				Auth: outgit.AuthConfig{
					Username:   username,
					Password:   password,
					SSHKey:     sshKey,
					SSHKeyPass: sshKeyPass,
				},
				Progress: progress,
			})
			if err != nil {
				return &gitExitError{code: 128, msg: "fatal: " + strings.TrimPrefix(err.Error(), "fatal: ")}
			}
			fmt.Fprint(cmd.ErrOrStderr(), result.Warnings)
			if result.HookExitCode != 0 {
				return &gitExitError{code: result.HookExitCode}
			}
			fmt.Fprintln(cmd.OutOrStdout(), result.Message)
			return nil
		},
	}
	cmd.Flags().IntVar(&depth, "depth", 0, "Shallow clone with depth")
	cmd.Flags().StringVarP(&branch, "branch", "b", "", "Branch or tag to check out (instead of remote HEAD)")
	cmd.Flags().BoolVar(&singleBranch, "single-branch", false, "When --branch is set, fetch only that ref")
	cmd.Flags().BoolVarP(&noCheckout, "no-checkout", "n", false, "Do not check out any file")
	cmd.Flags().BoolVarP(&shared, "shared", "s", false, "Borrow the objects of a local repository")
	cmd.Flags().BoolVarP(&local, "local", "l", false, "Accepted for git's sake: objects of a local repository are always copied")
	cmd.Flags().BoolVar(&local, "no-hardlinks", false, "Accepted for git's sake, as --local")
	cmd.Flags().StringVar(&username, "username", "", "Username for HTTPS basic auth")
	cmd.Flags().StringVar(&password, "password", "", "Password/token for HTTPS basic auth")
	cmd.Flags().StringVar(&sshKey, "ssh-key", "", "Path to SSH private key (use with ssh:// URLs)")
	cmd.Flags().StringVar(&sshKeyPass, "ssh-key-pass", "", "Passphrase for --ssh-key (if encrypted)")
	cmd.Flags().BoolVarP(&quiet, "quiet", "q", false, "Suppress progress output")
	return cmd
}

func gitInitCmd() *cobra.Command {
	return &cobra.Command{
		Use:                "init [directory]",
		Short:              "Initialize a git repository",
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		Example: `  bashy git init
  bashy git init ./my-project`,
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, a := range args {
				if a == "-h" || a == "--help" {
					return cmd.Help()
				}
			}
			res, err := gitExecOrExternal(cmd.Context(), ".", append([]string{"init"}, args...), false)
			if err != nil {
				return err
			}
			return renderGitResult(cmd, res)
		},
	}
}

func gitAddCmd() *cobra.Command {
	return gitNativeWriteCmd("add", "Add paths to the staging area")
}

func gitNativeWriteCmd(verb, short string) *cobra.Command {
	return &cobra.Command{
		Use:                verb,
		Short:              short,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
				return cmd.Help()
			}
			res, err := outgit.Exec(cmd.Context(), ".", append([]string{verb}, args...))
			if err != nil {
				return err
			}
			return renderGitResult(cmd, res)
		},
	}
}

func gitCommitCmd() *cobra.Command {
	var include bool
	var (
		messages    []string
		messageFile string
		amend       bool
		only        bool
		noEdit      bool
		all         bool
		quiet       bool
		allowEmpty  bool
		noVerify    bool
		noSign      bool
		dryRun      bool
		shortStatus bool
		resetAuthor bool
		author      string
		authorName  string
		authorEmail string
		configPairs []string
	)
	cmd := &cobra.Command{
		Use:   "commit [message] [--] [pathspec...]",
		Short: "Record staged changes as a new commit",
		Example: `  bashy git commit -m "Initial commit"
  bashy git commit -m "Two files" -- a.txt dir/b.txt   # only these paths
  bashy git commit -F - -- a.txt b.txt                 # message from stdin
  bashy git commit -a -m "Fix bug"        # stage tracked + commit
  bashy git commit -qm "Quiet"            # no summary output
  bashy git commit --allow-empty -m "Marker"
  bashy git commit --amend -m "Reword"
  bashy git commit --dry-run -m "..."     # show what would be committed
  bashy git commit --author-name "Alice" --author-email "alice@example.com" -m "..."`,
		RunE: func(cmd *cobra.Command, args []string) error {
			message := strings.Join(messages, "\n\n")
			// Host git takes `-c name=value` before the verb; cobra
			// hands those tokens to this subcommand's flagset. The
			// forms agents use are the identity overrides — honor
			// them (explicit --author-* still wins) and refuse any
			// other key loudly instead of silently dropping it.
			//
			// The engine reads GIT_AUTHOR_* and GIT_COMMITTER_* itself;
			// they outrank these pairs and not the --author-* flags.
			config := map[string]string{}
			for _, pair := range configPairs {
				key, value, ok := strings.Cut(pair, "=")
				if !ok {
					return fmt.Errorf("git commit: -c %q is not of the form name=value", pair)
				}
				switch key {
				case "user.name", "user.email":
					config[key] = value
				default:
					return fmt.Errorf("git commit: -c %s=... is not served by the native commit path (only user.name/user.email identity overrides are); use a host git for this form", key)
				}
			}
			// git-commit(1) <pathspec>...: everything after --, and every
			// operand once -m or -F has given the message, is a path. Only
			// those paths are committed; the engine serves that form.
			var paths []string
			if only || cmd.Flags().Changed("message") || cmd.Flags().Changed("file") {
				paths, args = args, nil
			} else if dash := cmd.ArgsLenAtDash(); dash >= 0 {
				paths, args = args[dash:], args[:dash]
			}
			if len(args) > 1 {
				return fmt.Errorf("git commit: %d words before the paths, and only one can be the message; write git commit -m MESSAGE -- PATH...", len(args))
			}
			if only && len(paths) == 0 {
				return outgit.ErrUnsupported
			}
			if dryRun && !shortStatus {
				return gitCommitDryRun(cmd, all || amend || len(paths) > 0)
			}
			if messageFile != "" {
				if cmd.Flags().Changed("message") {
					return fmt.Errorf("git commit: -m and -F are mutually exclusive")
				}

			}
			var argv []string
			for _, key := range []string{"user.name", "user.email"} {
				if value, ok := config[key]; ok {
					argv = append(argv, "-c", key+"="+value)
				}
			}
			argv = append(argv, "commit")
			for _, flag := range []struct {
				name string
				on   bool
			}{{"--no-gpg-sign", noSign}, {"--no-verify", noVerify}, {"-q", quiet}, {"--amend", amend}, {"-a", all}, {"--allow-empty", allowEmpty}, {"--include", include}, {"--short", shortStatus}, {"--reset-author", resetAuthor}} {
				if flag.on {
					argv = append(argv, flag.name)
				}
			}
			if cmd.Flags().Changed("author") {
				argv = append(argv, "--author="+author)
			}
			if cmd.Flags().Changed("file") {
				argv = append(argv, "-F", messageFile)
			} else if cmd.Flags().Changed("message") {
				argv = append(argv, "-m", message)
			} else if len(args) == 1 {
				argv = append(argv, "-m", args[0])
			}
			if len(paths) > 0 {
				argv = append(append(argv, "--"), paths...)
			}
			ctx := outgit.WithRequiredCommitIdentity(outgit.WithAuthor(cmd.Context(), authorName, authorEmail))
			ctx = outgit.WithCommitInput(ctx, cmd.InOrStdin())
			res, err := gitExecOrExternal(ctx, ".", argv, false)
			if err != nil {
				return err
			}
			return renderGitResult(cmd, res)
		},
	}
	cmd.Flags().StringArrayVarP(&messages, "message", "m", nil, "Commit message (repeat for separate paragraphs)")
	cmd.Flags().StringVarP(&messageFile, "file", "F", "", "Take the commit message from FILE (- reads standard input)")
	cmd.Flags().BoolVarP(&only, "only", "o", false, "Commit only the named paths")
	cmd.Flags().BoolVar(&amend, "amend", false, "Amend the previous commit")
	cmd.Flags().BoolVar(&noEdit, "no-edit", false, "Keep the previous commit message (with --amend)")
	cmd.Flags().BoolVarP(&all, "all", "a", false, "Stage tracked-and-modified files before committing")
	cmd.Flags().BoolVarP(&include, "include", "i", false, "Stage listed paths before committing")
	cmd.Flags().BoolVarP(&quiet, "quiet", "q", false, "Suppress commit summary output")
	cmd.Flags().BoolVar(&allowEmpty, "allow-empty", false, "Allow a commit whose tree matches its parent")
	cmd.Flags().StringVar(&author, "author", "", "Override author as Name <email>")
	cmd.Flags().BoolVar(&resetAuthor, "reset-author", false, "Renew the author when amending")
	cmd.Flags().BoolVarP(&shortStatus, "short", "s", false, "Show what would be committed in short format")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Create no commit; show what would be committed")
	cmd.Flags().BoolVar(&noSign, "no-gpg-sign", false, "Disable commit signing")
	cmd.Flags().BoolVarP(&noVerify, "no-verify", "n", false, "Skip pre-commit and commit-msg hooks")
	cmd.Flags().StringArrayVarP(&configPairs, "config", "c", nil, "Set config name=value for this command (user.name/user.email identity overrides)")
	cmd.Flags().StringVar(&authorName, "author-name", "", "Override author name (otherwise read from repo/global config)")
	cmd.Flags().StringVar(&authorEmail, "author-email", "", "Override author email")
	return cmd
}

// gitCommitDryRun serves git commit --dry-run: no commit is made, the
// long status is printed as host git prints it, and the exit status is 1
// when nothing is staged (host git does so even with --allow-empty). With
// -a, --amend or paths host git reports a different index or parent; those
// forms are declined.
func gitCommitDryRun(cmd *cobra.Command, otherIndex bool) error {
	if otherIndex {
		return fmt.Errorf("git commit --dry-run: with -a, --amend or paths it is not served natively; stage first (bashy git add PATH...) and run bashy git commit --dry-run, or read bashy git status --short")
	}
	// The engine renders the long form for a pathspec; the whole tree is
	// the pathspec here, named relative to the working directory.
	whole := "."
	if top, err := gitExecOrExternal(cmd.Context(), ".", []string{"rev-parse", "--show-toplevel"}, false); err == nil && top.ExitCode == 0 {
		root, rerr := filepath.EvalSymlinks(strings.TrimSpace(top.Stdout))
		cwd, cerr := os.Getwd()
		if cerr == nil {
			cwd, cerr = filepath.EvalSymlinks(cwd)
		}
		if rerr == nil && cerr == nil {
			if rel, err := filepath.Rel(cwd, root); err == nil {
				whole = rel
			}
		}
	}
	res, err := gitExecOrExternal(cmd.Context(), ".", []string{"status", "--", whole}, false)
	if err != nil {
		return err
	}
	// Before the first commit, commit --dry-run words the header differently
	// from status.
	res.Stdout = strings.Replace(res.Stdout, "\n\nNo commits yet\n", "\n\nInitial commit\n", 1)
	if err := renderGitResult(cmd, res); err != nil {
		return err
	}
	short, err := gitExecOrExternal(cmd.Context(), ".", []string{"status", "--porcelain"}, false)
	if err != nil {
		return err
	}
	for _, line := range strings.Split(short.Stdout, "\n") {
		if line != "" && line[0] != ' ' && line[0] != '?' {
			return nil
		}
	}
	return &gitExitError{code: 1, msg: "git: exit status 1", silent: true}
}

func gitStatusCmd(external *bool) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status [<pathspec>...]",
		Short: "Show working tree status",
		Example: `  bashy git status
  bashy git status --porcelain     # machine-readable status`,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			selected, rest, err := splitGitExternal(args)
			if err != nil {
				return err
			}
			args = rest
			if selected {
				*external = true
			}
			for _, arg := range args {
				if arg == "--" {
					break
				}
				if arg == "--help" || arg == "-h" {
					return cmd.Help()
				}
			}
			res, err := gitExecOrExternal(cmd.Context(), ".", append([]string{"status"}, args...), *external)
			if err != nil {
				return err
			}
			return renderGitResult(cmd, res)
		},
	}
	return cmd
}

func gitLogCmd(external *bool) *cobra.Command {
	var number int
	cmd := &cobra.Command{
		Use:   "log [path]",
		Short: "Show commit history (most recent first)",
		Args:  cobra.ArbitraryArgs,
		Example: `  bashy git log
  bashy git log -n 20
  bashy git log -1 --format=%h`,
		// Flags beyond -n (-1, --format, --oneline, …) belong to the engine's
		// log; parse by hand so they reach it instead of dying in cobra.
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			selected, rest, err := splitGitExternal(args)
			if err != nil {
				return err
			}
			args = rest
			if selected {
				*external = true
			}
			for _, a := range args {
				if a == "--" {
					break
				}
				if a == "-h" || a == "--help" {
					return cmd.Help()
				}
			}
			if !legacyGitLogArgs(args) {
				// Every git-shaped form (including bare log, -n N and
				// pathspecs) is the engine's: host-git identical or a
				// loud decline.
				res, err := gitExecOrExternal(cmd.Context(), ".", append([]string{"log"}, args...), *external)
				if err != nil {
					return err
				}
				return renderGitResult(cmd, res)
			}
			if err := cmd.Flags().Parse(args); err != nil {
				return err
			}
			args = cmd.Flags().Args()
			repo := "."
			if len(args) > 0 {
				repo = args[0]
			}
			_, entries, err := outgit.Log(outgit.LogOptions{RepoPath: repo, Number: number})
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			for _, e := range entries {
				fmt.Fprintf(out, "%s  %s\n", e.Hash, e.Message)
			}
			return nil
		},
	}
	cmd.Flags().IntVarP(&number, "number", "n", 10, "Number of commits to show")
	return cmd
}

func gitPushCmd() *cobra.Command {
	var (
		force    bool
		quiet    bool
		username string
		password string
		sshKey   string
		tags     bool
		noVerify bool
	)
	cmd := &cobra.Command{
		Use:   "push [remote] [branch]",
		Short: "Push the current branch to a remote",
		Args:  cobra.MaximumNArgs(2),
		Example: `  bashy git push
  bashy git push origin main
  bashy git push --force
  GITHUB_TOKEN=ghp_xxx bashy git push origin feature`,
		RunE: func(cmd *cobra.Command, args []string) error {
			remoteName := ""
			branch := ""
			if len(args) > 0 {
				remoteName = args[0]
				if remoteName == "" {
					return renderGitResult(cmd, &outgit.ExecResult{ExitCode: 128, Stderr: "fatal: bad repository ''\n"})
				}
			}
			if len(args) > 1 {
				branch = args[1]
				if branch == "" {
					return outgit.ErrUnsupported
				}
			}
			if tags {
				// git push --tags: every tag (refs/tags/*), plus the
				// branch when one is named.
				if branch != "" {
					if _, err := outgit.Push(outgit.PushOptions{RunHooks: true, NoVerify: noVerify, RepoPath: findGitHere().root, Remote: remoteName, Branch: branch, Force: force, Auth: outgit.AuthConfig{Username: username, Password: password, SSHKey: sshKey}}); err != nil {
						return err
					}
				}
				if remoteName == "" {
					remoteName = "origin"
				}
				argv := []string{"push"}
				if noVerify {
					argv = append(argv, "--no-verify")
				}
				if force {
					argv = append(argv, "--force")
				}
				res, err := gitExecOrExternal(cmd.Context(), ".", append(argv, remoteName, "refs/tags/*:refs/tags/*"), false)
				if err != nil {
					return err
				}
				if quiet {
					return nil
				}
				return renderGitResult(cmd, res)
			}
			result, err := outgit.Push(outgit.PushOptions{
				RunHooks: true,
				NoVerify: noVerify,
				RepoPath: findGitHere().root,
				Remote:   remoteName,
				Branch:   branch,
				Force:    force,
				Auth: outgit.AuthConfig{
					Username: username,
					Password: password,
					SSHKey:   sshKey,
				},
			})
			if err != nil {
				return err
			}
			fmt.Fprint(cmd.ErrOrStderr(), result.Warnings)
			if !quiet {
				fmt.Fprintln(cmd.OutOrStdout(), result.Message)
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&force, "force", "f", false, "Force push (replaces remote history)")
	cmd.Flags().BoolVar(&noVerify, "no-verify", false, "Skip the pre-push hook")
	cmd.Flags().BoolVar(&tags, "tags", false, "Push all tags (refs/tags/*), plus the named branch if any")
	cmd.Flags().BoolVarP(&quiet, "quiet", "q", false, "Suppress the result line")
	cmd.Flags().StringVar(&username, "username", "", "Username for HTTPS basic auth")
	cmd.Flags().StringVar(&password, "password", "", "Password/token for HTTPS basic auth")
	cmd.Flags().StringVar(&sshKey, "ssh-key", "", "Path to SSH private key (ssh:// remotes)")
	return cmd
}

func gitPullCmd() *cobra.Command {
	var (
		quiet    bool
		username string
		password string
		sshKey   string
	)
	cmd := &cobra.Command{
		Use:   "pull [remote] [branch]",
		Short: "Fetch and integrate from a remote branch",
		Args:  cobra.MaximumNArgs(2),
		Example: `  bashy git pull
  bashy git pull origin main`,
		RunE: func(cmd *cobra.Command, args []string) error {
			remoteName := ""
			branch := ""
			if len(args) > 0 {
				remoteName = args[0]
				if remoteName == "" {
					return renderGitResult(cmd, &outgit.ExecResult{ExitCode: 128, Stderr: "fatal: bad repository ''\n"})
				}
			}
			if len(args) > 1 {
				branch = args[1]
				if branch == "" {
					return outgit.ErrUnsupported
				}
			}
			result, err := outgit.Pull(outgit.PullOptions{
				RunHooks: true,
				RepoPath: findGitHere().root,
				Remote:   remoteName,
				Branch:   branch,
				Auth: outgit.AuthConfig{
					Username: username,
					Password: password,
					SSHKey:   sshKey,
				},
			})
			if err != nil {
				return err
			}
			fmt.Fprint(cmd.ErrOrStderr(), result.Warnings)
			if !quiet {
				fmt.Fprintln(cmd.OutOrStdout(), result.Message)
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&quiet, "quiet", "q", false, "Suppress the result line")
	cmd.Flags().StringVar(&username, "username", "", "Username for HTTPS basic auth")
	cmd.Flags().StringVar(&password, "password", "", "Password/token for HTTPS basic auth")
	cmd.Flags().StringVar(&sshKey, "ssh-key", "", "Path to SSH private key (ssh:// remotes)")
	// pull integrates fast-forwards only, so --ff-only is what it always does.
	cmd.Flags().Bool("ff-only", false, "Refuse anything but a fast-forward (always the case here)")
	return cmd
}

func gitFetchCmd() *cobra.Command {
	var (
		quiet    bool
		username string
		password string
		sshKey   string
		noTags   bool
		allTags  bool
	)
	cmd := &cobra.Command{
		Use:   "fetch [remote] [refspec...]",
		Short: "Download objects and refs from a remote",
		Args:  cobra.ArbitraryArgs,
		Example: `  bashy git fetch
  bashy git fetch origin
  bashy git fetch --no-tags ../workspace feature:feature`,
		RunE: func(cmd *cobra.Command, args []string) error {
			remoteName := ""
			if len(args) > 0 {
				remoteName = args[0]
			}
			var refspecs []string
			if len(args) > 1 {
				refspecs = args[1:]
			}
			if allTags && noTags {
				return fmt.Errorf("git fetch: --tags and --no-tags are mutually exclusive")
			}
			auth := outgit.AuthConfig{Username: username, Password: password, SSHKey: sshKey}
			if allTags {
				// git fetch --tags: every tag in addition to what is
				// normally fetched.
				if len(refspecs) == 0 {
					if _, err := outgit.Fetch(outgit.FetchOptions{Remote: remoteName, Auth: auth}); err != nil {
						return err
					}
				}
				refspecs = append(refspecs, "+refs/tags/*:refs/tags/*")
			}
			result, err := outgit.Fetch(outgit.FetchOptions{
				Remote:   remoteName,
				RefSpecs: refspecs,
				NoTags:   noTags,
				Auth: outgit.AuthConfig{
					Username: username,
					Password: password,
					SSHKey:   sshKey,
				},
			})
			if errors.Is(err, outgit.ErrFetchCheckedOut) {
				return renderGitResult(cmd, &outgit.ExecResult{ExitCode: 128, Stderr: "fatal: " + err.Error() + "\n"})
			}
			if err != nil {
				return err
			}
			fmt.Fprint(cmd.ErrOrStderr(), result.Warnings)
			if !quiet {
				fmt.Fprintln(cmd.OutOrStdout(), result.Message)
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&quiet, "quiet", "q", false, "Suppress the result line")
	cmd.Flags().StringVar(&username, "username", "", "Username for HTTPS basic auth")
	cmd.Flags().StringVar(&password, "password", "", "Password/token for HTTPS basic auth")
	cmd.Flags().StringVar(&sshKey, "ssh-key", "", "Path to SSH private key (ssh:// remotes)")
	cmd.Flags().BoolVar(&noTags, "no-tags", false, "Do not fetch tags")
	cmd.Flags().BoolVarP(&allTags, "tags", "t", false, "Fetch all tags from the remote, in addition to what is otherwise fetched")
	return cmd
}

func gitBranchCmd(external *bool) *cobra.Command {
	return gitEngineCmd("branch", "List, create, or delete branches",
		"  bashy git branch                     # list, marks current with *\n  bashy git branch feature-x          # create\n  bashy git branch -d old-branch      # delete",
		external, nil)
}

func gitCheckoutCmd() *cobra.Command {
	cmd := gitNativeWriteCmd("checkout", "Switch branches, detach HEAD, or restore paths")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
			return cmd.Help()
		}
		res, err := outgit.CheckoutArgs(".", args, outgit.CheckoutArgsOptions{RunHooks: true})
		if err != nil {
			return err
		}
		return renderGitResult(cmd, res)
	}
	return cmd
}

func gitDiffCmd(external *bool) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "diff [rev1 [rev2]]",
		Short: "Show a patch for unstaged changes or between revisions",
		Args:  cobra.ArbitraryArgs,
		Example: `  bashy git diff                    # unstaged patch
  bashy git diff --staged
  bashy git diff HEAD~1 HEAD        # full patch between commits
  bashy git diff main..feature-x`,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			selected, rest, err := splitGitExternal(args)
			if err != nil {
				return err
			}
			args = rest
			if selected {
				*external = true
			}
			for _, arg := range args {
				if arg == "--" {
					break
				}
				if !strings.HasPrefix(arg, "-") && strings.Contains(arg, "..") && !strings.Contains(arg, "...") {
					res, err := outgit.Exec(cmd.Context(), ".", append([]string{"diff"}, args...))
					if err != nil {
						return err
					}
					return renderGitResult(cmd, res)
				}
			}
			for _, arg := range args {
				if arg == "--help" || arg == "-h" {
					return cmd.Help()
				}
				if strings.HasPrefix(arg, "-") {
					res, err := gitExecOrExternal(cmd.Context(), ".", append([]string{"diff"}, args...), *external)
					if err != nil {
						return err
					}
					return renderGitResult(cmd, res)
				}
			}
			// A bare pair is the legacy commit-to-commit patch form. Other
			// operands go through the argv engine for revision/path parsing.
			if len(args) > 0 {
				useNative := false
				if len(args) == 2 && !strings.Contains(args[0], "..") && !strings.Contains(args[1], "..") {
					_, statErr := os.Stat(args[1])
					useNative = os.IsNotExist(statErr)
				}
				if useNative {
					patch, err := outgit.DiffCommits(findGitHere().root, args[0], args[1])
					if err != nil {
						return err
					}
					fmt.Fprint(cmd.OutOrStdout(), patch)
					return nil
				}
				res, err := gitExecOrExternal(cmd.Context(), ".", append([]string{"diff"}, args...), *external)
				if err != nil {
					return err
				}
				return renderGitResult(cmd, res)
			}
			res, err := gitExecOrExternal(cmd.Context(), ".", []string{"diff"}, *external)
			if err != nil {
				return err
			}
			return renderGitResult(cmd, res)
		},
	}
	return cmd
}

func gitRemoteCmd(external *bool) *cobra.Command {
	return gitEngineCmd("remote", "List configured remotes (-v with URLs)", "  bashy git remote -v", external, nil)
}

func gitShowCmd(external *bool) *cobra.Command {
	return gitEngineCmd("show", "Show a commit: metadata, message, and the patch it introduced",
		"  bashy git show\n  bashy git show HEAD~1", external, nil)
}

// gitRevParseCmd: git-shaped argv goes to the engine verbatim; only the
// bashy extension --is-dirty (true/false + exit 0/1) is answered here.
func gitRevParseCmd(external *bool) *cobra.Command {
	return gitEngineCmd("rev-parse", "Resolve revisions and repository paths (+ bashy --is-dirty)",
		"  bashy git rev-parse HEAD\n  bashy git rev-parse --abbrev-ref HEAD\n  bashy git rev-parse --is-dirty",
		external, func(cmd *cobra.Command, args []string) (bool, error) {
			if len(args) != 1 || args[0] != "--is-dirty" {
				return false, nil
			}
			res, err := outgit.RevParse(outgit.RevParseOptions{RepoPath: findGitHere().root})
			if err != nil {
				return true, err
			}
			if res.Dirty {
				fmt.Fprintln(cmd.OutOrStdout(), "true")
				dispatchExit(1)
			}
			fmt.Fprintln(cmd.OutOrStdout(), "false")
			return true, nil
		})
}

// legacyGitLogArgs reports whether args fit the dedicated log command's own
// shape: -n/--number N plus at most one repository path.
func legacyGitLogArgs(args []string) bool {
	// Only bashy's own --number spelling selects the typed summary;
	// -n N, bare log and pathspecs are git's and go to the engine.
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "--number" || strings.HasPrefix(a, "--number=") {
			return true
		}
	}
	return false
}

// dispatchGit is the `bashy git` front door.
//
// One door (sprint 252): `bashy git` defaults to the pure-Go engine — sprint
// 252 closed the subset gaps (cherry, revert, stash, worktree, clean, apply,
// remote) that once justified shelling out. --external selects the REAL, full
// git — git-for-windows MinGit on Windows, system git on unix — provisioned +
// checksum-verified (the previous behavior of this entry). `git-scm` stays
// pinned to real git: it is the explicit escape hatch when the engine cannot
// serve.
//
// It lives in a named function, not inline in the dispatch switch, so the
// project write guard below has a regression test that drives the real door
// without a real git, a real repo, or a re-exec.
func dispatchGit(args []string) {
	external, rest, splitErr := splitGitExternal(args)
	if splitErr != nil {
		fmt.Fprintln(os.Stderr, splitErr)
		dispatchExit(1)
	}
	// Short usage never writes or takes a project lease.
	if !external && len(rest) == 2 && rest[1] == "-h" && !strings.HasPrefix(rest[0], "-") {
		if rest[0] == "ls-remote" {
			fmt.Fprintln(os.Stdout, "usage: git ls-remote [--heads] [--tags] [<repository> [<refs>...]]")
			dispatchExit(129)
			return
		}
		root := gitCmd()
		if target, _, err := root.Find(rest[:1]); err == nil && target != root {
			_ = target.Help()
			dispatchExit(129)
			return
		}
	}
	// The project write guard, FIRST and on BOTH doors. `git commit` is shimmed
	// to `command bashy git commit` in every bashy session, so this in-process
	// dispatch — not the ExecHandler ring — is the path an agent actually takes;
	// sprint 252's refactor dropped the call from it and every `bashy git
	// commit/push/merge/rebase/reset --hard` went unchecked against another
	// agent's claim. Before any engine work: a refusal must not provision a git
	// binary, re-dispatch through awd, or touch the repo. coordGuard reads -C
	// itself, so the claim is evaluated for the directory the write lands in.
	if code := coordGuard(rest); code != 0 {
		dispatchExit(code)
	}
	var cmd *cobra.Command
	if external {
		delegate, err := nextDelegation("git")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			dispatchExit(128)
			return
		}
		defer delegate.enter()()
		cmd = gitscm.NewGitSCMCmd()
		setCobraArgs(cmd, rest)
	} else {
		// Global options before the verb (-C DIR, --no-pager, …) are
		// applied as real git would; cobra never sees them.
		dirs, stripped, gerr := splitGitGlobals(rest)
		if gerr == nil && len(dirs) > 0 {
			// Resolve each -C hop physically as git does before passing the
			// unambiguous destination to `awd DIR -- bashy git ...` (shell awd
			// uses logical cd -L, which would collapse link/.. differently).
			cur := "."
			for _, d := range dirs {
				resolved, rerr := outgit.ResolvePath(cur, d, false)
				if rerr != nil {
					fmt.Fprintf(os.Stderr, "fatal: cannot change to '%s': %v\n", d, rerr)
					dispatchExit(128)
					return
				}
				cur = resolved
			}
			dispatchExit(gitAwdRun(gitAwdArgs(bashySelfPath(), []string{cur}, stripped)))
		}
		if gerr != nil {
			code := 128
			var gexit *gitExitError
			if errors.As(gerr, &gexit) {
				code = gexit.code
			}
			if gexit == nil || !gexit.silent {
				fmt.Fprintln(os.Stderr, gerr)
			}
			dispatchExit(code)
		}
		rest = stripped
		// A leading -c k=v global stays in rest (splitGitGlobals stops
		// there); the native engine applies it, cobra would reject it.
		if hasGitConfigOverride(rest) || len(rest) > 0 && gitPlaceGlobals[strings.SplitN(rest[0], "=", 2)[0]] {
			dispatchExit(gitRunEngineArgv(rest))
		}
		cmd = gitCmd()
		// Git owns options after the verb, including common names like --null.
		target, _, err := cmd.Find(rest)
		if err == nil && target.DisableFlagParsing {
			disableCobraCompletion(cmd)
			cmd.SetArgs(append([]string{}, rest...))
		} else {
			setCobraArgs(cmd, rest)
		}
	}
	cmd.SilenceErrors = true
	if err := cmd.Execute(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			dispatchExit(childExitStatus(err))
		}
		code := 1
		var gexit *gitExitError
		if errors.As(err, &gexit) {
			code = gexit.code
		}
		if gexit == nil || !gexit.silent {
			fmt.Fprintln(os.Stderr, err)
		}
		dispatchExit(code)
	}
	dispatchExit(0)
}

// hasGitConfigOverride reports whether argv leads with a -c k=v global.
func hasGitConfigOverride(args []string) bool {
	return len(args) > 0 && (args[0] == "-c" || strings.HasPrefix(args[0], "-c") && len(args[0]) > 2)
}

// gitRunEngineArgv hands argv (leading -c overrides included) to the native
// engine verbatim and returns the exit status.
func gitRunEngineArgv(argv []string) int {
	res, err := gitExecOrExternal(outgit.WithCommandInput(context.Background(), os.Stdin), ".", argv, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 128
	}
	if res.Stdout != "" {
		fmt.Fprint(os.Stdout, res.Stdout)
	}
	if res.Stderr != "" {
		fmt.Fprint(os.Stderr, res.Stderr)
	}
	return res.ExitCode
}

// gitEngineCmd is a `bashy git <verb>` whose argv reaches the engine
// verbatim: its output is byte-identical to host git, or it declines
// loudly (--external hands it to a host git). local, when set, answers
// bashy-only extensions first and reports whether it handled them.
func gitEngineCmd(verb, short, example string, external *bool, local func(*cobra.Command, []string) (bool, error)) *cobra.Command {
	return &cobra.Command{
		Use:                verb,
		Short:              short,
		Example:            example,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			selected, rest, err := splitGitExternal(args)
			if err != nil {
				return err
			}
			if selected {
				*external = true
			}
			for _, a := range rest {
				if a == "--" {
					break
				}
				if a == "-h" && len(rest) > 1 {
					if verb == "grep" {
						continue // no file names
					}
					// git ends such a call with a usage text and 129, so that
					// a script does not take the text for an answer.
					cmd.SetOut(cmd.ErrOrStderr())
					_ = cmd.Help()
					return renderGitResult(cmd, &outgit.ExecResult{ExitCode: 129})
				}
				if a == "-h" || a == "--help" {
					return cmd.Help()
				}
			}
			if local != nil {
				if handled, err := local(cmd, rest); handled || err != nil {
					return err
				}
			}
			res, err := gitExecOrExternal(cmd.Context(), ".", append([]string{verb}, rest...), *external)
			if err != nil {
				return err
			}
			return renderGitResult(cmd, res)
		},
	}
}
