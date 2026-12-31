package agentos

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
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

func TestConditionalStewardHostRoomConfig(t *testing.T) {
	for _, tc := range []string{"existing", "absent", "stale", "occupied", "malformed"} {
		t.Run(tc, func(t *testing.T) {
			dir := hermeticStewardEnv(t)
			privateStewardRegistry(t)
			spawned := stubStewardLaunch(t, "member")
			path := filepath.Join(dir, "rooms.json")
			if tc != "absent" {
				writeTestRoomsJSON(t, dir, []meet.PermanentRoomConfig{{Name: "ops", Topic: "Operations", Agent: "ops-agent"}, {Name: "steward", Topic: "Custom", Agent: "old-agent", Band: 4}})
			}
			if tc == "malformed" {
				if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			beforeFile, _ := os.ReadFile(path)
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
			if tc == "stale" || tc == "occupied" {
				// Change the real store after the question was captured. A stale
				// vacant question must not acquire either a held or a new vacancy.
				setup, e := openHostStewardStore(steward.WithVerifier(stewardAppVerifier{typed: "0"}))
				if e != nil {
					t.Fatal(e)
				}
				holder := steward.Self()
				holder.Name = "other-member"
				grant, e := setup.Authorize(t.Context(), steward.GrantRequest{Action: steward.ActionClaim, Grantee: holder, Actor: "operator", Reason: "fixture seat", Attended: true}, time.Now())
				if e != nil {
					t.Fatal(e)
				}
				view, e := setup.Claim(t.Context(), holder, steward.SeatRequest{GrantID: grant.ID, Attended: true, Intent: "fixture seat"}, time.Now())
				if e != nil {
					t.Fatal(e)
				}
				if tc == "stale" {
					if e := setup.Release(holder, view.Authority.Epoch, "fixture release", time.Now()); e != nil {
						t.Fatal(e)
					}
				}
			}
			immediatelyBefore, err := st.Status(time.Now())
			if err != nil {
				t.Fatal(err)
			}
			_, err = (execStewardHost{}).ChangeConditional(t.Context(), change, "")
			if tc == "stale" || tc == "occupied" || tc == "malformed" {
				if err == nil {
					t.Fatal("expected refusal or persistence failure")
				}
				afterFile, e := os.ReadFile(path)
				if e != nil || !bytes.Equal(beforeFile, afterFile) {
					t.Fatalf("configuration changed: %s %v", afterFile, e)
				}
				if tc != "malformed" {
					after, e := st.Status(time.Now())
					if e != nil || after.Authority != immediatelyBefore.Authority || *spawned != 0 {
						t.Fatalf("refused start changed seat or launched: before=%+v after=%+v spawned=%d err=%v", immediatelyBefore.Authority, after.Authority, *spawned, e)
					}
				}
				if tc == "malformed" && (*spawned != 1 || !strings.Contains(err.Error(), "steward started")) {
					t.Fatalf("partial failure: spawned=%d err=%v", *spawned, err)
				}
				return
			}
			if err != nil || *spawned != 1 {
				t.Fatalf("start: spawned=%d err=%v", *spawned, err)
			}
			agent, err := configuredStewardAgent()
			if err != nil || agent != "member" {
				t.Fatalf("configured agent=%q err=%v", agent, err)
			}
			if tc == "existing" {
				rooms, err := meet.ConfiguredPermanentRooms()
				if err != nil {
					t.Fatal(err)
				}
				var ops, stewardRoom *meet.PermanentRoomConfig
				for i := range rooms {
					switch rooms[i].Name {
					case "ops":
						ops = &rooms[i]
					case "steward":
						stewardRoom = &rooms[i]
					}
				}
				if ops == nil || ops.Topic != "Operations" || ops.Agent != "ops-agent" || stewardRoom == nil || stewardRoom.Topic != "Custom" || stewardRoom.Band != 4 {
					t.Fatalf("rooms changed: ops=%+v steward=%+v", ops, stewardRoom)
				}
			}
		})
	}
}
