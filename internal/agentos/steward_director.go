package agentos

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/principal"
	"github.com/qiangli/yoke/pkg/steward"
)

var (
	loadDirectorStewardSeat = func() (steward.View, error) {
		st, err := openHostStewardStore()
		if err != nil {
			return steward.View{}, err
		}
		return st.Status(time.Now())
	}
	runDirectorPassCommand = func(ctx context.Context, env []string, reader string) (string, error) {
		cmd := exec.CommandContext(ctx, bashySelfPath(), "meet", "director-pass", "--reader", reader)
		cmd.Env = env
		var output bytes.Buffer
		cmd.Stdout, cmd.Stderr = &output, &output
		err := cmd.Run()
		return output.String(), err
	}
)

// invokeDirectorInboxPass crosses the existing yoke/meet adapter boundary.
// That keeps Bashy's standalone build compatible with its released yoke pin
// while an umbrella delivery carries the new yoke and Bashy commits together.
func invokeDirectorInboxPass(ctx context.Context, reader string) (string, error) {
	sess, err := loadStewardSession()
	if err != nil {
		return "", fmt.Errorf("director pass: the steward session cannot be read: %w", err)
	}
	env, err := stewardDirectorPassEnv(os.Environ(), sess, reader)
	if err != nil {
		return "", err
	}
	return runDirectorPassCommand(ctx, env, reader)
}

// stewardDirectorPassEnv gives the director subprocess the identity of the
// steward tenure that launched it, never the identity of the shell that
// happened to start the supervisor. The session's fencing epoch binds the
// saved agent name to the live seat; an instance-held seat adds that instance
// UUID beside the agent name, as required by the shared caller resolver.
func stewardDirectorPassEnv(environ []string, sess *stewardSession, reader string) ([]string, error) {
	if sess == nil {
		return nil, fmt.Errorf("director pass: no steward session is recorded — start one with `bashy steward start`")
	}
	agent := strings.TrimSpace(sess.Agent)
	if agent == "" || !strings.EqualFold(agent, strings.TrimSpace(reader)) {
		return nil, fmt.Errorf("director pass: reader %q is not the recorded steward agent %q — stop the mismatched session with `bashy steward stop`, then start the intended agent", reader, agent)
	}
	if !sess.SeatHeld || sess.Epoch == 0 {
		return nil, fmt.Errorf("director pass: steward %s has no accountable seat tenure — stop the scratch session with `bashy steward stop`, acquire the seat, then run `bashy steward start --agent %s`", agent, agent)
	}

	view, err := loadDirectorStewardSeat()
	if err != nil {
		return nil, fmt.Errorf("director pass: cannot verify the steward seat for %s: %w — inspect it with `bashy steward status`", agent, err)
	}
	if view.Authority.Vacant {
		return nil, fmt.Errorf("director pass: steward session %s says it holds epoch %d, but the seat is vacant — stop it with `bashy steward stop`, acquire the seat, then run `bashy steward start --agent %s`", agent, sess.Epoch, agent)
	}
	if view.Authority.Epoch != sess.Epoch {
		return nil, fmt.Errorf("director pass: steward session %s holds epoch %d, but the seat is at epoch %d — stop the fenced session with `bashy steward stop`, then run `bashy steward start --agent %s`", agent, sess.Epoch, view.Authority.Epoch, agent)
	}
	if view.Liveness != steward.LivenessLive {
		return nil, fmt.Errorf("director pass: steward session %s does not hold a live seat (seat is %s) — inspect it with `bashy steward status`, then restart with `bashy steward start --agent %s`", agent, view.Liveness, agent)
	}

	holder := view.Authority.Holder
	instance := stewardHolderInstance(holder)
	if instance == "" && !strings.EqualFold(strings.TrimSpace(holder.Name), agent) {
		return nil, fmt.Errorf("director pass: steward session names %s, but epoch %d is held by %s — stop the mismatched session with `bashy steward stop`, then run `bashy steward start --agent %s`", agent, sess.Epoch, strings.TrimSpace(holder.Name), strings.TrimSpace(holder.Name))
	}

	env := clearDirectorIdentityEnv(environ)
	env = append(env, "BASHY_AGENT="+agent)
	if instance != "" {
		env = append(env, "BASHY_INSTANCE="+instance)
	}
	return env, nil
}

func stewardHolderInstance(holder principal.Ref) string {
	if id, err := fleet.ParseInstanceUUID(strings.TrimSpace(holder.Episode)); err == nil {
		return id
	}
	if holder.URN != "" {
		kind, name, _, err := principal.ParseURN(holder.URN)
		if err == nil && kind == principal.KindAgent {
			if id, err := fleet.ParseInstanceUUID(name); err == nil {
				return id
			}
		}
	}
	return ""
}

// clearDirectorIdentityEnv follows the same case-insensitive clearing rule as
// the agent caller resolver's tests. This matters on Windows, where inherited
// environment names are case-insensitive and a differently-cased duplicate
// would otherwise outrank the steward identity appended below.
func clearDirectorIdentityEnv(environ []string) []string {
	names := append([]string{
		"BASHY_AGENT", "BASHY_AGENT_ID", "BASHY_AGENT_BINDING", "BASHY_AGENT_MANIFEST", "BASHY_AGENT_MODEL",
		"BASHY_INSTANCE", "BASHY_INSTANCE_UUID", "BASHY_INSTANCE_FAMILY", "BASHY_INSTANCE_LABEL",
		"BASHY_PRINCIPAL", "BASHY_SESSION_CLAIM", "BASHY_EPISODE", "BASHY_PARENT_EPISODE",
		"WEAVE_AGENT", "WEAVE_CONDUCTOR", bus.AdHocIdentityEnv,
	}, fleet.MarkerEnvs()...)
	out := make([]string, 0, len(environ)+2)
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		inheritedIdentity := false
		for _, identityName := range names {
			if strings.EqualFold(name, identityName) {
				inheritedIdentity = true
				break
			}
		}
		if !inheritedIdentity {
			out = append(out, entry)
		}
	}
	return out
}
