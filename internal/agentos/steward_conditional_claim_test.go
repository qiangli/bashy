package agentos

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/steward"
)

func TestStewardConditionalClaim(t *testing.T) {
	for _, tc := range []string{"success", "binding", "stale", "expired", "action", "occupied"} {
		t.Run(tc, func(t *testing.T) {
			privateStewardRegistry(t)
			st, err := openHostStewardStore()
			if err != nil {
				t.Fatal(err)
			}
			before, err := st.Status(time.Now())
			if err != nil {
				t.Fatal(err)
			}
			change := meet.StewardConditionalChange{Agent: "member", Binding: "tool:model", Action: "claim the vacant steward seat", Authority: before.Authority, Origin: "page-sign-in", RequestID: "request-exact"}
			candidate := stewardCandidate{Name: "member", Binding: "tool:model"}
			expiry := time.Now().Add(time.Minute)
			switch tc {
			case "binding":
				candidate.Binding = "other"
			case "stale":
				change.Authority.Epoch++
			case "expired":
				expiry = time.Now().Add(-time.Second)
			case "action":
				change.Action = "takeover"
			case "occupied":
				change.Authority.Vacant = false
			}
			acquire := conditionalStewardAcquire(context.Background(), change, expiry, "owner")
			epoch, err := acquire(candidate)
			if tc != "success" {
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
			if _, err := conditionalStewardAcquire(context.Background(), change, expiry, "owner")(candidate); err == nil {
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
