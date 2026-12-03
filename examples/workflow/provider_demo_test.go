// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package workflow

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Tests for the provider demo (examples/workflow/demo/provider-demo.bsh).
// Everything model-, approval- and registry-backed is faked: the fake bashy
// answers agent show / delegate / approve and forwards workflow and lens to
// the real binaries, so no network and no model spend is involved.

type demoEvidence struct {
	Config string `json:"config"`
	Roles  map[string]struct {
		Agent    string `json:"agent"`
		Holder   string `json:"holder"`
		Tool     string `json:"tool"`
		Model    string `json:"model"`
		Binding  string `json:"binding"`
		Provider string `json:"provider"`
	} `json:"roles"`
	Override struct {
		RequestedAgent string `json:"requested_agent"`
		Decision       string `json:"decision"`
		Applied        bool   `json:"applied"`
	} `json:"override"`
	Candidate string `json:"candidate"`
	MaxRounds int    `json:"max_rounds"`
	Rounds    []struct {
		Round       int    `json:"round"`
		Candidate   string `json:"candidate"`
		Verdict     string `json:"verdict"`
		Findings    string `json:"findings"`
		Diff        string `json:"diff"`
		Implementer struct {
			Agent    string `json:"agent"`
			Tool     string `json:"tool"`
			Provider string `json:"provider"`
		} `json:"implementer"`
		Reviewer struct {
			Agent    string `json:"agent"`
			Tool     string `json:"tool"`
			Provider string `json:"provider"`
		} `json:"reviewer"`
	} `json:"rounds"`
	SupersededCandidates []string `json:"superseded_candidates"`
	PreviewDiff          string   `json:"preview_diff"`
	RollbackVerified     bool     `json:"rollback_verified"`
	Hashes               struct {
		Before       string `json:"before"`
		AfterWish    string `json:"after_wish"`
		AfterApprove string `json:"after_approve"`
		AfterUndo    string `json:"after_undo"`
	} `json:"hashes"`
	Steps []struct {
		Step   string `json:"step"`
		Result string `json:"result"`
	} `json:"steps"`
}

// fakeDemoBashy writes a fake bashy for the demo: codex-* agents resolve to
// codex bindings and claude-* agents to claude bindings; delegate returns a
// candidate for the W6 wish prompt and a verdict otherwise; approve wait
// follows $BASHY_HOME/approve-decision (absent or "allow" allows).
func fakeDemoBashy(t *testing.T, home string) string {
	t.Helper()
	fake := filepath.Join(home, "fake-bashy")
	script := `#!/bin/sh
case "$1" in
agent)
    name=""
    for a in "$@"; do
        case "$a" in agent|show|--*) ;; *) name=$a ;; esac
    done
    case "$name" in
        codex-*) tool=codex ;;
        claude-*) tool=claude ;;
        *) exit 1 ;;
    esac
    model=${name#*-}
    printf '{"t":"node","attrs":{"name":"%s","tool":"%s","model":"%s"}}\n' "$name" "$tool" "$model"
    ;;
delegate)
    agent=$2; shift 2
    # Text-only roles (implementer wish, reviewer) must launch with no write authority.
    case "$*" in *--read-only*) ;; *) echo "fake delegate: missing --read-only" >&2; exit 3 ;; esac
    case "$*" in
        *"Return only the full candidate workflow YAML"*)
            python3 - "$BASHY_HOME" <<'PY'
import json, os, pathlib, subprocess, sys
bashy = os.environ["DEMO_REAL_BASHY"]
p = pathlib.Path(sys.argv[1]) / "workflows" / "default.yaml"
def lens(frm, to, text):
    out = subprocess.run([bashy, "lens", "-f", frm, "-t", to], input=text, capture_output=True, text=True, timeout=30)
    if out.returncode: raise SystemExit(out.stderr)
    return out.stdout
data = json.loads(lens("yaml", "json", p.read_text()))
gate = {"id": "release-gate", "actor": "reviewer", "via": "private preview",
        "does": "require captions and sponsor disclosure before release",
        "expect": "captions match the master revision and sponsor disclosure present in show notes and video description"}
steps = data["steps"]
idx = next((i for i, s in enumerate(steps) if s.get("id") == "review"), len(steps))
steps.insert(idx, gate)
print(lens("json", "yaml", json.dumps(data)), end="")
PY
            ;;
        *) verdict=approved
           if [ -f "$BASHY_HOME/review-sequence" ]; then
               n=0; [ -f "$BASHY_HOME/review-count" ] && n=$(cat "$BASHY_HOME/review-count")
               n=$((n+1)); printf '%s' "$n" > "$BASHY_HOME/review-count"
               verdict=$(sed -n "${n}p" "$BASHY_HOME/review-sequence")
               [ -n "$verdict" ] || verdict=approved
           fi
           [ -f "$BASHY_HOME/review-verdict" ] && verdict=$(cat "$BASHY_HOME/review-verdict")
           # A reviewer cannot verify what it is not shown: no candidate content, no approval.
           case "$*" in *"Full candidate YAML"*"release-gate"*) ;; *) verdict=changes-requested ;; esac
           if [ -f "$BASHY_HOME/review-style" ] && [ "$(cat "$BASHY_HOME/review-style")" = markdown ]; then
             printf '**Verdict: %s**\n\nThe candidate covers the wish.\n' "$verdict"
           else
             printf '{"verdict":"%s","detail":"captions and sponsor disclosure required before release"}\n' "$verdict"
           fi ;;
    esac
    ;;
approve)
    case "$2" in
        request) printf '{"id":"demo-approval-1"}\n' ;;
        wait)
            if [ "$(cat "$BASHY_HOME/approve-decision" 2>/dev/null)" = deny ]; then exit 1; fi
            exit 0 ;;
        show)
            state=allow
            if [ "$(cat "$BASHY_HOME/approve-decision" 2>/dev/null)" = deny ]; then state=deny; fi
            printf '{"id":"demo-approval-1","state":"%s"}\n' "$state" ;;
        *) exit 2 ;;
    esac
    ;;
workflow) shift; exec "$DEMO_REAL_BASHY" --bashsharp "$DEMO_WORKFLOW_BSH" "$@" ;;
lens) shift; exec "$DEMO_REAL_BASHY" lens "$@" ;;
*) echo "fake: unexpected $*" >&2; exit 2 ;;
esac
`
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return fake
}

func runDemo(t *testing.T, home string, args ...string) (string, int, demoEvidence) {
	t.Helper()
	fake := fakeDemoBashy(t, home)
	root := moduleRoot(t)
	demo := filepath.Join(root, "examples", "workflow", "demo", "provider-demo.bsh")
	cmd := exec.Command(bashyBin(t), append([]string{"--bashsharp", demo}, args...)...)
	cmd.Env = append(os.Environ(),
		"BASHY_HOME="+home, "BASHY_HINTS=off",
		"DEMO_BASHY_BIN="+fake,
		"WORKFLOW_BASHY_BIN="+fake,
		"DEMO_REAL_BASHY="+bashyBin(t),
		"DEMO_WORKFLOW_BSH="+filepath.Join(root, "examples", "workflow", "workflow.bsh"),
	)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), code, readEvidence(t, home, args)
}

func readEvidence(t *testing.T, home string, args []string) demoEvidence {
	t.Helper()
	name := args[0] + ".json"
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--override" {
			name = args[0] + "-override-" + args[i+1] + ".json"
		}
	}
	raw, err := os.ReadFile(filepath.Join(home, "workflows", "demo-evidence", name))
	if err != nil {
		return demoEvidence{}
	}
	var ev demoEvidence
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatalf("evidence is not JSON: %v\n%s", err, raw)
	}
	return ev
}

func activeCopy(t *testing.T, home string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(home, "workflows", "default.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestProviderDemoBothConfigurations(t *testing.T) {
	for _, tc := range []struct {
		config, tool string
	}{
		{"openai", "codex"},
		{"anthropic", "claude"},
	} {
		t.Run(tc.config, func(t *testing.T) {
			home := t.TempDir()
			out, code, ev := runDemo(t, home, tc.config)
			if code != 0 {
				t.Fatalf("demo %s: exit %d: %s", tc.config, code, out)
			}
			if ev.Config != tc.config {
				t.Fatalf("evidence config = %q, want %q", ev.Config, tc.config)
			}
			// Every model-backed role resolves to the configuration's tool.
			for _, role := range []string{"implementer", "reviewer"} {
				r := ev.Roles[role]
				if r.Agent == "" || r.Tool != tc.tool || r.Binding != tc.tool+":"+r.Model {
					t.Errorf("%s %s: role does not resolve to a %s binding: %+v", tc.config, role, tc.tool, r)
				}
			}
			if ev.Roles["owner"].Provider != "person" {
				t.Errorf("owner must stay a person, got %+v", ev.Roles["owner"])
			}
			// The full control sequence ran and rollback restored the copy.
			seen := map[string]string{}
			for _, s := range ev.Steps {
				seen[s.Step] = s.Result
			}
			for _, want := range []string{"config", "init", "reshape", "link", "wish", "check", "preview", "review", "approve", "undo", "evidence"} {
				if seen[want] != "ok" {
					t.Errorf("step %s = %q, want ok (steps %+v)", want, seen[want], ev.Steps)
				}
			}
			if !ev.RollbackVerified || ev.Hashes.Before != ev.Hashes.AfterUndo ||
				ev.Hashes.Before == ev.Hashes.AfterApprove || ev.Hashes.Before != ev.Hashes.AfterWish {
				t.Errorf("hashes do not prove isolated preview, approval and rollback: %+v", ev.Hashes)
			}
			if !strings.Contains(ev.PreviewDiff, "release-gate") || !strings.HasPrefix(ev.Candidate, "cand-") {
				t.Errorf("preview/candidate do not show the generated change: cand=%q diff=%q", ev.Candidate, ev.PreviewDiff)
			}
			active := activeCopy(t, home)
			if !strings.Contains(active, ev.Roles["implementer"].Agent) || !strings.Contains(active, ev.Roles["reviewer"].Agent) {
				t.Errorf("active copy does not carry the applied links:\n%s", active)
			}
			if strings.Contains(active, "release-gate") {
				t.Errorf("undo left the candidate active:\n%s", active)
			}
		})
	}
}

func TestProviderDemoApprovedOverride(t *testing.T) {
	home := t.TempDir()
	out, code, ev := runDemo(t, home, "openai", "--override", "claude-opus5.5")
	if code != 0 {
		t.Fatalf("approved override demo: exit %d: %s", code, out)
	}
	if !ev.Override.Applied || ev.Override.Decision != "allow" {
		t.Fatalf("override not applied after approval: %+v", ev.Override)
	}
	// Same controls, new reviewer binding; the implementer is untouched.
	if ev.Roles["reviewer"].Agent != "claude-opus5.5" || ev.Roles["reviewer"].Tool != "claude" {
		t.Errorf("reviewer did not switch to the override binding: %+v", ev.Roles["reviewer"])
	}
	if ev.Roles["implementer"].Tool != "codex" || !ev.RollbackVerified {
		t.Errorf("implementer or rollback changed under the override: %+v rollback=%v", ev.Roles["implementer"], ev.RollbackVerified)
	}
	if active := activeCopy(t, home); !strings.Contains(active, "claude-opus5.5") {
		t.Errorf("active copy lacks the approved reviewer link:\n%s", active)
	}
}

func TestProviderDemoDeniedOverride(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "approve-decision"), []byte("deny"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code, ev := runDemo(t, home, "openai", "--override", "claude-opus5.5")
	if code != 0 {
		t.Fatalf("denied override demo: exit %d: %s", code, out)
	}
	if ev.Override.Applied || ev.Override.Decision != "deny" {
		t.Fatalf("denied override must not apply: %+v", ev.Override)
	}
	if ev.Roles["reviewer"].Agent != "codex-gpt5.6-sol" || ev.Roles["reviewer"].Tool != "codex" {
		t.Errorf("denied override changed the reviewer: %+v", ev.Roles["reviewer"])
	}
	if active := activeCopy(t, home); strings.Contains(active, "claude-opus5.5") {
		t.Errorf("denied override left its agent in the active copy:\n%s", active)
	}
	if !ev.RollbackVerified {
		t.Error("rollback must still verify after a denied override")
	}
}

func TestProviderDemoReviewerGatesApproval(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "review-verdict"), []byte("changes-requested"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code, _ := runDemo(t, home, "anthropic")
	if code == 0 {
		t.Fatalf("a changes-requested verdict must stop the demo before approval:\n%s", out)
	}
	if !strings.Contains(out, "did not approve") {
		t.Errorf("failure must name the reviewer verdict:\n%s", out)
	}
	if active := activeCopy(t, home); strings.Contains(active, "release-gate") {
		t.Errorf("candidate was activated without the reviewer's approval:\n%s", active)
	}
	record, err := os.ReadFile(filepath.Join(home, "workflows", "demo-evidence", "anthropic-failed.txt"))
	if err != nil {
		t.Fatalf("a failed run must keep its evidence: %v", err)
	}
	for _, want := range []string{"failed at review", "## preview diff", "changes-requested"} {
		if !strings.Contains(string(record), want) {
			t.Errorf("failure evidence lacks %q:\n%s", want, record)
		}
	}
}

func TestProviderDemoReviseLoopApprovesOnSecondRound(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "review-sequence"), []byte("changes-requested\napproved\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code, ev := runDemo(t, home, "openai")
	if code != 0 {
		t.Fatalf("revise loop demo: exit %d: %s", code, out)
	}
	if len(ev.Rounds) != 2 || ev.Rounds[0].Verdict != "changes-requested" || ev.Rounds[1].Verdict != "approved" {
		t.Fatalf("rounds = %+v, want changes-requested then approved", ev.Rounds)
	}
	if len(ev.SupersededCandidates) != 1 || ev.SupersededCandidates[0] != ev.Rounds[0].Candidate {
		t.Errorf("superseded = %v, want round-1 candidate %q", ev.SupersededCandidates, ev.Rounds[0].Candidate)
	}
	if ev.Candidate != ev.Rounds[1].Candidate || ev.Rounds[0].Candidate == ev.Rounds[1].Candidate {
		t.Errorf("final candidate must be round-2 candidate: ev=%q rounds=%+v", ev.Candidate, ev.Rounds)
	}
	for _, r := range ev.Rounds {
		if r.Candidate == "" || r.Diff == "" || r.Findings == "" ||
			r.Implementer.Tool != "codex" || r.Reviewer.Tool != "codex" ||
			r.Implementer.Provider != "openai" || r.Reviewer.Provider != "openai" {
			t.Errorf("round lacks candidate/diff/findings/provider evidence: %+v", r)
		}
	}
	if !ev.RollbackVerified {
		t.Error("rollback must verify after revise loop approval")
	}
	if active := activeCopy(t, home); strings.Contains(active, "release-gate") {
		t.Errorf("undo left candidate active:\n%s", active)
	}
}

func TestProviderDemoReviseLoopExhaustedAtMaxRounds(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "review-verdict"), []byte("changes-requested"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code, _ := runDemo(t, home, "openai", "--max-rounds", "1")
	if code == 0 {
		t.Fatalf("rejection at --max-rounds 1 must fail:\n%s", out)
	}
	if !strings.Contains(out, "did not approve") {
		t.Errorf("failure must name reviewer verdict:\n%s", out)
	}
	record, err := os.ReadFile(filepath.Join(home, "workflows", "demo-evidence", "openai-failed.txt"))
	if err != nil {
		t.Fatalf("exhausted loop must keep evidence: %v", err)
	}
	for _, want := range []string{"failed at review", "changes-requested", "## rounds", "cand-"} {
		if !strings.Contains(string(record), want) {
			t.Errorf("failure evidence lacks %q:\n%s", want, record)
		}
	}
	if active := activeCopy(t, home); strings.Contains(active, "release-gate") {
		t.Errorf("candidate activated after exhausted rounds:\n%s", active)
	}
}

// TestProviderDemoMarkdownVerdict: a real reviewer (claude-opus5.5 in the S772
// anthropic run) answers "**Verdict: approved**" in Markdown; it counts.
func TestProviderDemoMarkdownVerdict(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "review-style"), []byte("markdown"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code, ev := runDemo(t, home, "anthropic")
	if code != 0 {
		t.Fatalf("markdown verdict demo: exit %d: %s", code, out)
	}
	if !ev.RollbackVerified {
		t.Errorf("markdown verdict run must reach approval and undo: %s", out)
	}
}

func TestProviderDemoUnknownConfiguration(t *testing.T) {
	home := t.TempDir()
	if out, code, _ := runDemo(t, home, "bogus"); code == 0 {
		t.Fatalf("unknown configuration must fail: exit %d: %s", code, out)
	}
}
