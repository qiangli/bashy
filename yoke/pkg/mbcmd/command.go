package mbcmd

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/qiangli/bashy/yoke/internal/commandcobra"
	"github.com/qiangli/bashy/yoke/internal/commswire"
	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/room"
	"github.com/qiangli/yoke/pkg/weave"
	"github.com/spf13/cobra"
)

func wireMessageBoard() {
	bus.FleetNames = func() []string {
		agents, _ := fleet.New().Agents()
		out := make([]string, 0, len(agents))
		for _, a := range agents {
			if n := strings.TrimSpace(a.Name); n != "" {
				out = append(out, n)
			}
		}
		return out
	}
	bus.FleetSelect = commswire.FleetSelectAudience
	bus.FleetResolveName = commswire.FleetResolveAgentName
	bus.DetectHarness = fleet.DetectTool
	// A native agent session (vendor CLI, no declared identity) gets an ad hoc
	// identity on this surface, so it can sign and be answered.
	bus.AdHocIdentity = true
	bus.CurrentSessionClaim = currentAgentSession
	bus.IsMainLineTool = isSteerToolName
	// Cross-host mail: without this `mb send name@host` never asks the roster.
	commswire.WireRemoteMail()
}

func currentAgentSession(agentName string) string {
	if agent, ok := fleet.New().Agent(agentName); ok {
		if tool, ok := fleet.New().Tool(agent.Tool); ok {
			return tool.CurrentSession()
		}
	}
	if id, isInst := bus.ExplicitInstanceID(agentName); isInst {
		if inst, err := fleet.NewInstanceStore("").Get(id); err == nil && inst.Active() {
			if raw := sessionFromInstanceCandidates(inst); raw != "" {
				return raw
			}
		}
	}
	if inst, found, err := bus.ResolveLiveInstanceByLabel(agentName); err == nil && found {
		if raw := sessionFromInstanceCandidates(inst); raw != "" {
			return raw
		}
	}
	if raw := sessionForBindingOrTool(agentName); raw != "" {
		return raw
	}
	return ""
}

func sessionFromInstanceCandidates(inst fleet.Instance) string {
	for _, candidate := range append([]string{inst.Label, inst.Family}, inst.Bindings...) {
		if raw := sessionForBindingOrTool(candidate); raw != "" {
			return raw
		}
	}
	return ""
}

func sessionForBindingOrTool(name string) string {
	toolName, _, _ := strings.Cut(strings.TrimSpace(name), ":")
	if tool, ok := fleet.New().Tool(toolName); ok {
		return tool.CurrentSession()
	}
	if tool, ok := fleet.New().Tool(bus.MainLineBase(name)); ok {
		return tool.CurrentSession()
	}
	return ""
}

func isSteerToolName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	t, ok := fleet.New().Tool(name)
	if !ok {
		return false
	}
	_, steer := t.SteerArgvPrefix("")
	return steer
}

func wrapAuthoredClaimErrors(cmd *cobra.Command) {
	for _, sub := range cmd.Commands() {
		orig := sub.RunE
		if orig == nil {
			continue
		}
		sub.RunE = func(c *cobra.Command, args []string) error {
			err := orig(c, args)
			if err == nil || !strings.Contains(err.Error(), "no matching live session claim") {
				return err
			}
			as, _ := c.Flags().GetString("as")
			if strings.TrimSpace(as) == "" {
				as, _ = c.Flags().GetString("from")
			}
			holderDetail := ""
			holderMode := ""
			holderPID := 0
			if canon := strings.TrimSpace(as); canon != "" {
				claimIDs := []string{room.AgentClaimID(canon), canon}
				if id, ok := bus.ExplicitInstanceID(canon); ok {
					claimIDs = append([]string{"instance:" + id}, claimIDs...)
				} else if inst, found, _ := bus.ResolveLiveInstanceByLabel(canon); found {
					claimIDs = append([]string{inst.ClaimID()}, claimIDs...)
				}
				for _, cid := range claimIDs {
					if card, live, ferr := room.Find(cid); ferr == nil && live {
						mode := strings.TrimSpace(card.Mode)
						if mode == "" {
							mode = "unknown"
						}
						holderMode = mode
						owner := card.OwnerPID
						if owner == 0 {
							owner = card.PID
						}
						holderPID = owner
						holderDetail = fmt.Sprintf(" holder: pid %d, mode %q, task %q, cwd %q, session %q", owner, mode, strings.TrimSpace(card.Task), strings.TrimSpace(card.Cwd), card.SessionClaim)
						break
					}
				}
			}
			if holderPID > 0 && holderMode != "" {
				hint := fmt.Sprintf("pid %d (%s) owns this seat; release it there or take explicitly", holderPID, holderMode)
				if holderMode == "foreman" {
					hint = fmt.Sprintf("foreman pid %d owns this seat; inspect with 'bashy foreman status' or release with 'bashy foreman pause'", holderPID)
				}
				return fmt.Errorf("%w (%s; %s)", err, holderDetail, hint)
			}
			return fmt.Errorf("%w; establish or refresh ownership in the SAME session (run `bashy inbox --as %s --peek`, `bashy inbox --as %s --watch`, or export BASHY_AGENT=%s when unclaimed)", err, as, as, as)
		}
	}
}

// Run executes the message-board command with standalone wiring.
func Run(args []string, stdout, stderr io.Writer) int {
	wireMessageBoard()
	cmd := bus.NewMessageBoardCmdWithSprintResolver(weave.ResolveSprintScopeByHandle)
	// The standalone adapter has its own process-local speaker. Resolve it
	// from ancestry before executing a verb. Cobra still serves help.
	cmd.PersistentPreRunE = func(*cobra.Command, []string) error {
		if _, _, err := bus.StampAdHocIdentity(); err != nil {
			return fmt.Errorf("%w\n%s", err, bus.AgentIDGuidance())
		}
		return nil
	}
	wrapAuthoredClaimErrors(cmd)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	return commandcobra.RunCobraArgs(cmd, args, "bashy mb:", func(err error) int {
		if errors.Is(err, bus.ErrAgentIDRequired) {
			return 2
		}
		var coded interface{ ExitCode() int }
		if errors.As(err, &coded) {
			return coded.ExitCode()
		}
		return bus.ExitCode(err)
	})
}
