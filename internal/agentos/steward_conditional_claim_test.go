package agentos

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/hostauth"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/steward"
)

func TestStewardConditionalClaim(t *testing.T) {
	for _, tc := range []string{"success", "phone", "binding", "stale", "expired", "action", "occupied", "owner", "origin", "expiry mismatch"} {
		t.Run(tc, func(t *testing.T) {
			hermeticStewardEnv(t)
			privateStewardRegistry(t)
			st, err := openHostStewardStore()
			if err != nil {
				t.Fatal(err)
			}
			before, err := st.Status(time.Now())
			if err != nil {
				t.Fatal(err)
			}
			owner, err := hostauth.CurrentUser()
			if err != nil {
				t.Fatal(err)
			}
			change := meet.StewardConditionalChange{Agent: "member", Binding: "tool:model", Action: "claim the vacant steward seat", Authority: before.Authority, Origin: "page-sign-in:audit-id", Owner: owner, RequestID: "request-exact"}
			candidate := stewardCandidate{Name: "member", Binding: "tool:model"}
			expiry := time.Now().Add(time.Minute)
			change.ExpiresAt = expiry
			switch tc {
			case "phone":
				change.Origin = "paired-phone:pair-id"
			case "owner":
				change.Owner = "someone-else"
			case "origin":
				change.Origin = "page-sign-in: "
			case "expiry mismatch":
				change.ExpiresAt = expiry.Add(time.Second)
			case "binding":
				candidate.Binding = "other"
			case "stale":
				change.Authority.Epoch++
			case "expired":
				expiry = time.Now().Add(-time.Second)
				change.ExpiresAt = expiry
			case "action":
				change.Action = "takeover"
			case "occupied":
				change.Authority.Vacant = false
			}
			acquire := conditionalStewardAcquire(context.Background(), change, expiry, owner)
			epoch, err := acquire(candidate)
			if tc != "success" && tc != "phone" {
				if err == nil || epoch != 0 {
					t.Fatalf("accepted %s: %d %v", tc, epoch, err)
				}
				after, e := st.Status(time.Now())
				if e != nil || after.Authority != before.Authority {
					t.Fatalf("seat changed: %+v %v", after, e)
				}
				return
			}
			if err != nil || epoch == 0 {
				t.Fatalf("claim: %d %v", epoch, err)
			}
			if _, err := acquire(candidate); err == nil {
				t.Fatal("replay accepted")
			}
			if _, err := conditionalStewardAcquire(context.Background(), change, expiry, owner)(candidate); err == nil {
				t.Fatal("recreated callback accepted the stale vacant question on an occupied seat")
			}
			rep, err := st.Replay()
			if err != nil {
				t.Fatal(err)
			}
			if len(rep.Entries) == 0 {
				t.Fatal("missing journal entry")
			}
			entry := rep.Entries[len(rep.Entries)-1]
			if entry.Authz == nil || entry.Authz.Action != steward.ActionClaim || entry.Authz.Attestation == nil || entry.Authz.Attestation.Channel != change.Origin {
				t.Fatalf("missing audit: %+v", entry.Authz)
			}
			for _, want := range []string{change.RequestID, change.Agent, change.Binding, change.Action} {
				if !strings.Contains(entry.Authz.Attestation.Why, want) {
					t.Fatalf("missing %q in %+v", want, entry.Authz.Attestation)
				}
			}
		})
	}
}

func TestConditionalStewardHostVacant(t *testing.T) {
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	spawned := stubStewardLaunch(t, "member")
	st, err := openHostStewardStore()
	if err != nil {
		t.Fatal(err)
	}
	before, err := st.Status(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	owner, err := hostauth.CurrentUser()
	if err != nil {
		t.Fatal(err)
	}
	sel, err := selectHostStewardAgent("member", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	change := meet.StewardConditionalChange{Agent: "member", Binding: sel.Chosen.Binding, Action: "claim the vacant steward seat", Authority: before.Authority, Origin: "page-sign-in:audit-id", RequestID: "request", Owner: owner, ExpiresAt: time.Now().Add(time.Minute)}
	host := execStewardHost{}
	if _, err := host.ChangeConditional(t.Context(), change, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := host.ChangeConditional(t.Context(), change, ""); err == nil {
		t.Fatal("duplicate accepted")
	}
	after, err := st.Status(time.Now())
	if err != nil || after.Authority.Vacant || after.Authority.Epoch != before.Authority.Epoch+1 || *spawned != 1 {
		t.Fatalf("authority=%+v spawned=%d err=%v", after.Authority, *spawned, err)
	}
}
