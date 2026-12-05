package startergate

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestNegatives(t *testing.T) {
	testNegatives(t, []string{"start-cap", "no-approval", "no-owner-delegation", "no-identity"})
}

func TestAnsweringNegatives(t *testing.T) {
	testNegatives(t, []string{"answering-no-delegation"})
}

func testNegatives(t *testing.T, mutations []string) {
	if os.Getenv("STARTER_GATE_MODE") != "seated" {
		t.Skip("workflow mutations require the isolated seated lane; native is preflight only")
	}
	for _, mutation := range mutations {
		t.Run(mutation, func(t *testing.T) {
			path := os.Getenv("STARTER_GATE_EVIDENCE") + "." + mutation + ".json"
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestGate$", "-test.v", "-test.timeout=15m")
			cmd.Env = append(os.Environ(), "STARTER_GATE_MUTATION="+mutation, "STARTER_GATE_EVIDENCE="+path)
			r := result{err: errors.New("validate the isolated container's negative evidence")}
			if os.Getenv("STARTER_GATE_NEGATIVES_READ_ONLY") != "1" {
				r = capture(cmd, nil)
			}
			if r.err == nil {
				t.Fatal("negative gate unexpectedly exited zero:", r.detail())
			}
			b, err := os.ReadFile(filepath.Clean(path))
			if err != nil {
				t.Fatal(err, r.detail())
			}
			var e evidence
			if err = json.Unmarshal(b, &e); err != nil || e.Result != "FAIL" {
				t.Fatalf("negative gate verdict was not FAIL: %v %s", err, b)
			}
			if e.Mutation != mutation || e.Mode != "seated" {
				t.Fatalf("wrong workflow evidence: mutation=%q mode=%q", e.Mutation, e.Mode)
			}
			want := "dispatch_zero_model"
			if mutation == "no-approval" {
				want = "after_change"
			}
			if mutation == "answering-no-delegation" {
				want = "harness_question_answering_on"
			}
			if mutation == "no-identity" || mutation == "no-owner-delegation" {
				want = "approval_by_genie"
			}
			found := false
			for _, c := range e.Cases {
				if c.Name == want && c.Status == "FAIL" {
					found = true
				} else if c.Status == "FAIL" {
					t.Fatalf("negative failed for an unrelated reason in %s:\n%s", c.Name, r.detail())
				}
			}
			if !found {
				t.Fatalf("expected failed case %s:\n%s", want, r.detail())
			}
			if mutation == "no-approval" {
				before := map[string]string{}
				after := map[string]string{}
				for _, j := range e.Judges["before"] {
					before[j.Name] = j.Status
				}
				for _, j := range e.Judges["after"] {
					after[j.Name] = j.Status
				}
				if len(before) == 0 || !reflect.DeepEqual(before, after) {
					t.Fatalf("after-check did not observe unchanged app: %+v", e.Judges["after"])
				}
			} else if mutation == "start-cap" && !strings.Contains(e.StartCapRefusal, "[start-cap-reached]") {
				t.Fatalf("start-cap negative failed without the required nonzero refusal: %s", r.detail())
			}
			if mutation == "answering-no-delegation" && (e.DelegationRefusal == "" || !e.Forwarded) {
				t.Fatal("missing refusal and forwarding evidence")
			}
			if mutation == "no-identity" && e.IdentityRefusal != "approval decision has no agent identity" {
				t.Fatal("identity mutation did not reach the attribution assertion")
			}
			if mutation == "no-owner-delegation" && (!e.OwnerApprovalPending || !strings.Contains(e.OwnerDelegationRefusal, "no delegation from") || !strings.Contains(e.OwnerDelegationRefusal, "bashy approve delegate --to "+directorIdentity+" --kind approval")) {
				t.Fatal("missing pending approval and owner-delegation refusal with cause and fix")
			}
			if mutation == "no-owner-delegation" {
				var decision struct {
					State    string          `json:"state"`
					Decision json.RawMessage `json:"decision"`
				}
				if err := json.Unmarshal([]byte(e.Decisions["approval"]), &decision); err != nil || decision.State != "pending" || (len(decision.Decision) != 0 && string(decision.Decision) != "null") {
					t.Fatal("stored approval evidence does not prove a pending, undecided request")
				}
			}
			t.Logf("%s gate verdict FAIL confirmed; evidence %s", mutation, path)
		})
	}
}
