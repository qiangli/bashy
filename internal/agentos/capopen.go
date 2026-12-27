// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"fmt"
	"strings"

	"github.com/qiangli/bash/interp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/policy/advice"
)

// An effect cap (@guard, @effects, the gateway's) governs everything a call
// does. auditHandler applies it to dispatched commands; these two apply it to
// what the shell does without dispatching one: opening a file, and calling an
// imported Go package.

// currentCap is what is allowed here: the call's cap and the gateway's, never
// one instead of the other, as gatewayCapMiddleware does for commands.
func currentCap(ctx context.Context) (advice.Cap, bool) {
	c, capped := advice.CapFrom(ctx)
	if g, present, err := GatewayCapFromEnv(nil); err == nil && present {
		if capped {
			return c.Intersect(g.Cap), true
		}
		return g.Cap, true
	}
	return c, capped
}

// effectsUndeclared is what a fence row reports for a verb it knows nothing
// about, unlike a verb with no effects, which has none to govern.
const effectsUndeclared = "undeclared"

// callVouch is what @effects says about code bashy does not know. Under a
// gateway cap it counts for nothing, as it does for unknown commands there:
// the script cannot vouch for itself to the caller that limited it.
func callVouch(ctx context.Context) []string {
	if _, present, _ := GatewayCapFromEnv(nil); present {
		return nil
	}
	v, _ := advice.VouchFrom(ctx)
	return v
}

// capFix is how a refusal ends. A cap that came from outside is not the
// script's to widen.
func capFix(fix string) string {
	if _, present, _ := GatewayCapFromEnv(nil); present {
		return "ask the caller to widen the gateway cap"
	}
	return fix
}

// capUnknown is the refusal of code nobody described.
func capUnknown(cap advice.Cap) string {
	return fmt.Sprintf("not run: this call is limited to %s and bashy does not know what this code does; %s",
		cap, capFix(`if you wrote it, declare what it does with @effects("...") on the function that calls it`))
}

func capOpenCheck(ctx context.Context, path string, flag int) error {
	if err := writesOpenCheck(ctx, path, flag); err != nil {
		return err
	}
	cap, ok := currentCap(ctx)
	if !ok || autopilotFrom(ctx) != nil { // autopilot asks at its own open boundary
		return nil
	}
	over := cap.Exceeded(advice.OpenEffects(path, flag))
	if len(over) == 0 {
		return nil
	}
	tried := "WRITE to this file refused, nothing changed"
	if over[0] == atlas.EffNet {
		tried = "network connection refused"
	}
	noteLimitOver(ctx, advice.OpenEffects(path, flag))
	return &interp.OpenDenied{Status: capDeniedStatus, Reason: fmt.Sprintf("%s: %s: this call is limited to %s; %s",
		path, tried, cap, capFix("if you wrote the script and it should do this, add "+strings.Join(over, ",")+" to its @guard or @effects"))}
}

func capNativeCheck(ctx context.Context, name string) error {
	if len(runClaims) > 0 && !onlyReads(advice.NativeEffects(name)) {
		return writesRefusal(ctx, name)
	}
	cap, ok := currentCap(ctx)
	if !ok {
		return nil
	}
	effects := advice.NativeEffects(name)
	if effects == nil {
		effects = callVouch(ctx)
	}
	if len(cap.Exceeded(effects)) == 0 {
		return nil
	}
	noteLimitOver(ctx, effects)
	return &interp.OpenDenied{Status: capDeniedStatus, Reason: name + ": " + capUnknown(cap)}
}

// capExecCheck judges what nohup and setsid are about to start. They start it
// outside bashy's own handlers, so a call that is contained, limited in
// resources, or waiting for a person's answer cannot allow them at all.
func capExecCheck(ctx context.Context, args []string) error {
	_, contained := containScopeFrom(ctx)
	_, limited := limitScopeFrom(ctx)
	_, confirmed := confirmStateFrom(ctx)
	if contained || limited || confirmed || len(runClaims) > 0 || autopilotFrom(ctx) != nil {
		if len(runClaims) > 0 {
			countLimitStop(ctx)
		}
		return &interp.OpenDenied{Status: capDeniedStatus, Reason: args[0] +
			": not started: it would run outside the limits of this call; run it without nohup or setsid"}
	}
	cap, ok := currentCap(ctx)
	if !ok {
		return nil
	}
	// Both start the file PATH names, also when the shell has the tool itself.
	r := readerFor(ctx)
	var over []string
	if guard, guarded := advice.CapFrom(ctx); guarded && !gatewayOrigin(ctx) {
		effects := effectsForCtx(ctx, args)
		if r.startsAnother(args[0]) || onlyReads(effects) && effectsFor(args[0]) != nil && !systemReads(args) {
			effects = callVouch(ctx)
		}
		if over = guard.Exceeded(effects); len(over) > 0 {
			noteLimitOver(ctx, effects)
		}
	}
	if _, present, _ := GatewayCapFromEnv(nil); present && len(over) == 0 {
		over = cap.Exceeded(r.effects(args, 0, true))
	}
	if len(over) == 0 {
		return nil
	}
	return &interp.OpenDenied{Status: capDeniedStatus, Reason: fmt.Sprintf("%s: not started: this call is limited to %s and it needs %s; %s",
		args[0], cap, strings.Join(over, ","), capFix("if you wrote the script and it should do this, say so in its @guard or @effects"))}
}
