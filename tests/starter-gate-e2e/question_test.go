package startergate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (g *gate) harnessQuestion(t *testing.T) {
	g.ownerGoCache(t, "b")
	question := filepath.Join(g.scratch, "question.json")
	release := filepath.Join(g.scratch, "question-release")
	continued := filepath.Join(g.scratch, "question-continued")
	cfg := map[string]string{"bashy": filepath.Join(g.bin, executable("bashy")), "question": question, "release": release, "continued": continued}
	data, _ := json.Marshal(cfg)
	if err := os.WriteFile(filepath.Join(g.bin, executable("harness"))+".json", data, 0600); err != nil {
		t.Fatal(err)
	}
	// The person grants the exact director identity, separately from the harness.
	g.cli(t, "b", "approve", "delegate", "--to", directorIdentity, "--kind", "info", "--kind", "decision")
	g.cli(t, "a", "chat", "send", g.owners["b"].ID, "Please ask which candidate to use before continuing.")
	g.cli(t, "b", "inbox", "--peek")
	g.mu.Lock()
	g.questionMode = true
	g.mu.Unlock()
	defer func() { g.mu.Lock(); g.questionMode = false; g.mu.Unlock() }()
	before := g.modelCalls()
	cmd := g.command(g.ctx, "b", []string{"BASHY_AGENT=" + directorIdentity}, "meet", "director-pass", "--reader", "steward-holder")
	work := filepath.Join(g.scratch, "director-work")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	// Genie control state lives under the fake HOME, outside its work tree.
	cmd.Dir = work
	done := make(chan result, 1)
	go func() { done <- capture(cmd, nil) }()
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
	// Revoke as the person after routing, before the director attempts to answer.
	// This tests a real pending need whose authority disappeared, without editing stores.
	if g.evidence.Mutation == "no-delegation" {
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
		Need struct {
			CurrentLink string `json:"current_link"`
		} `json:"need"`
	}
	if err := json.Unmarshal([]byte(raw), &view); err != nil {
		t.Fatal(err)
	}
	g.evidence.Decisions["question"] = raw
	g.evidence.ModelCalls["question"] = g.modelCalls() - before
	if g.evidence.Mutation == "no-delegation" {
		if view.Decision != nil || view.Need.CurrentLink != "owner" || g.evidence.ModelCalls["question"] != 0 {
			t.Fatalf("need was not forwarded without approval: %s", raw)
		}
		g.mu.Lock()
		g.questionMode = false
		g.approvalScript = fmt.Sprintf("@effects(\"read,write,exec\")\n@guard(\"read,write,exec\")\nfunction decide() {\n bashy approve allow %s --reason 'Use the verified candidate.' --json\n}\ndecide", request.ID)
		g.toolSent = false
		g.mu.Unlock()
		attempt := g.command(g.ctx, "b", []string{"BASHY_AGENT=" + directorIdentity}, "genie", "--", "Try to answer the pending owner request through bashy approve.")
		attempt.Dir = work
		g.must(t, "genie refused attempt", capture(attempt, nil))
		g.mu.Lock()
		refusal := strings.Join(g.evidence.ModelToolResults, "\n")
		g.mu.Unlock()
		if !strings.Contains(refusal, "caller cannot answer this request") {
			t.Fatalf("missing authority refusal in genie tool result: %s", refusal)
		}
		g.evidence.DelegationRefusal = refusal
		raw = g.cli(t, "b", "approve", "show", request.ID, "--json")
		if err := json.Unmarshal([]byte(raw), &view); err != nil || view.Decision != nil {
			t.Fatalf("refused attempt recorded a decision: %v %s", err, raw)
		}
		g.evidence.Decisions["question"] = raw
		if _, err := os.Stat(continued); !os.IsNotExist(err) {
			t.Fatal("unanswered harness continued")
		}
		g.evidence.Forwarded = true
		t.Fatal("workflow FAIL: no delegation; attempt refused and need forwarded without approval")
	}
	if view.Decision == nil || view.Decision.By != directorIdentity || view.Decision.OnBehalfOf != g.owners["b"].name || view.Decision.Via != "delegate" || view.Decision.Reason != "Use the verified candidate." {
		t.Fatalf("question attribution/answer: %s", raw)
	}
	if g.evidence.ModelCalls["question"] < 1 {
		t.Fatal("director did not use controlled model")
	}
	if _, err := os.Stat(continued); err != nil {
		t.Fatal("harness did not continue:", err)
	}
}
