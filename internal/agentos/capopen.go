// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"fmt"
	"strings"

	"github.com/qiangli/bash/interp"
	"github.com/qiangli/yoke/pkg/policy/advice"
)

// An effect cap (@guard, @effects, the gateway's) governs everything a call
// does. auditHandler applies it to dispatched commands; these two apply it to
// what the shell does without dispatching one: opening a file, and calling an
// imported Go package.

func currentCap(ctx context.Context) (advice.Cap, bool) {
	if c, ok := advice.CapFrom(ctx); ok {
		return c, true
	}
	if g, present, err := GatewayCapFromEnv(nil); err == nil && present {
		return g.Cap, true
	}
	return advice.Cap{}, false
}

func capOpenCheck(ctx context.Context, path string, flag int) error {
	cap, ok := currentCap(ctx)
	if !ok || autopilotFrom(ctx) != nil { // autopilot asks at its own open boundary
		return nil
	}
	over := cap.Exceeded(advice.OpenEffects(path, flag))
	if len(over) == 0 {
		return nil
	}
	need := strings.Join(over, ",")
	return &interp.OpenDenied{Status: capDeniedStatus, Reason: fmt.Sprintf(
		"%s: denied by the effect cap %s: opening it needs %s; declare %s in @effects/@guard to allow it", path, cap, need, need)}
}

func capNativeCheck(ctx context.Context, name string) error {
	cap, ok := currentCap(ctx)
	if !ok {
		return nil
	}
	effects := advice.NativeEffects(name)
	if effects == nil {
		effects, _ = advice.VouchFrom(ctx)
	}
	over := cap.Exceeded(effects)
	if len(over) == 0 {
		return nil
	}
	return &interp.OpenDenied{Status: capDeniedStatus, Reason: fmt.Sprintf(
		"%s: denied by the effect cap %s: its effects are unknown to bashy; run it inside an @effects(\"...\") function that declares what it does", name, cap)}
}
