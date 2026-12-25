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
// Conflict-resolution machinery — rebase, submodules, reflog,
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
	return outgit.ExecOrExternal(ctx, dir, args, external)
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
bisect, submodules, reflog and the other verbs named below.

--external permits the host git binary as a fallback: verbs the
native engine cannot serve run against system git with the verbatim
arguments (stdout/stderr stream through; a missing binary fails
loudly). Without the flag, unserved verbs fail with a workaround
hint instead. Built-in verbs always run native.

Authentication for HTTPS remotes uses --username/--password when
supplied, otherwise falls back to $GITHUB_TOKEN or $GIT_TOKEN as the
basic-auth password (with user "oauth2", which GitHub accepts).`,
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
		gitRmCmd(&external),
		gitLsFilesCmd(&external),
		gitBlameCmd(&external),
		gitGrepCmd(&external),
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
		res, err := gitExecOrExternal(cmd.Context(), ".", args, external)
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

// splitGitExternal extracts the one-door selector from a `bashy git`
// argv: `--external` (or --external=true/false in any position) is
// consumed, everything else passes through verbatim. A malformed
// --external= value fails loudly; it is never forwarded to real git,
// where it would die as "unknown option".
func splitGitExternal(args []string) (external bool, rest []string, err error) {
	for _, a := range args {
		if a == "--external" {
			external = true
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
		return &gitExitError{code: res.ExitCode, msg: fmt.Sprintf("git: exit status %d", res.ExitCode), silent: true}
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
	"stash":       "push/pop/list run natively; drop/apply/show and --index/-u need a host git (--external), or commit to a temporary branch instead",
	"apply":       "unified patches apply natively; binary patches and -R/--cached/--index need a host git (--external)",
	"am":          "mailbox patch application is out of scope. Make the edits directly and commit",
	"clean":       "clean -fd/-n runs natively; -x/-X/-e/-i need a host git (--external)",
	"submodule":   "update --init [--recursive] [PATH...], status [--cached] [--recursive] [PATH...] and foreach [--quiet] [--recursive] CMD run natively; sync, add, deinit and the other forms need a host git (--external)",
	"worktree":    "add/remove/list run natively; exotic flags need a host git (--external)",
	"reflog":      "go-git does not maintain a reflog. \"bashy git log\" shows reachable history",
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
				URL:          url,
				Path:         path,
				Depth:        depth,
				Branch:       branch,
				SingleBranch: singleBranch,
				Auth: outgit.AuthConfig{
					Username:   username,
					Password:   password,
					SSHKey:     sshKey,
					SSHKeyPass: sshKeyPass,
				},
				Progress: progress,
			})
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), result.Message)
			return nil
		},
	}
	cmd.Flags().IntVar(&depth, "depth", 0, "Shallow clone with depth")
	cmd.Flags().StringVarP(&branch, "branch", "b", "", "Branch or tag to check out (instead of remote HEAD)")
	cmd.Flags().BoolVar(&singleBranch, "single-branch", false, "When --branch is set, fetch only that ref")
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
			if len(args) > 1 || len(args) == 1 && strings.HasPrefix(args[0], "-") {
				res, err := gitExecOrExternal(cmd.Context(), ".", append([]string{"init"}, args...), false)
				if err != nil {
					return err
				}
				return renderGitResult(cmd, res)
			}
			path := "."
			if len(args) > 0 {
				path = args[0]
			}
			result, err := outgit.Init(outgit.InitOptions{Path: path})
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), result.Message)
			return nil
		},
	}
}

func gitAddCmd() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "add <path>...",
		Short: "Add files to the staging area",
		Args:  cobra.MinimumNArgs(0),
		Example: `  bashy git add file.txt
  bashy git add .
  bashy git add -A`,
		RunE: func(cmd *cobra.Command, args []string) error {
			here := findGitHere()
			if (all && len(args) == 0) || (here.prefix == "" && len(args) == 1 && args[0] == ".") {
				_, err := outgit.Add(outgit.AddOptions{RepoPath: here.root, All: true})
				if err != nil {
					return err
				}
				return nil
			}
			if len(args) == 0 {
				return fmt.Errorf("nothing to add — pass a path or -A")
			}
			for _, p := range args {
				p, err := here.path(p)
				if err != nil {
					return err
				}
				if _, err := outgit.Add(outgit.AddOptions{RepoPath: here.root, Path: p}); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&all, "all", "A", false, "Stage all changes")
	return cmd
}

func gitCommitCmd() *cobra.Command {
	var (
		messages    []string
		messageFile string
		amend       bool
		noEdit      bool
		all         bool
		quiet       bool
		allowEmpty  bool
		noVerify    bool
		dryRun      bool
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
			// git-commit(1) ENVIRONMENT: GIT_AUTHOR_NAME and
			// GIT_AUTHOR_EMAIL outrank the user.* config, so they are
			// taken before the -c pairs and after the explicit flags.
			if authorName == "" {
				authorName = os.Getenv("GIT_AUTHOR_NAME")
			}
			if authorEmail == "" {
				authorEmail = os.Getenv("GIT_AUTHOR_EMAIL")
			}
			for _, pair := range configPairs {
				key, value, ok := strings.Cut(pair, "=")
				if !ok {
					return fmt.Errorf("git commit: -c %q is not of the form name=value", pair)
				}
				switch key {
				case "user.name":
					if authorName == "" {
						authorName = value
					}
				case "user.email":
					if authorEmail == "" {
						authorEmail = value
					}
				default:
					return fmt.Errorf("git commit: -c %s=... is not served by the native commit path (only user.name/user.email identity overrides are); use a host git for this form", key)
				}
			}
			// git-commit(1) <pathspec>...: everything after --, and every
			// operand once -m or -F has given the message, is a path. Only
			// those paths are committed; the engine serves that form.
			var paths []string
			if dash := cmd.ArgsLenAtDash(); dash >= 0 {
				paths, args = args[dash:], args[:dash]
			} else if message != "" || messageFile != "" {
				paths, args = args, nil
			}
			if len(args) > 1 {
				return fmt.Errorf("git commit: %d words before the paths, and only one can be the message; write git commit -m MESSAGE -- PATH...", len(args))
			}
			if dryRun {
				return gitCommitDryRun(cmd, all || amend || len(paths) > 0)
			}
			if len(paths) > 0 {
				if noEdit && !amend && message == "" && messageFile == "" && len(args) == 0 {
					return fmt.Errorf("git commit: --no-edit requires --amend or a message (-m/-F)")
				}
				if message != "" && messageFile != "" {
					return fmt.Errorf("git commit: -m and -F are mutually exclusive; pass the message one way")
				}
				var eargs []string
				if authorName != "" {
					eargs = append(eargs, "-c", "user.name="+authorName)
				}
				if authorEmail != "" {
					eargs = append(eargs, "-c", "user.email="+authorEmail)
				}
				eargs = append(eargs, "commit")
				for _, f := range []struct {
					flag string
					on   bool
				}{{"-q", quiet}, {"--amend", amend}, {"--no-edit", noEdit}, {"-a", all}, {"--allow-empty", allowEmpty}} {
					if f.on {
						eargs = append(eargs, f.flag)
					}
				}
				switch {
				case messageFile != "":
					eargs = append(eargs, "-F", messageFile)
				case message != "":
					eargs = append(eargs, "-m", message)
				case len(args) == 1:
					eargs = append(eargs, "-m", args[0])
				}
				res, err := gitExecOrExternal(cmd.Context(), ".", append(append(eargs, "--"), paths...), false)
				if err != nil {
					return err
				}
				return renderGitResult(cmd, res)
			}
			if messageFile != "" {
				if message != "" {
					return fmt.Errorf("git commit: -m and -F are mutually exclusive; pass the message one way")
				}
				var data []byte
				var err error
				if messageFile == "-" {
					data, err = io.ReadAll(cmd.InOrStdin())
				} else {
					data, err = os.ReadFile(messageFile)
				}
				if err != nil {
					return fmt.Errorf("git commit -F %s: %w", messageFile, err)
				}
				message = string(data)
			}
			if message == "" && len(args) > 0 {
				message = args[0]
			}
			if noEdit && !amend && message == "" && messageFile == "" {
				return fmt.Errorf("git commit: --no-edit requires --amend or a message (-m/-F)")
			}
			result, err := outgit.Commit(outgit.CommitOptions{
				RepoPath:    findGitHere().root,
				Message:     message,
				Amend:       amend,
				All:         all,
				AllowEmpty:  allowEmpty,
				AuthorName:  authorName,
				AuthorEmail: authorEmail,
			})
			if err != nil {
				if strings.Contains(err.Error(), "author field is required") {
					return fmt.Errorf("git commit: no author identity is configured; set it with: bashy git config --global user.name NAME && bashy git config --global user.email EMAIL (or pass --author-name NAME --author-email EMAIL for this commit)")
				}
				return err
			}
			// noVerify needs no wiring: go-git never runs hooks, so
			// skipping them is exactly what already happens.
			if !quiet {
				fmt.Fprintln(cmd.OutOrStdout(), result.Message)
			}
			return nil
		},
	}
	cmd.Flags().StringArrayVarP(&messages, "message", "m", nil, "Commit message (repeat for separate paragraphs)")
	cmd.Flags().StringVarP(&messageFile, "file", "F", "", "Take the commit message from FILE (- reads standard input)")
	cmd.Flags().BoolVar(&amend, "amend", false, "Amend the previous commit")
	cmd.Flags().BoolVar(&noEdit, "no-edit", false, "Keep the previous commit message (with --amend)")
	cmd.Flags().BoolVarP(&all, "all", "a", false, "Stage tracked-and-modified files before committing")
	cmd.Flags().BoolVarP(&quiet, "quiet", "q", false, "Suppress commit summary output")
	cmd.Flags().BoolVar(&allowEmpty, "allow-empty", false, "Allow a commit whose tree matches its parent")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Create no commit; show what would be committed")
	cmd.Flags().BoolVarP(&noVerify, "no-verify", "n", false, "Skip pre-commit and commit-msg hooks (never run here)")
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

// gitStatusCmd: any flagged form (--short, --porcelain, -u…, -b, …) is
// git's machine contract and goes to the engine verbatim — byte-identical
// to host git, or a loud decline (--external hands it to host git). Only
// the bare form renders bashy's own human summary.
func gitStatusCmd(external *bool) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status [<pathspec>...]",
		Short: "Show working tree status",
		Example: `  bashy git status
  bashy git status --porcelain     # host-git identical (engine-native)`,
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
				if arg == "--help" || arg == "-h" {
					return cmd.Help()
				}
			}
			if len(args) > 0 {
				res, err := gitExecOrExternal(cmd.Context(), ".", append([]string{"status"}, args...), *external)
				if err != nil {
					return err
				}
				return renderGitResult(cmd, res)
			}
			result, entries, err := outgit.Status(".")
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if entries == nil {
				fmt.Fprintln(out, result.Message)
				return nil
			}
			var unstaged, staged, untracked []outgit.StatusEntry
			for _, e := range entries {
				switch {
				case e.Status == "??":
					untracked = append(untracked, e)
				case e.Staged:
					staged = append(staged, e)
				default:
					unstaged = append(unstaged, e)
				}
			}
			section := func(title string, list []outgit.StatusEntry, first bool) bool {
				if len(list) == 0 {
					return first
				}
				if !first {
					fmt.Fprintln(out)
				}
				fmt.Fprintln(out, title)
				for _, e := range list {
					fmt.Fprintf(out, "  %s  %s\n", e.Status, e.File)
				}
				return false
			}
			first := section("Changes to be committed:", staged, true)
			first = section("Changes not staged for commit:", unstaged, first)
			section("Untracked files:", untracked, first)
			return nil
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
			}
			if len(args) > 1 {
				branch = args[1]
			}
			if tags {
				// git push --tags: every tag (refs/tags/*), plus the
				// branch when one is named.
				if branch != "" {
					if _, err := outgit.Push(outgit.PushOptions{RepoPath: findGitHere().root, Remote: remoteName, Branch: branch, Force: force, Auth: outgit.AuthConfig{Username: username, Password: password, SSHKey: sshKey}}); err != nil {
						return err
					}
				}
				if remoteName == "" {
					remoteName = "origin"
				}
				argv := []string{"push"}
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
			if !quiet {
				fmt.Fprintln(cmd.OutOrStdout(), result.Message)
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&force, "force", "f", false, "Force push (replaces remote history)")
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
			}
			if len(args) > 1 {
				branch = args[1]
			}
			result, err := outgit.Pull(outgit.PullOptions{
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
			if err != nil {
				return err
			}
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
	var create, force, quiet, detach bool
	cmd := &cobra.Command{
		Use:   "checkout <branch> | -b|-B <branch> [<start-point>] | -- <file>",
		Short: "Switch branches, detach at a revision, or restore a file from the index",
		Long: `Switch branches, detach at a revision, or restore a file from the index.

Local work is kept. A checkout that would overwrite staged, unstaged or
untracked work is refused and changes nothing.`,
		Args: func(cmd *cobra.Command, args []string) error {
			if (create || force) && cmd.ArgsLenAtDash() < 0 {
				return cobra.RangeArgs(1, 2)(cmd, args)
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		Example: `  bashy git checkout -- file.txt     # restore staged content
  bashy git checkout main
  bashy git checkout -b feature-x      # create and switch
  bashy git checkout -B feature-x      # create/reset and switch
  bashy git checkout -b fix-y main     # create at a start point and switch
  bashy git checkout <commit-sha>      # detached HEAD
  bashy git checkout -q --detach <rev> # detached, no output`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.ArgsLenAtDash() == 0 {
				if create || force || detach {
					return fmt.Errorf("checkout: omit -b, -B and --detach when restoring a file")
				}
				res, err := gitExecOrExternal(cmd.Context(), ".", []string{"checkout", "--", args[0]}, false)
				if err != nil {
					return err
				}
				return renderGitResult(cmd, res)
			}
			if create && force {
				return fmt.Errorf("checkout: -b and -B are mutually exclusive")
			}
			if detach && (create || force) {
				return fmt.Errorf("checkout: --detach cannot combine with -b/-B")
			}
			if detach {
				// Detaching at a revision is the existing bare-rev
				// path. Detaching at a branch NAME would silently
				// switch attached instead — the native checkout has
				// no detach-at-branch form, so refuse by name.
				if res, err := outgit.Exec(cmd.Context(), ".", []string{"rev-parse", "--verify", "refs/heads/" + args[0]}); err == nil && res.ExitCode == 0 {
					return fmt.Errorf("checkout: --detach at branch %q is not served by the native checkout (detach at a revision, or use a host git)", args[0])
				}
			}
			var argv []string
			if quiet {
				argv = append(argv, "-q")
			}
			if create {
				argv = append(argv, "-b")
			} else if force {
				argv = append(argv, "-B")
			}
			argv = append(argv, args...)
			res, err := outgit.CheckoutArgs(".", argv)
			if errors.Is(err, outgit.ErrUnsupported) {
				res, err = gitExecOrExternal(cmd.Context(), ".", append([]string{"checkout"}, argv...), false)
			}
			if err != nil {
				return err
			}
			return renderGitResult(cmd, res)
		},
	}
	cmd.Flags().BoolVarP(&create, "branch", "b", false, "Create the branch before switching")
	cmd.Flags().BoolVarP(&force, "force-branch", "B", false, "Create or reset the branch before switching")
	cmd.Flags().BoolVarP(&quiet, "quiet", "q", false, "Suppress the result line")
	cmd.Flags().BoolVar(&detach, "detach", false, "Detach HEAD at a revision (branch names refused: no native detach-at-branch)")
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
				if arg == "--help" || arg == "-h" {
					return cmd.Help()
				}
				if strings.HasPrefix(arg, "-") {
					res, err := gitExecOrExternal(cmd.Context(), ".", append([]string{"diff"}, args...), true)
					if err != nil {
						return err
					}
					return renderGitResult(cmd, res)
				}
			}
			// Native commit-to-commit patch mode serves ONLY:
			//   - exactly two revisions (revA revB), when revB is not a path
			//   - exactly one two-dot range (A..B, NOT A...B)
			// Everything else (single rev like HEAD/main, A...B, rev + path,
			// 3+ args) goes to gitExecOrExternal (host git or loud refusal,
			// never a wrong or empty diff).
			if len(args) > 0 {
				var revA, revB string
				useNative := false
				switch len(args) {
				case 1:
					if !strings.Contains(args[0], "...") {
						if a, b, ok := strings.Cut(args[0], ".."); ok && a != "" && b != "" && !strings.Contains(b, "..") {
							revA, revB, useNative = a, b, true
						}
					}
				case 2:
					if !strings.Contains(args[0], "..") && !strings.Contains(args[1], "..") {
						if _, statErr := os.Stat(args[1]); os.IsNotExist(statErr) {
							revA, revB, useNative = args[0], args[1], true
						}
					}
				}
				if useNative {
					patch, err := outgit.DiffCommits(findGitHere().root, revA, revB)
					if err != nil {
						return err
					}
					fmt.Fprint(cmd.OutOrStdout(), patch)
					return nil
				}
				res, err := gitExecOrExternal(cmd.Context(), ".", append([]string{"diff"}, args...), true)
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
			// -C DIR is `awd DIR -- bashy git ...`: one chdir
			// mechanism for every verb, not a git-private copy.
			dispatchExit(gitAwdRun(gitAwdArgs(bashySelfPath(), dirs, stripped)))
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
		if hasGitConfigOverride(rest) {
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
	res, err := gitExecOrExternal(context.Background(), ".", argv, false)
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
