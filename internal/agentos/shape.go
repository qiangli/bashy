package agentos

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/coopauth"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/social"
	"github.com/qiangli/yoke/pkg/webconsole"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type shapeCLIRequest struct {
	BaseRevision, Patch string
	PatchMetadata       shape.PatchMetadata
	// Caller and Owner are set only by authenticated in-process surfaces.
	Caller *shape.Caller
	// Source is the wish's trigger (shape wish --source KIND:REF, local only).
	Source                                                                       shape.Source
	Owner                                                                        string
	PreviewArgs                                                                  []string
	IncidentKind, IncidentPath                                                   string
	Verb, App, ID, Request, From, User, Actor, Agent, Story, Todo, Page, Element string
	// Test is the story's own test command for a source wish (shape wish src/REPO --test CMD).
	Test, Rework                     string
	Remote, CookieFile, Console      string
	Reproduction, Expected, Evidence string
	To                               []string
	All, Preview, Repair             bool
	Contract                         []string
	// MaxBytes bounds a ledger read (shape.Bound).
	MaxBytes int
	// Client is the calling client of a gateway call, recorded on every
	// decision line the call writes (set by the gateway's typed tools).
	Client string
	// Level and ForUser are the `shape autonomy` operand and the one
	// represented user it applies to (empty: the whole app).
	Level, ForUser string
	// PreviewAppRoute marks a preview for a remote caller reached through
	// the outpost app route; PreviewBase is that route's public base, or
	// nil when the base could not be determined. Never infer local versus
	// remote from an empty base: PreviewAppRoute carries that fact.
	PreviewAppRoute bool
	PreviewBase     *url.URL
	// PreviewUnreachable, when set on an app-route preview, is why the
	// caller has no preview address; the result carries it as the note
	// and has no url (Sprint 840: never an address the caller cannot open).
	PreviewUnreachable string
}

type shapeCLIOptions struct {
	User, Actor, Agent, Remote, CookieFile, Console string
	JSON                                            bool
}

var shapeAuthoredActor = bus.ResolveAuthoredActor
var shapeCLIExecute = executeShapeCLI

func bashyShapeCmd() *cobra.Command {
	var o shapeCLIOptions
	cmd := &cobra.Command{Use: "shape", Short: shapeHelpShort, SilenceUsage: true, SilenceErrors: true}
	cmd.PersistentFlags().StringVar(&o.User, "user", "", "principal whose app version is selected (default BASHY_PRINCIPAL)")
	cmd.PersistentFlags().StringVar(&o.User, "principal", "", "alias for --user")
	cmd.PersistentFlags().StringVar(&o.Actor, "as", "", "accountable caller, checked against the current session")
	cmd.PersistentFlags().StringVar(&o.Agent, "agent", "", "shaping agent as tool:model")
	cmd.PersistentFlags().StringVar(&o.Remote, "remote", "", "authenticated console URL; local mode calls the shaping service directly")
	cmd.PersistentFlags().StringVar(&o.CookieFile, "cookie-file", "", "file containing the paired bashy_console session cookie value (remote only)")
	cmd.PersistentFlags().StringVar(&o.Console, "console", fmt.Sprintf("http://127.0.0.1:%d", webconsole.DefaultPort), "console URL for opening a local web preview")
	cmd.PersistentFlags().BoolVar(&o.JSON, "json", false, "emit JSON results")
	for _, spec := range []struct {
		verb, use, short string
		min, max         int
	}{
		{"status", "status [APP | --all]", "Inspect the active version and candidates", 1, 1},
		{"wish", "wish TARGET [REQUEST]", "Shape an app (or import with --from), or open a local PR for src/SELECTOR such as src/yoke", 1, 2},
		{"show", "show APP ID", "Inspect a candidate", 2, 2},
		{"diff", "diff APP ID", "Show the candidate patch", 2, 2},
		{"verify", "verify APP ID", "Run the trusted verifier", 2, 2},
		{"preview", "preview APP ID [-- ARGS...]", "Preview an isolated candidate", 2, -1},
		{"spec-review", "spec-review APP ID", "Owner: mark a candidate's spec change reviewed so it is graded against its own spec", 2, 2},
		{"accept-db", "accept-db APP ID", "Person who may approve: accept a candidate's irreversible database migration change for this one revision", 2, 2},
		{"approve", "approve APP ID", "Verify again and activate explicitly", 2, 2},
		{"reject", "reject APP ID", "Discard a candidate without activation", 2, 2},
		{"suggest", "suggest APP", "Suggest requests for the current app", 1, 1},
		{"incident", "incident APP [MESSAGE]", "List incidents or report a problem", 1, 2},
		{"history", "history APP", "List the selected principal's versions", 1, 1},
		{"ledger", "ledger APP", "Show why the app was shaped: attempts grouped by problem", 1, 1},
		{"undo", "undo APP", "Restore the previous version through the trusted gate", 1, 1},
		{"restore", "restore APP REV", "Restore a version through the trusted gate", 2, 2},
		{"release", "release APP REV", "Name a release through the existing source rules", 2, 2},
		{"offer", "offer APP REV", "Offer a released version to other principals", 2, 2},
		{"adopt", "adopt APP OFFER", "Preview or adopt an offering through the trusted gate", 2, 2},
		{"submit", "submit APP REV", "Submit an approved version through existing review gates", 2, 2},
	} {
		spec := spec
		var from, story, todo, page, element, source, incidentKind, incidentPath, incidentID, storyTest, rework string
		var reproduction, expected, evidence string
		var to, contract []string
		var all, preview, repair bool
		var maxBytes int
		var base string
		checkArgs := cobra.RangeArgs(spec.min, spec.max)
		if spec.max < 0 {
			checkArgs = cobra.MinimumNArgs(spec.min)
		}
		sub := &cobra.Command{Use: spec.use, Short: spec.short, Args: checkArgs}
		if spec.verb == "status" {
			sub.Flags().BoolVar(&all, "all", false, "inspect shaping across all registered apps")
			sub.Args = func(cmd *cobra.Command, args []string) error {
				if (all && len(args) == 0) || (!all && len(args) == 1) {
					return nil
				}
				return errors.New("shape: status needs APP or --all, not both; run bashy shape status --help")
			}
		}
		if spec.verb == "wish" {
			sub.Flags().StringVar(&from, "from", "", "import a hand-made workspace into an isolated candidate")
			sub.Flags().StringVar(&story, "story", "", "link an existing story")
			sub.Flags().StringVar(&todo, "todo", "", "link an existing todo")
			sub.Flags().StringVar(&storyTest, "test", "", "for src/SELECTOR: the story's own test command, run after the repository gate and recorded on the proposal")
			sub.Flags().StringVar(&rework, "rework", "", "for src/SELECTOR: send open proposal ID back to its author with a rework note")
			sub.Flags().StringVar(&source, "source", "", "what triggered the wish, as KIND:REF (human, incident, feed, schedule, genie); unattended sources obey `shape auto` (local only)")
			sub.Flags().StringVar(&page, "page", "", "request's app page context")
			sub.Flags().StringVar(&element, "element", "", "request's element context")
			sub.Flags().StringVar(&reproduction, "reproduction", "", "defect report: how to reproduce")
			sub.Flags().StringVar(&expected, "expected", "", "defect report: expected behavior")
			sub.Flags().StringVar(&evidence, "evidence", "", "defect report: observed evidence")
		}
		if spec.verb == "ledger" {
			sub.Flags().StringVar(&base, "base", "", "view the ledger as of this revision; later attempts are marked, not hidden")
			sub.Flags().IntVar(&maxBytes, "max-bytes", 0, "bound the output for a small context (0: 8 KiB, negative: everything)")
		}
		if spec.verb == "submit" {
			sub.Flags().StringVar(&story, "story", "", "link submission to an existing story")
		}
		if spec.verb == "incident" {
			sub.Flags().StringVar(&incidentKind, "kind", "script", "reported failure kind: script or asset")
			sub.Flags().StringVar(&incidentPath, "path", "/", "app path where the failure occurred")
			sub.Flags().StringVar(&incidentID, "id", "", "inspect one incident instead of listing")
		}
		if spec.verb == "suggest" {
			sub.Flags().StringVar(&page, "page", "/", "app page context")
		}
		if spec.verb == "offer" {
			sub.Flags().StringSliceVar(&to, "to", nil, "eligible principals")
			sub.Flags().BoolVar(&all, "all", false, "offer to all principals")
		}
		if spec.verb == "adopt" {
			sub.Flags().BoolVar(&preview, "preview", false, "preview without activating")
		}
		if spec.verb == "release" {
			sub.Flags().BoolVar(&repair, "repair", false, "declare a repair")
			sub.Flags().StringSliceVar(&contract, "contract", nil, "explicitly approved contract removals")
		}
		sub.RunE = func(c *cobra.Command, args []string) error {
			app := ""
			if len(args) > 0 {
				app = args[0]
			}
			r := shapeCLIRequest{Verb: spec.verb, App: app, From: from, Agent: o.Agent, Story: story, Todo: todo, Test: storyTest, Rework: rework, Page: page, Element: element, Reproduction: reproduction, Expected: expected, Evidence: evidence, Remote: o.Remote, CookieFile: o.CookieFile, Console: o.Console, To: to, All: all, Preview: preview, Repair: repair, Contract: contract}
			r.IncidentKind, r.IncidentPath = incidentKind, incidentPath
			if spec.verb == "preview" && len(args) > 2 {
				r.PreviewArgs = append([]string(nil), args[2:]...)
			}
			if spec.verb == "incident" {
				r.ID = incidentID
			}
			if spec.verb == "ledger" {
				r.ID, r.MaxBytes = base, maxBytes
			}
			if !all || spec.verb != "status" {
				target, err := gatewayShapeApp(r.App)
				if err != nil {
					return fmt.Errorf("shape: %w", err)
				}
				r.App = target
			}
			if len(args) > 1 {
				if r.Verb == "wish" || r.Verb == "incident" {
					r.Request = args[1]
				} else {
					r.ID = args[1]
				}
			}
			if spec.verb == "incident" && r.ID != "" && r.Request != "" {
				return errors.New("shape: incident --id cannot be combined with a new report")
			}
			if story != "" && todo != "" {
				return errors.New("shape: --story and --todo are mutually exclusive")
			}
			if r.Verb == "wish" && r.Rework != "" && r.From != "" {
				return errors.New("shape: --rework and --from cannot be combined; run bashy shape wish src/REPO --rework ID NOTE")
			}
			if r.Verb == "wish" && r.From == "" && r.Rework == "" && strings.TrimSpace(r.Request) == "" {
				return errors.New("shape: wish needs REQUEST or --from WORKSPACE")
			}
			if source != "" {
				if o.Remote != "" {
					return errors.New("shape: --source is local only; a remote wish takes its source from the console")
				}
				kind, ref, _ := strings.Cut(source, ":")
				r.Source = shape.Source{Kind: strings.TrimSpace(kind), Ref: strings.TrimSpace(ref)}
				if r.Source.Kind == "" {
					return errors.New("shape: --source wants KIND:REF")
				}
				if err := r.Source.Validate(); err != nil {
					return err
				}
			}
			if o.Remote != "" {
				if o.User != "" || o.Actor != "" {
					return errors.New("shape: remote identity comes from the authenticated console session; --user/--principal/--as cannot override it")
				}
			} else {
				r.User = strings.TrimSpace(o.User)
				if r.User == "" {
					r.User = strings.TrimSpace(os.Getenv("BASHY_PRINCIPAL"))
				}
				allStatus := spec.verb == "status" && all
				if r.User == "" && allStatus {
					// Today reads this same owner profile with profile show --json.
					profile, _ := social.CircleStorageProfile(c.Context())
					r.User = strings.TrimSpace(profile.ID)
				}
				if r.User == "" && (allStatus || strings.HasPrefix(r.App, shapeSrcPrefix)) {
					// The host owner line, as the gateway's owner tier records it,
					// so a proposal verified from Duet/Dots is approved by the
					// approval conductor's CLI line under the same principal.
					if r.User = siteHostOwnerLine(); r.User == "" {
						r.User = coopauth.SystemUser()
					}
				}
				if r.User == "" {
					if allStatus {
						return errors.New("shape: needs --user or BASHY_PRINCIPAL. Run bashy shape status --all --user PRINCIPAL or set BASHY_PRINCIPAL before bashy ui push --default")
					}
					return shapePrincipalError(c, args)
				}
				var err error
				r.Actor, err = shapeAuthoredActor(o.Actor)
				if err != nil {
					return err
				}
			}
			result, err := shapeCLIExecute(c.Context(), r)
			if result != nil {
				if outErr := writeShapeResult(c.OutOrStdout(), result, o.JSON); outErr != nil {
					return outErr
				}
				// A first build command is read before approving, so it is
				// also said in words, beside the record and not inside it.
				if note := shapeBuildNote(result); note != "" && !o.JSON {
					fmt.Fprintln(c.ErrOrStderr(), note)
				}
			}
			if err == nil && spec.verb == "status" && !all && !o.JSON && o.Remote == "" && !strings.HasPrefix(r.App, shapeSrcPrefix) {
				fmt.Fprintln(c.OutOrStdout(), shapePromotionStatusLine(c.Context(), r.App))
			}
			return err
		}
		cmd.AddCommand(sub)
	}
	addShapePromotionCmds(cmd, &o)
	addShapeScopeCmd(cmd, &o)
	cmd.AddCommand(readingCommand(&o))
	addShapeAutoCmd(cmd, &o)
	addShapeAutonomyCmd(cmd, &o)
	addShapePageCmds(cmd, &o)
	return cmd
}

func writeShapeResult(w io.Writer, result any, asJSON bool) error {
	if status, ok := result.(shape.AllStatus); ok && !asJSON {
		var text strings.Builder
		if len(status.Apps) == 0 {
			text.WriteString("no shaping in flight")
		}
		for _, app := range status.Apps {
			if app.Error != "" {
				fmt.Fprintf(&text, "%s: %s\n", app.App, app.Error)
				continue
			}
			fmt.Fprintf(&text, "%s: active %s\n", app.App, app.Active)
			for _, candidate := range app.Candidates {
				fmt.Fprintf(&text, "  %s %s: %s\n", candidate.ID, candidate.State, strings.Join(strings.Fields(candidate.Wish), " "))
			}
		}
		result = strings.TrimSuffix(text.String(), "\n")
	}
	if l, ok := result.(shape.Ledger); ok && !asJSON {
		result = l.Text()
	}
	if c, ok := result.(shape.Candidate); ok && !asJSON {
		if c.DatabaseChange != nil {
			fmt.Fprintln(w, c.DatabaseChange.Message)
		} else if c.DatabaseScope != "" {
			fmt.Fprintf(w, "no recognized database change flagged (%s)\n", c.DatabaseScope)
		}
	}
	if text, ok := result.(string); ok && !asJSON {
		_, err := fmt.Fprintln(w, text)
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(result)
}

// shapeBuildNote is what a candidate result says about an added build command:
// the recorded command, or why Approve is not offered. The service escapes and
// cuts both.
func shapeBuildNote(result any) string {
	switch c := result.(type) {
	case shape.Candidate:
		return c.BuildLine + c.ApproveBlocked
	case map[string]any: // a remote console's answer
		line, _ := c["build_line"].(string)
		blocked, _ := c["approve_blocked"].(string)
		return line + blocked
	}
	return ""
}

func runShape(args []string) int {
	cmd := bashyShapeCmd()
	setCobraArgs(cmd, args)
	if err := cmd.Execute(); err != nil {
		if errors.Is(err, errShapePending) {
			return 3
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// Suggest an explicit principal; never select an approval identity for the caller.
func shapePrincipalError(c *cobra.Command, args []string) error {
	principal := coopauth.SystemUser()
	if strings.TrimSpace(principal) == "" {
		principal = "PRINCIPAL"
	}
	words := []string{"bashy"}
	path := strings.Fields(c.CommandPath())
	if len(path) > 0 && path[0] == "bashy" {
		path = path[1:]
	}
	words = append(words, path...)
	c.Flags().Visit(func(f *pflag.Flag) {
		if f.Name == "user" || f.Name == "principal" {
			return
		}
		if slice, ok := f.Value.(pflag.SliceValue); ok {
			for _, value := range slice.GetSlice() {
				words = append(words, "--"+f.Name+"="+shellQuote(value))
			}
		} else {
			words = append(words, "--"+f.Name+"="+shellQuote(f.Value.String()))
		}
	})
	words = append(words, "--user", shellQuote(principal), "--")
	for _, arg := range args {
		words = append(words, shellQuote(arg))
	}
	return fmt.Errorf("shape: needs --user or BASHY_PRINCIPAL. Choose the person whose app you are shaping (use the same name as browser pairing); to use this computer's login name, run: %s", strings.Join(words, " "))
}
