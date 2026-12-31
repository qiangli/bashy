// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/qiangli/yoke/pkg/hostauth"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/principal"
	"github.com/qiangli/yoke/pkg/steward"
)

// conditionalStewardAcquire is only for an answer authenticated in this process.
// expires is the original question's expiry, not the capability's expiry.
func conditionalStewardAcquire(ctx context.Context, change meet.StewardConditionalChange, expires time.Time, actor string) func(stewardCandidate) (uint64, error) {
	// Snapshot pointer-bearing authority fields before retaining the approved change.
	if change.Authority.TakenOverFrom != nil {
		p := *change.Authority.TakenOverFrom
		change.Authority.TakenOverFrom = &p
	}
	if change.Authority.Authz != nil {
		// Vacant authority should not carry a tenure authorization. Refuse rather
		// than retain an object which a caller could subsequently mutate.
		return func(stewardCandidate) (uint64, error) { return 0, fmt.Errorf("invalid vacant authority") }
	}
	var mu sync.Mutex
	used := false
	return func(candidate stewardCandidate) (uint64, error) {
		mu.Lock()
		defer mu.Unlock()
		if used {
			return 0, fmt.Errorf("steward question already used; ask again")
		}
		used = true
		owner, ownerErr := hostauth.CurrentUser()
		originID := ""
		for _, prefix := range []string{"page-sign-in:", "paired-phone:"} {
			if strings.HasPrefix(change.Origin, prefix) {
				originID = strings.TrimSpace(strings.TrimPrefix(change.Origin, prefix))
			}
		}
		if ctx == nil || ownerErr != nil || owner == "" || actor != owner || change.Owner != owner || !expires.Equal(change.ExpiresAt) || originID == "" || strings.TrimSpace(actor) == "" || strings.TrimSpace(change.Agent) == "" || strings.TrimSpace(change.Binding) == "" || strings.TrimSpace(change.RequestID) == "" || change.Action != "claim the vacant steward seat" || !change.Authority.Vacant || expires.IsZero() || !time.Now().Before(expires) || candidate.Name != change.Agent || candidate.Binding != change.Binding {
			return 0, fmt.Errorf("steward question invalid, expired, or changed; ask again")
		}
		who := steward.Self()
		audit, err := json.Marshal(struct {
			RequestID string `json:"request_id"`
			Member    string `json:"member"`
			Binding   string `json:"binding"`
			Action    string `json:"action"`
		}{change.RequestID, change.Agent, change.Binding, change.Action})
		if err != nil {
			return 0, err
		}
		verifier := &conditionalClaimVerifier{change: change, expires: expires, actor: strings.TrimSpace(actor), who: who, audit: string(audit)}
		st, err := openHostStewardStore(steward.WithVerifier(verifier))
		if err != nil {
			return 0, err
		}
		g, err := st.Authorize(ctx, steward.GrantRequest{Action: steward.ActionClaim, Grantee: who, Actor: verifier.actor, Reason: verifier.audit}, time.Now())
		if err != nil {
			return 0, err
		}
		view, err := st.Claim(ctx, who, steward.SeatRequest{GrantID: g.ID, Intent: "conditional steward start: " + change.Agent}, time.Now())
		if err != nil {
			return 0, err
		}
		return view.Authority.Epoch, nil
	}
}

type conditionalClaimVerifier struct {
	change  meet.StewardConditionalChange
	expires time.Time
	actor   string
	who     principal.Ref
	audit   string
	mint    *steward.Capability
}

func (*conditionalClaimVerifier) Name() string { return "steward-conditional-answer" }
func (v *conditionalClaimVerifier) VerifyCapability(ctx context.Context, c steward.Capability) (steward.Attestation, error) {
	if err := ctx.Err(); err != nil {
		return steward.Attestation{}, err
	}
	if !time.Now().Before(v.expires) || c.Action != steward.ActionClaim || c.Actor != v.actor || c.Grantee != v.who || c.Reason != v.audit || c.FromEpoch != v.change.Authority.Epoch || !c.Seat.Authority.Vacant || !reflect.DeepEqual(c.Seat.Authority, v.change.Authority) || c.Nonce == "" {
		return steward.Attestation{}, fmt.Errorf("steward question expired or seat changed; ask again")
	}
	switch c.Phase {
	case steward.PhaseMint:
		if v.mint != nil {
			return steward.Attestation{}, fmt.Errorf("question already minted")
		}
		v.mint = &c
	case steward.PhaseConsume:
		if v.mint == nil || v.mint.Nonce != c.Nonce || v.mint.Scope != c.Scope || !v.mint.IssuedAt.Equal(c.IssuedAt) || !v.mint.ExpiresAt.Equal(c.ExpiresAt) || !reflect.DeepEqual(v.mint.Receipt, c.Receipt) {
			return steward.Attestation{}, fmt.Errorf("grant changed")
		}
		v.mint = nil
	default:
		return steward.Attestation{}, fmt.Errorf("unknown capability phase")
	}
	return steward.Attestation{Approved: true, Grade: steward.GradeVerified, Channel: v.change.Origin, Why: v.audit}, nil
}
