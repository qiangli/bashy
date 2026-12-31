// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/hostauth"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/steward"
)

// A-177, A-178: a yes for a steward that stopped puts the new one on the seat,
// under its own name. While the old one runs there is no question at all.
func TestStewardAskReplacesAStoppedSteward(t *testing.T) {
	for _, tc := range []string{"stopped", "hold not over", "supervisor runs"} {
		isolatedStewardFleet(t)
		hermeticStewardEnv(t)
		privateStewardRegistry(t)
		t.Setenv("BASHY_ASK_DIR", t.TempDir())
		t.Setenv(ask.PersonProofEnv, "none")
		const member = "test-candidate"
		spawned := stubStewardLaunch(t, member)
		since := time.Now()
		if tc != "hold not over" {
			since = since.Add(-3 * time.Hour)
		}
		old := steward.Self()
		old.Name, old.Episode = "session-old", "ep-old"
		setup, err := openHostStewardStore(steward.WithVerifier(stewardAppVerifier{typed: "0"}))
		if err != nil {
			t.Fatal(err)
		}
		grant, err := setup.Authorize(t.Context(), steward.GrantRequest{Action: steward.ActionClaim, Grantee: old, Actor: "operator", Reason: "fixture", Attended: true}, since)
		if err != nil {
			t.Fatal(err)
		}
		before, err := setup.Claim(t.Context(), old, steward.SeatRequest{GrantID: grant.ID, Attended: true, Intent: "fixture"}, since)
		if err != nil {
			t.Fatal(err)
		}
		want := ""
		switch tc {
		case "hold not over":
			want = "keeps the seat until " + since.Add(steward.TTL).Local().Format("15:04")
		case "supervisor runs":
			want = "bashy steward stop"
			if err := saveStewardSession(&stewardSession{Agent: "old-member", SupervisorPID: os.Getpid()}); err != nil {
				t.Fatal(err)
			}
		}
		cmd := newStewardStartCmd()
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		cmd.SetArgs([]string{"--agent", member, "--ask"})
		err = cmd.ExecuteContext(t.Context())
		pending, _ := ask.PendingNeeds()
		if want != "" {
			if err == nil || !strings.Contains(err.Error(), want) || len(pending) != 0 {
				t.Fatalf("%s: a question nobody can carry out: %v, %d filed", tc, err, len(pending))
			}
			continue
		}
		if err != nil || len(pending) != 1 {
			t.Fatalf("not filed: %v %d", err, len(pending))
		}
		var q struct {
			Binding, Action string
			Authority       steward.Authority
		}
		if err := json.Unmarshal([]byte(pending[0].Approval.Need.Refs[0]), &q); err != nil {
			t.Fatal(err)
		}
		owner, err := hostauth.CurrentUser()
		if err != nil {
			t.Fatal(err)
		}
		change := meet.StewardConditionalChange{Agent: member, Binding: q.Binding, Action: q.Action, Authority: q.Authority, Origin: "page-sign-in:audit-id", RequestID: pending[0].ID, Owner: owner, ExpiresAt: time.Now().Add(time.Minute)}
		vacant := change
		vacant.Action = "claim the vacant steward seat"
		if _, err := (execStewardHost{}).ChangeConditional(t.Context(), vacant, ""); err == nil || *spawned != 0 {
			t.Fatal("a question about a vacant seat replaced a holder")
		}
		if _, err := (execStewardHost{}).ChangeConditional(t.Context(), change, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := (execStewardHost{}).ChangeConditional(t.Context(), change, ""); err == nil {
			t.Fatal("one yes started two")
		}
		after, err := setup.Status(time.Now())
		if err != nil || after.Authority.Holder.Name != member || after.Authority.Epoch != before.Authority.Epoch+1 || *spawned != 1 {
			t.Fatalf("%+v spawned=%d %v", after.Authority, *spawned, err)
		}
	}
}
