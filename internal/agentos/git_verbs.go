package agentos

import (
	"errors"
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
	return gitNativeWriteCmd("merge", "Merge a branch, tag, or commit")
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
		add                   bool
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
			if add {
				// The line that a refusal for another owner's folder names.
				if !global || len(args) != 2 || !strings.EqualFold(args[0], "safe.directory") || unset || get || getAll || getRegexp || list {
					return fmt.Errorf("%w. Only bashy git config --global --add safe.directory FOLDER adds a value", outgit.ErrNeedsExternal([]string{"config", "--add"}))
				}
				res, err := outgit.Exec(cmd.Context(), ".", []string{"config", "--global", "--add", args[0], args[1]})
				if err != nil {
					return err
				}
				cmd.SilenceErrors = true
				return renderGitResult(cmd, res)
			}
			if file != "" {
				if unset {
					return outgit.ErrNeedsExternal([]string{"config", "--unset", "-f", "--file"})
				}
				if len(args) > 1 {
					return outgit.ErrNeedsExternal([]string{"config", "-f", "--file"})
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
				return fmt.Errorf("%w. Use bashy git config -f FILE with --list or --get-regexp", outgit.ErrNeedsExternal([]string{"config", "--list", "--get-regexp"}))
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
			if unset && len(args) != 1 {
				return outgit.ErrUnsupported
			}
			if system {
				return outgit.ErrNeedsExternal([]string{"config", "--system"})
			}
			if local {
				return fmt.Errorf("%w. Omit --local for repository writes, for example bashy git config user.name NAME", outgit.ErrNeedsExternal([]string{"config", "--local"}))
			}
			value := ""
			if len(args) == 2 {
				value = args[1]
			}
			_, err := outgit.ConfigSet(findGitHere().root, key, value, global, unset)
			if errors.Is(err, outgit.ErrConfigLock) {
				return renderGitResult(cmd, &outgit.ExecResult{ExitCode: 255, Stderr: err.Error() + "\n"})
			}
			if errors.Is(err, outgit.ErrConfigUnset) {
				return renderGitResult(cmd, &outgit.ExecResult{ExitCode: 5})
			}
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
	cmd.Flags().BoolVar(&add, "add", false, "With --global: add a folder to safe.directory, keeping those that are there")
	cmd.Flags().BoolVar(&get, "get", false, "Read the key's value (the same as giving only the key)")
	cmd.Flags().BoolVar(&getAll, "get-all", false, "Read every value of a multi-valued key, one per line (system, global, then local; only the global file with --global)")
	cmd.Flags().BoolVar(&getRegexp, "get-regexp", false, "Match keys against a regular expression")
	cmd.Flags().BoolVarP(&list, "list", "l", false, "List all variables set in the config file")
	return cmd
}

func gitTagCmd() *cobra.Command {
	cmd := gitNativeWriteCmd("tag", "List, create, or delete tags")
	cmd.Example = "  bashy git tag -n1\n  bashy git tag -a v1.2.3 -m Release"
	native := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		var sortKeys []string
		var rest []string
		for i := 0; i < len(args); i++ {
			if args[i] == "-m" || args[i] == "--message" || args[i] == "--" {
				return native(cmd, args)
			}
			if key, ok := strings.CutPrefix(args[i], "--sort="); ok {
				sortKeys = append(sortKeys, key)
			} else if args[i] == "--sort" && i+1 < len(args) {
				i++
				sortKeys = append(sortKeys, args[i])
			} else {
				rest = append(rest, args[i])
			}
		}
		if len(sortKeys) == 0 {
			return native(cmd, args)
		}
		var pattern string
		switch {
		case len(rest) == 0:
		case len(rest) == 1 && (rest[0] == "--list" || rest[0] == "-l"):
		case len(rest) == 1 && strings.HasPrefix(rest[0], "--list="):
			pattern = strings.TrimPrefix(rest[0], "--list=")
		case len(rest) == 2 && (rest[0] == "--list" || rest[0] == "-l"):
			pattern = rest[1]
			if strings.HasPrefix(pattern, "-") {
				return outgit.ErrUnsupported
			}
		default:
			return outgit.ErrUnsupported
		}
		tags, err := listGitTags(pattern, sortKeys)
		if err != nil {
			return err
		}
		for _, tag := range tags {
			fmt.Fprintln(cmd.OutOrStdout(), tag)
		}
		return nil
	}
	return cmd
}

func gitResetCmd() *cobra.Command {
	return gitNativeWriteCmd("reset", "Reset HEAD or unstage selected paths")
}

// gitRmCmd forwards its argv to the engine, which refuses to delete changed
// files without -f and takes paths from the current directory, as git does.
func gitRmCmd(external *bool) *cobra.Command {
	return gitEngineCmd("rm", "Remove files from the index and working tree",
		"  bashy git rm old.txt\n  bashy git rm --cached secret.env    # untrack, keep on disk\n  bashy git rm -r build/", external, nil)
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
				if arg == "--" {
					break
				}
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
