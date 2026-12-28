// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/qiangli/bash/pathconv"
	ygit "github.com/qiangli/yoke/git"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/src"
)

// newAppRefreshBaseCmd is `bashy app refresh-base NAME --source DIR`: the
// command-line reach of fleet.SeedShapedSource for an app that is already
// registered. `app add` deliberately leaves an existing managed checkout
// alone, so a starter that gained files in a later release (a contract.bsh,
// a checks/ directory) never reached a host that registered the earlier
// one, and every verification there failed on the missing effect cap.
func newAppRefreshBaseCmd() *cobra.Command {
	var source string
	cmd := &cobra.Command{
		Use:   "refresh-base NAME --source DIR",
		Short: "move a registered shaped app's base to the tree in DIR; shaped revisions are kept",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// tasks.bsh passes its mktemp path, /c/... on Windows.
			before, after, err := refreshAppBase(args[0], pathconv.ToOS("", source))
			if err != nil {
				return err
			}
			if before == after {
				fmt.Fprintf(cmd.OutOrStdout(), "%s: base is current (%s)\n", args[0], after)
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: base refreshed (%s -> %s)\n", args[0], before, after)
			return nil
		},
	}
	cmd.Flags().StringVar(&source, "source", "", "directory holding the new base tree")
	_ = cmd.MarkFlagRequired("source")
	return cmd
}

// refreshAppBase moves the pristine base of the registered shaped app name
// to the tree under source and returns the base revision before and after.
// The two are equal when the base already holds exactly those files.
func refreshAppBase(name, source string) (before, after string, err error) {
	retry := fmt.Sprintf("bashy app refresh-base %s --source DIR", name)
	app, ok := fleet.New().App(name)
	if !ok {
		return "", "", fmt.Errorf("app %q is not registered. Run bashy app list to see the registered apps, then %s", name, retry)
	}
	if !app.IsShaped() {
		return "", "", fmt.Errorf("app %q is not a shaped app, so it has no base to refresh. Run bashy app show %s to inspect it", name, name)
	}
	if st, statErr := os.Stat(source); statErr != nil || !st.IsDir() {
		return "", "", fmt.Errorf("--source %s is not a readable directory. Pass the directory holding the new base tree: %s", source, retry)
	}
	if _, statErr := os.Stat(filepath.Join(source, ".git")); statErr == nil {
		return "", "", fmt.Errorf("--source %s is a git checkout; a base is a plain tree. Copy its files to a new directory and run %s", source, retry)
	}
	dir, err := src.ResolveLegacySource(src.Home(), app.Name, app.Source)
	if err != nil {
		return "", "", fmt.Errorf("cannot resolve app %q's managed checkout: %w. Run bashy app show %s to inspect it", name, err, name)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".git")); statErr != nil {
		return "", "", fmt.Errorf("app %q has no managed checkout at %s. Run bashy app add %s --type shaped --source DIR to import it", name, dir, name)
	}
	// A missing pristine branch is restored by the seed below; the base it
	// reports then counts as a change.
	before, _ = ygit.ResolveCommit(dir, "pristine")
	after, err = fleet.SeedShapedSource(dir, "Refresh "+name+" base from its shipped starter", func(root string) error {
		return os.CopyFS(root, os.DirFS(source))
	})
	if err != nil {
		return "", "", fmt.Errorf("cannot refresh app %q's base: %w. Check the tree under %s, then run %s", name, err, source, retry)
	}
	return before, after, nil
}
