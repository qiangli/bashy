package agentos

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	outgit "github.com/qiangli/yoke/git"
)

// Parity verbs for `bashy git` beyond the original clone→push set:
// merge, merge-base, rev-list, config, tag, reset, rm, ls-files,
// blame, grep. Each is a thin cobra wrapper over the matching
// coreutils/git function — keep logic out of this file.

func gitMergeCmd() *cobra.Command {
	var (
		noFF    bool
		ffOnly  bool
		message string
	)
	cmd := &cobra.Command{
		Use:   "merge <branch|tag|commit>",
		Short: "Merge a ref into the current branch (fast-forward only)",
		Args:  cobra.ExactArgs(1),
		Example: `  bashy git merge feature-x
  bashy git merge --no-ff feature-x -m "Merge feature-x"`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if ffOnly && noFF {
				return fmt.Errorf("git merge: --ff-only and --no-ff are mutually exclusive")
			}
			result, err := outgit.Merge(outgit.MergeOptions{
				Ref:     args[0],
				NoFF:    noFF,
				Message: message,
			})
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), result.Message)
			return nil
		},
	}
	cmd.Flags().BoolVar(&noFF, "no-ff", false, "Record a merge commit even when fast-forward is possible")
	// Without --no-ff merge only fast-forwards, so --ff-only is the default.
	cmd.Flags().BoolVar(&ffOnly, "ff-only", false, "Refuse anything but a fast-forward (the default here)")
	cmd.Flags().StringVarP(&message, "message", "m", "", "Merge commit message (with --no-ff)")
	return cmd
}

func gitMergeBaseCmd(external *bool) *cobra.Command {
	return gitEngineCmd("merge-base", "Print the best common ancestor of two commits (--is-ancestor tests ancestry)", "  bashy git merge-base main feature-x\n  bashy git merge-base --is-ancestor A B", external, nil)
}

func gitRevListCmd(external *bool) *cobra.Command {
	return gitEngineCmd("rev-list", "List (or --count) commits reachable from a revision", "  bashy git rev-list --count HEAD\n  bashy git rev-list main..feature-x", external, nil)
}

func gitConfigCmd() *cobra.Command {
	var (
		global, local, system bool
		file                  string
		unset                 bool
		get                   bool
		getAll                bool
		getRegexp             bool
		list                  bool
	)
	cmd := &cobra.Command{
		Use:   "config [flags] <key> [value]",
		Short: "Get or set configuration (user.name, user.email, …)",
		Args:  cobra.RangeArgs(0, 2),
		Example: `  bashy git config user.name
  bashy git config user.name "Alice Example"
  bashy git config --global user.email alice@example.com
  bashy git config --unset user.name
  bashy git config --global --get-all credential.https://github.com.helper
  bashy git config -f .gitmodules --get-regexp '^submodule\..*\.path$'`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if file != "" {
				if unset {
					return fmt.Errorf("git config: --unset with -f/--file is not served natively; retry with: bashy git --external=true config -f %s --unset %s", file, strings.Join(args, " "))
				}
				if len(args) > 1 {
					return fmt.Errorf("git config: writing to -f/--file is not served natively; retry with: bashy git --external=true config -f %s %s", file, strings.Join(args, " "))
				}
				argv := []string{"config", "-f", file}
				switch {
				case list:
					argv = append(argv, "--list")
				case getRegexp:
					argv = append(argv, "--get-regexp")
				case getAll:
					argv = append(argv, "--get-all")
				case get:
					argv = append(argv, "--get")
				}
				argv = append(argv, args...)
				res, err := outgit.Exec(cmd.Context(), ".", argv)
				if err != nil {
					return err
				}
				cmd.SilenceErrors = true
				return renderGitResult(cmd, res)
			}
			if list || getRegexp {
				return fmt.Errorf("git config: --list and --get-regexp are served natively with -f/--file FILE; pass -f FILE or --external=true")
			}
			if len(args) == 0 {
				return fmt.Errorf("git config: missing key")
			}
			key := args[0]
			if (get || getAll) && (get && getAll || unset || len(args) != 1) {
				return fmt.Errorf("git config: use --get or --get-all with one key and no value")
			}
			if len(args) == 1 && !unset {
				argv := []string{"config"}
				switch {
				case global:
					argv = append(argv, "--global")
				case local:
					argv = append(argv, "--local")
				case system:
					argv = append(argv, "--system")
				}
				if getAll {
					argv = append(argv, "--get-all")
				}
				res, err := outgit.Exec(cmd.Context(), ".", append(argv, key))
				if err != nil {
					return err
				}
				cmd.SilenceErrors = true
				return renderGitResult(cmd, res)
			}
			if local || system {
				return fmt.Errorf("git config: --local and --system support reads only, use --get <key>")
			}
			value := ""
			if len(args) == 2 {
				value = args[1]
			}
			_, err := outgit.ConfigSet("", key, value, global, unset)
			if err != nil {
				return err
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&global, "global", false, "Read/write the user-global config file instead of the repo's")
	cmd.Flags().BoolVar(&local, "local", false, "Read only the repository config")
	cmd.Flags().BoolVar(&system, "system", false, "Read only the system config")
	cmd.Flags().StringVarP(&file, "file", "f", "", "Use the given config file instead of the repository config")
	cmd.MarkFlagsMutuallyExclusive("global", "local", "system", "file")
	cmd.Flags().BoolVar(&unset, "unset", false, "Remove the key")
	cmd.Flags().BoolVar(&get, "get", false, "Read the key's value (the same as giving only the key)")
	cmd.Flags().BoolVar(&getAll, "get-all", false, "Read every value of a multi-valued key, one per line (system, global, then local; only the global file with --global)")
	cmd.Flags().BoolVar(&getRegexp, "get-regexp", false, "Match keys against a regular expression")
	cmd.Flags().BoolVarP(&list, "list", "l", false, "List all variables set in the config file")
	return cmd
}

func gitTagCmd() *cobra.Command {
	var (
		annotate bool
		message  string
		del      bool
		list     string
		sortKeys []string
	)
	cmd := &cobra.Command{
		Use:   "tag [name] [commit]",
		Short: "List, create, or delete tags",
		Args:  cobra.MaximumNArgs(2),
		Example: `  bashy git tag                       # list
  bashy git tag -l 'v1.*'             # list matching
  bashy git tag v1.2.3                # lightweight tag at HEAD
  bashy git tag -a v1.2.3 -m "Release 1.2.3" abc1234
  bashy git tag -d v1.2.3             # delete`,
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			if len(args) == 0 || cmd.Flags().Changed("list") {
				tags, err := listGitTags(list, sortKeys)
				if err != nil {
					return err
				}
				for _, t := range tags {
					fmt.Fprintln(out, t)
				}
				return nil
			}
			if del {
				result, err := outgit.TagDelete("", args[0])
				if err != nil {
					return err
				}
				fmt.Fprintln(out, result.Message)
				return nil
			}
			commit := ""
			if len(args) > 1 {
				commit = args[1]
			}
			_, err := outgit.TagCreate(outgit.TagOptions{
				Name:     args[0],
				Commit:   commit,
				Message:  message,
				Annotate: annotate,
			})
			if err != nil {
				return err
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&annotate, "annotate", "a", false, "Create an annotated tag")
	cmd.Flags().StringVarP(&message, "message", "m", "", "Tag message (implies annotated)")
	cmd.Flags().BoolVarP(&del, "delete", "d", false, "Delete the named tag")
	cmd.Flags().StringVarP(&list, "list", "l", "", "List tags matching a glob pattern")
	cmd.Flags().Lookup("list").NoOptDefVal = "*"
	cmd.Flags().StringArrayVar(&sortKeys, "sort", nil, "Sort listed tags by refname, version:refname (v:refname), creatordate, taggerdate, or committerdate (repeatable, last key primary, prefix - for descending)")
	return cmd
}

func gitResetCmd() *cobra.Command {
	var (
		soft  bool
		mixed bool
		hard  bool
	)
	cmd := &cobra.Command{
		Use:   "reset [--soft|--mixed|--hard] [commit]",
		Short: "Reset HEAD (and optionally index + working tree) to a commit",
		Long: `Reset the current branch to a commit. --soft moves HEAD only,
--mixed (default) also resets the index, --hard also resets the
working tree.

Caveat vs. real git: --hard additionally deletes untracked files
(a go-git behavior). Stash-equivalents don't exist here — move
anything precious out of the tree first.`,
		Args: cobra.MaximumNArgs(1),
		Example: `  bashy git reset                  # unstage everything
  bashy git reset --hard HEAD~1    # drop the last commit`,
		RunE: func(cmd *cobra.Command, args []string) error {
			mode := outgit.ResetMixed
			set := 0
			if soft {
				mode = outgit.ResetSoft
				set++
			}
			if mixed {
				mode = outgit.ResetMixed
				set++
			}
			if hard {
				mode = outgit.ResetHard
				set++
			}
			if set > 1 {
				return fmt.Errorf("reset: --soft, --mixed, and --hard are mutually exclusive")
			}
			commit := ""
			if len(args) > 0 {
				commit = args[0]
			}
			result, err := outgit.Reset(outgit.ResetOpts{Mode: mode, Commit: commit})
			if err != nil {
				return err
			}
			if hard || (!soft && !mixed && len(args) == 0) {
				fmt.Fprintln(cmd.OutOrStdout(), result.Message)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&soft, "soft", false, "Move HEAD only")
	cmd.Flags().BoolVar(&mixed, "mixed", false, "Move HEAD and reset the index (default)")
	cmd.Flags().BoolVar(&hard, "hard", false, "Move HEAD, reset index and working tree (also removes untracked files)")
	return cmd
}

func gitRmCmd() *cobra.Command {
	var (
		cached    bool
		recursive bool
	)
	cmd := &cobra.Command{
		Use:   "rm <path>...",
		Short: "Remove files from the index and working tree",
		Args:  cobra.MinimumNArgs(1),
		Example: `  bashy git rm old.txt
  bashy git rm --cached secret.env    # untrack, keep on disk
  bashy git rm -r build/`,
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := outgit.Rm(outgit.RmOptions{
				Paths:     args,
				Cached:    cached,
				Recursive: recursive,
			})
			if err != nil {
				return err
			}
			if !cached {
				fmt.Fprintln(cmd.OutOrStdout(), result.Message)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&cached, "cached", false, "Remove from the index only; keep the working-tree file")
	cmd.Flags().BoolVarP(&recursive, "recursive", "r", false, "Allow recursive removal of directories")
	return cmd
}

// gitLsFilesCmd forwards its argv to the engine verbatim: ls-files output
// feeds decisions, so it is byte-identical to host git or a loud decline.
func gitLsFilesCmd(external *bool) *cobra.Command {
	return &cobra.Command{
		Use:   "ls-files",
		Short: "List index files (-m modified, -d deleted, -o --exclude-standard untracked, -s stage)",
		Example: `  bashy git ls-files
  bashy git ls-files -m
  bashy git ls-files -o --exclude-standard`,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			selected, rest, err := splitGitExternal(args)
			if err != nil {
				return err
			}
			if selected {
				*external = true
			}
			for _, arg := range rest {
				if arg == "--help" || arg == "-h" {
					return cmd.Help()
				}
			}
			res, err := gitExecOrExternal(cmd.Context(), ".", append([]string{"ls-files"}, rest...), *external)
			if err != nil {
				return err
			}
			return renderGitResult(cmd, res)
		},
	}
}

func gitBlameCmd(external *bool) *cobra.Command {
	return gitEngineCmd("blame", "Annotate file lines with the commit that last changed them", "  bashy git blame README.md", external, nil)
}

func gitGrepCmd(external *bool) *cobra.Command {
	return gitEngineCmd("grep", "Search tracked files for a pattern", "  bashy git grep -n TODO\n  bashy git grep -l needle", external, nil)
}
