package agentos

import (
	"fmt"
	"os"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"

	"github.com/qiangli/yoke/pkg/src"
)

// Full dependency revisions are needed by src fetch: Go's module build info
// carries only the 12-character pseudo-version suffix. Keep these in step
// with go.mod; the version check below fails closed after an unpaired bump.
//
// A fork published under an upstream module path also names that path
// (replaces) and the module's directory inside the repo (subdir), which
// `self build --local` needs to point the replace at the local clone.
type srcModulePin struct{ module, commit, replaces, subdir string }

var srcModulePins = map[string]srcModulePin{
	"yoke":      {"github.com/qiangli/yoke", "290823a104cc2af382ea9c9514a816ba9e5dc93e", "", ""},
	"coreutils": {"github.com/qiangli/coreutils", "757e8d186cd6e006999d7b13c6b24b728a422afa", "", ""},
	// The existing src protocol names the shell repository "sh".
	"sh":          {"github.com/qiangli/bash", "b4ef522fb7abc1cab68129057c0128572534408c", "", ""},
	"filebrowser": {"github.com/qiangli/filebrowser-quantum/backend", "40f3c84d55a9bfac36a126246e794b8aec676f0f", "github.com/gtsteffaniak/filebrowser/backend", "backend"},
}

func srcPinnedCommit(repo string) (string, error) {
	if repo == "bashy" || repo == "github.com/qiangli/bashy" || repo == "github.com/dhnt/bashy" {
		return src.ReleaseCommit(), nil
	}
	if repo == "managed" || repo == "posix-provider" {
		return "unknown", nil // each external has its own independent pin
	}
	if repo == src.RegisteredRepo {
		// A registered command is a file of its own, not a linked module:
		// its history is the file's, so there is no release pin to report.
		return "registered (see the source file's own history)", nil
	}
	pin, ok := srcModulePins[repo]
	if !ok {
		for _, candidate := range srcModulePins {
			checkout := strings.TrimSuffix(candidate.module, "/"+candidate.subdir)
			if repo == checkout {
				pin, ok = candidate, true
				break
			}
		}
	}
	if !ok {
		return "", nil // managed externals and providers have their own pins
	}
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "", fmt.Errorf("src: cannot read module versions for %s", repo)
	}
	for _, dep := range bi.Deps {
		for mod := dep; mod != nil; mod = mod.Replace {
			if mod.Path != pin.module {
				continue
			}
			if !strings.HasSuffix(mod.Version, "-"+pin.commit[:12]) {
				return "", fmt.Errorf("src: %s pin is out of sync with the linked module version %s", repo, mod.Version)
			}
			return pin.commit, nil
		}
	}
	return "", fmt.Errorf("src: %s module is absent from this build", repo)
}

// bashySrcCmd is the `bashy src` tree: yoke's pkg/src rod plus bashy's own
// run-local dispatcher verb (see src_local.go). Both the front-door mount
// and the cobra schema use this constructor so they never diverge.
func bashySrcCmd() *cobra.Command {
	cmd := src.NewSrcCmd()
	cmd.AddCommand(newSrcRunCmd(), newSrcPathCmd())
	// Yoke has one release stamp. Pick the linked repository's own pin after
	// Cobra has decoded the arguments, including flags before the repo name.
	for _, sub := range cmd.Commands() {
		switch sub.Name() {
		case "show", "fetch":
			next := sub.RunE
			sub.RunE = func(cmd *cobra.Command, args []string) error {
				if os.Getenv("BASHY_SRC_COMMIT") != "" || (cmd.Name() == "fetch" && cmd.Flags().Changed("from")) {
					return next(cmd, args)
				}
				repo := "yoke"
				if len(args) > 0 {
					repo = args[0]
				}
				if cmd.Name() == "show" {
					repo, _, _ = src.Source(repo)
				}
				pin, err := srcPinnedCommit(repo)
				if err != nil {
					return err
				}
				if pin != "" {
					if err := os.Setenv("BASHY_SRC_COMMIT", pin); err != nil {
						return err
					}
					defer os.Unsetenv("BASHY_SRC_COMMIT")
				}
				return next(cmd, args)
			}
		}
	}
	return cmd
}

// newSrcPathCmd lets Bash# adapters use the same resolver as Go callers.
func newSrcPathCmd() *cobra.Command {
	var source string
	cmd := &cobra.Command{
		Use:   "path <repo>",
		Short: "Print the managed checkout path without fetching",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var dir string
			var err error
			if source == "" {
				dir, err = src.CheckoutDestination("", args[0])
			} else {
				dir, err = src.RequireManagedCheckout("", args[0], source)
			}
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), dir)
			return err
		},
	}
	cmd.Flags().StringVar(&source, "source", "", "Require this registered source to match the checkout")
	return cmd
}

func runSrc(args []string) int {
	cmd := bashySrcCmd()
	setCobraArgs(cmd, args)
	if err := cmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
