package agentos

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	coopauth "github.com/qiangli/yoke/pkg/coopauth"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/spf13/cobra"
)

// addShapeAutonomyCmd mounts `bashy shape autonomy APP [observe|approve|auto|unset]`:
// the owner-only autonomy level of a shaped app (Sprint 767 D9). No level
// argument reads the level in force. The rules live in yoke/pkg/shape
// (SetLevel); this is only the command line, so an agent never raises its
// own level here: the owner session check is the same one `shape scope` uses.
func addShapeAutonomyCmd(parent *cobra.Command, o *shapeCLIOptions) {
	var forUser string
	cmd := &cobra.Command{
		Use:   "autonomy APP [observe|approve|auto|unset]",
		Short: "Set or read the autonomy level of a shaped app (owner only; unset = approve)",
		Args:  cobra.RangeArgs(1, 2),
	}
	cmd.Flags().StringVar(&forUser, "for", "", "one represented user (default: the whole app)")
	cmd.RunE = func(c *cobra.Command, args []string) error {
		app, err := shapeAppLookup(args[0])
		if err != nil {
			return err
		}
		svc, err := shapePromotionService(args[0])
		if err != nil {
			return err
		}
		out := c.OutOrStdout()
		if len(args) == 1 {
			level, err := svc.Level(shape.Candidate{RepresentedUser: forUser})
			if err != nil {
				return err
			}
			if level == "" {
				level = "unset"
			}
			return writeShapeAutonomy(out, o.JSON, app.Name, forUser, level, false)
		}
		if err := shapeScopeOwner(app, o); err != nil {
			return fmt.Errorf("shape autonomy: %w", err)
		}
		level := args[1]
		if level == "unset" {
			level = ""
		}
		principal := strings.TrimSpace(os.Getenv("BASHY_PRINCIPAL"))
		if principal == "" || principal == coopauth.SystemUser() {
			if owner := strings.TrimSpace(app.Owner); owner != "" {
				principal = owner
			} else {
				principal = shape.HostPrincipal
			}
		}
		caller := shape.Caller{Principal: principal, Actor: principal, RepresentedUser: principal, Tier: "owner"}
		if err := svc.SetLevel(caller, forUser, level); err != nil {
			return err
		}
		return writeShapeAutonomy(out, o.JSON, app.Name, forUser, args[1], true)
	}
	parent.AddCommand(cmd)
}

// writeShapeAutonomy prints the level read or set. --json applies to both
// forms: a set used to print text even with --json (Sprint 840 team row 7).
func writeShapeAutonomy(out io.Writer, asJSON bool, app, forUser, level string, set bool) error {
	if asJSON {
		v := map[string]any{"app": app, "user": forUser, "level": level}
		if set {
			v["set"] = true
		}
		return json.NewEncoder(out).Encode(v)
	}
	if set {
		_, err := fmt.Fprintf(out, "%s: autonomy %s\n", app, level)
		return err
	}
	_, err := fmt.Fprintf(out, "%s: %s\n", app, level)
	return err
}
