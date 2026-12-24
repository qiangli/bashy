package startergate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/meet"
)

func (g *gate) harnessQuestion(t *testing.T) {
	g.runHarnessQuestion(t, false)
}

func (g *gate) harnessQuestionAnsweringOn(t *testing.T) {
	// Only the contractor's person opts in, using the shipped switch.
	g.cli(t, "b", "director", "--answering")
	defer g.cli(t, "b", "director", "--answering=false")
	g.runHarnessQuestion(t, true)
}

func (g *gate) runHarnessQuestion(t *testing.T, answering bool) {
	key := "question"
	if answering {
		key = "question_answering_on"
	}
	setting := g.cli(t, "b", "director", "--json")
	var config meet.DirectorConfig
	if err := json.Unmarshal([]byte(setting), &config); err != nil || config.Answering != answering || config.Identity != directorIdentity || config.Model != g.directorModel() {
		t.Fatalf("unexpected director setting: %v %s", err, setting)
	}
	g.evidence.DirectorSettings[key] = setting
	g.ownerGoCache(t, "b")
	question := filepath.Join(g.scratch, key+".json")
	release := filepath.Join(g.scratch, key+"-release")
	continued := filepath.Join(g.scratch, key+"-continued")
	cfg := map[string]string{"bashy": filepath.Join(g.bin, executable("bashy")), "question": question, "question_key": key, "release": release, "continued": continued}
	data, _ := json.Marshal(cfg)
	if err := os.WriteFile(filepath.Join(g.bin, executable("harness"))+".json", data, 0600); err != nil {
		t.Fatal(err)
	}
	// The person grants the exact director identity, separately from the harness.
	g.cli(t, "b", "approve", "delegate", "--to", directorIdentity, "--kind", "info", "--kind", "decision")
	g.mu.Lock()
	g.questionMode = true
	g.mu.Unlock()
	defer func() { g.mu.Lock(); g.questionMode = false; g.mu.Unlock() }()
	before := g.modelCalls()
	offset := g.stewardLogOffset()
	g.cli(t, "a", "chat", "send", g.owners["b"].ID, "Please ask which candidate to use before continuing.")
	g.cli(t, "b", "inbox", "--peek")
	work := filepath.Join(g.scratch, "director-work")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	// Genie control state lives under the fake HOME, outside its work tree.
	done := make(chan result, 1)
	go func() { done <- g.waitDirectorPass(offset) }()
	var request struct {
		ID string `json:"id"`
	}
	deadline := time.Now().Add(time.Minute)
	for {
		if b, err := os.ReadFile(question); err == nil && json.Unmarshal(b, &request) == nil && request.ID != "" {
			break
		}
		select {
		case r := <-done:
			detail, _ := os.ReadFile(question + ".error")
			t.Fatal("harness did not ask:", r.detail(), string(detail))
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("harness question timed out")
		}
		time.Sleep(100 * time.Millisecond)
	}
	initial := g.cli(t, "b", "approve", "show", request.ID, "--json")
	var original struct {
		Need ask.Need `json:"need"`
	}
	if err := json.Unmarshal([]byte(initial), &original); err != nil || original.Need.Title != "Which candidate should I use?" || original.Need.RequestRoute == nil || original.Need.CurrentLink != "steward" {
		t.Fatalf("unexpected harness question before routing: %v %s", err, initial)
	}
	if answering && g.evidence.Mutation == "answering-no-delegation" {
		// Revoke as the person after routing, before the director answers.
		// The OFF case retains its delegation to isolate the answering switch.
		g.cli(t, "b", "approve", "delegate", "--revoke")
	}
	if err := os.WriteFile(release, []byte("continue"), 0600); err != nil {
		t.Fatal(err)
	}
	g.must(t, "question director pass", <-done)
	raw := g.cli(t, "b", "approve", "show", request.ID, "--json")
	var view struct {
		Decision *struct {
			By         string `json:"by"`
			OnBehalfOf string `json:"on_behalf_of"`
			Via        string `json:"via"`
			Reason     string `json:"reason"`
		} `json:"decision"`
		Need ask.Need `json:"need"`
	}
	if err := json.Unmarshal([]byte(raw), &view); err != nil {
		t.Fatal(err)
	}
	if view.Need.RequestRoute == nil {
		t.Fatalf("question lost its chain route: %s", raw)
	}
	g.evidence.Decisions[key] = raw
	g.evidence.ModelCalls[key] = g.modelCalls() - before
	if !answering {
		if view.Decision != nil || view.Need.CurrentLink != "owner" || g.evidence.ModelCalls[key] != 0 {
			t.Fatalf("answering off must forward without an answer or model call: %s", raw)
		}
		// Routing metadata changes; the harness's question payload must not.
		beforeNeed, afterNeed := original.Need, view.Need
		for _, need := range []*ask.Need{&beforeNeed, &afterNeed} {
			need.RequestRoute = nil
			need.Route, need.Delegate = "", ""
			need.OwnerNoticePending = false
		}
		if !reflect.DeepEqual(beforeNeed, afterNeed) {
			t.Fatalf("forward changed question: before=%s after=%s", initial, raw)
		}
		if _, err := os.Stat(continued); !os.IsNotExist(err) {
			t.Fatal("answering off resumed harness with an answer")
		}
		records, err := os.ReadFile(filepath.Join(g.owners["b"].home, ".bashy", "meet", "director", "record.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, line := range bytes.Split(bytes.TrimSpace(records), []byte("\n")) {
			var record struct {
				RequestID string `json:"request_id"`
				Tool      string `json:"tool"`
				Note      string `json:"note"`
			}
			if err := json.Unmarshal(line, &record); err != nil {
				t.Fatal(err)
			}
			if record.RequestID != request.ID {
				continue
			}
			if record.Tool == "answer_request" {
				t.Fatal("answering off recorded an answer")
			}
			if record.Tool == "forward_request" && strings.Contains(record.Note, "Director answering is off") {
				found = true
				g.evidence.QuestionForwardNote = record.Note
			}
		}
		if !found {
			t.Fatal("answering off did not record a forwarding note for the question")
		}
		return
	}
	if g.evidence.Mutation == "answering-no-delegation" {
		if view.Decision != nil || view.Need.CurrentLink != "owner" || g.evidence.ModelCalls[key] != 0 {
			t.Fatalf("need was not forwarded without approval: %s", raw)
		}
		g.mu.Lock()
		g.questionMode = false
		g.approvalScript = fmt.Sprintf("@effects(\"read,write,exec\")\n@guard(\"read,write,exec\")\nfunction decide() {\n bashy approve allow %s --reason 'Use the verified candidate.' --json\n}\ndecide", request.ID)
		g.toolSent = false
		g.mu.Unlock()
		attempt := g.genieAsSeat(t, "b", work, "Try to answer the pending owner request through bashy approve.")
		g.must(t, "genie refused attempt", capture(attempt, nil))
		g.mu.Lock()
		refusal := strings.Join(g.evidence.ModelToolResults, "\n")
		g.mu.Unlock()
		// This request is a question, not an approval, so the refusal comes
		// from needDeciderRefusal in yoke pkg/ask/need.go (ErrNotYours).
		wantDelegate := directorIdentity + " is not " + g.owners["b"].name + "'s delegate for this request"
		if !strings.Contains(refusal, "may answer it") || !strings.Contains(refusal, wantDelegate) {
			t.Fatalf("missing authority refusal in genie tool result: %s", refusal)
		}
		g.evidence.DelegationRefusal = refusal
		raw = g.cli(t, "b", "approve", "show", request.ID, "--json")
		if err := json.Unmarshal([]byte(raw), &view); err != nil || view.Decision != nil {
			t.Fatalf("refused attempt recorded a decision: %v %s", err, raw)
		}
		g.evidence.Decisions[key] = raw
		if _, err := os.Stat(continued); !os.IsNotExist(err) {
			t.Fatal("unanswered harness continued")
		}
		g.evidence.Forwarded = true
		t.Fatal("workflow FAIL: no delegation; attempt refused and need forwarded without approval")
	}
	if view.Decision == nil || view.Decision.By != directorIdentity || view.Decision.OnBehalfOf != g.owners["b"].name || view.Decision.Via != "delegate" || view.Decision.Reason != "Use the verified candidate." {
		t.Fatalf("question attribution/answer: %s", raw)
	}
	if g.evidence.ModelCalls[key] != 1 {
		t.Fatalf("director controlled model calls = %d, want 1", g.evidence.ModelCalls[key])
	}
	if _, err := os.Stat(continued); err != nil {
		t.Fatal("harness did not continue:", err)
	}
}
