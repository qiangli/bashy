// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/qiangli/bash/pathconv"
	"github.com/spf13/cobra"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/src"
)

// newAppRefreshFileCmd is `bashy app refresh-file NAME PATH`: a release that
// changes one file of an installed app brings it to the base and to every
// version in use. refresh-base reaches the base only.
func newAppRefreshFileCmd() *cobra.Command {
	var source string
	var asJSON bool
	var f src.ShippedFile
	cmd := &cobra.Command{
		Use:   "refresh-file NAME PATH --source FILE --was SHA256...",
		Short: "bring one shipped file of an installed app up to date, in its base and in every version in use",
		Long: `Replace PATH in the app's base and in every version in use with FILE.
A copy is replaced when it is one of the earlier shipped versions named by --was.
A copy somebody changed stops the command and nothing is written, unless --replace is given.
Every version keeps its other files and can be undone. App data is not touched.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			f.Path = args[1]
			res, err := refreshAppFile(args[0], pathconv.ToOS("", source), f)
			if err != nil {
				return err
			}
			if asJSON {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(res)
			}
			if len(res.Replaced) == 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "%s: %s is current\n", args[0], f.Path)
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %s updated from this release (%s); undo keeps the former version\n",
				args[0], f.Path, strings.Join(res.Replaced, ", "))
			return nil
		},
	}
	cmd.Flags().StringVar(&source, "source", "", "file holding the new content")
	cmd.Flags().StringSliceVar(&f.Was, "was", nil, "sha256 of an earlier shipped version (repeatable)")
	cmd.Flags().BoolVar(&f.Replace, "replace", false, "also replace a copy somebody changed")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the result as JSON")
	_ = cmd.MarkFlagRequired("source")
	return cmd
}

func refreshAppFile(name, source string, f src.ShippedFile) (src.ShippedFileResult, error) {
	var none src.ShippedFileResult
	app, ok := fleet.New().App(name)
	if !ok || !app.IsShaped() {
		return none, fmt.Errorf("%q is not a registered shaped app. Run bashy app list to see the registered apps", name)
	}
	var err error
	if f.Data, err = os.ReadFile(source); err != nil {
		return none, fmt.Errorf("cannot read --source: %w. Pass the file holding the new content", err)
	}
	res, err := src.ReplaceShippedFile(src.Home(), app.Name, f)
	if err != nil && len(res.Changed) > 0 && !f.Replace {
		return res, fmt.Errorf("%w. To replace it and keep the changed copy for undo, run the command again with --replace", err)
	}
	return res, err
}
