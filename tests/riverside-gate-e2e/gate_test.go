package riversidegate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const override = "BASHY_CIRCLE_STORAGE_TEST_LOCAL=1"
const circle = "team"

type caseResult struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

type evidence struct {
	Mode            string            `json:"mode"`
	Result          string            `json:"result"`
	Commits         map[string]string `json:"commits"`
	StorageOverride string            `json:"storage_test_override,omitempty"`
	Cases           []caseResult      `json:"cases"`
}

type gate struct {
	t                *testing.T
	ctx              context.Context
	root, bin, scratch string
	mode, address, repo string
	owners           map[string]*owner
	evidence         evidence
	modelHits        atomic.Int64
	modelServer      *httptest.Server
	appDir           string
	shapeCandidateID string
}

type owner struct {
	Email, ID, Token string
	name, home, state string
	control string
}

type result struct {
	stdout, stderr string
	err            error
}

func capture(cmd *exec.Cmd, stdin io.Reader) result {
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, &stdout, &stderr
	cmd.WaitDelay = 3 * time.Second
	err := cmd.Run()
	return result{stdout.String(), stderr.String(), err}
}

func (r result) detail() string {
	out := strings.TrimSpace(r.stderr + "\n" + r.stdout)
	if len(out) > 1800 {
		out = out[len(out)-1800:]
	}
	return out
}

func (g *gate) step(name string, fn func(*testing.T)) bool {
	for i := range g.evidence.Cases {
		entry := &g.evidence.Cases[i]
		if entry.Name == name {
			return g.t.Run(name, func(t *testing.T) {
				entry.Status = "fail"
				t.Cleanup(func() {
					if t.Skipped() {
						entry.Status = "skip"
					} else if !t.Failed() {
						entry.Status = "pass"
					}
				})
				fn(t)
			})
		}
	}
	panic("unregistered gate case " + name)
}

func (g *gate) must(t *testing.T, expectation string, r result) string {
	t.Helper()
	if r.err != nil {
		g.fail(t, "%s: %v\n%s", expectation, r.err, r.detail())
	}
	return r.stdout
}

func (g *gate) fail(t *testing.T, format string, args ...any) {
	t.Helper()
	msg := fmt.Sprintf(format, args...)
	for _, o := range g.owners {
		if o.Token != "" {
			msg = strings.ReplaceAll(msg, o.Token, "<fixture-token>")
		}
	}
	for i := range g.evidence.Cases {
		if strings.HasSuffix(t.Name(), "/"+g.evidence.Cases[i].Name) {
			g.evidence.Cases[i].Error = msg
		}
	}
	t.Fatal(msg + "\nReproduce with: RIVERSIDE_GATE_MODE=native RIVERSIDE_GATE_EVIDENCE=$PWD/riverside-gate-evidence.json go test ./tests/riverside-gate-e2e -run '^TestGate$' -count=1 -v -timeout=20m")
}

func TestGate(t *testing.T) {
	mode := os.Getenv("RIVERSIDE_GATE_MODE")
	if mode == "" {
		t.Skip("invoke the riverside gate DAG to run the gate")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("setup: expected a Bashy checkout: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 16*time.Minute)
	defer cancel()
	scratch := t.TempDir()
	// Counting model server: director dispatch must not hit it; owner approval must.
	var mu sync.Mutex
	var modelReq struct {
		Count int
	}
	modelServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		modelReq.Count++
		mu.Unlock()
		var body struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &body)
		// Genie on controlled model answers approval: tool call to bashy ask answer is simulated.
		// For the gate we return a simple content delta; the harness drives approval via CLI.
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": "APPROVED"}, "finish_reason": "stop"}}})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
	}))
	t.Cleanup(modelServer.Close)
	g := &gate{
		t: t, ctx: ctx, root: root, scratch: scratch, bin: filepath.Join(scratch, "bin"), mode: mode,
		owners: map[string]*owner{},
		modelServer: modelServer,
		evidence: evidence{Mode: mode, Result: "fail", Commits: map[string]string{}},
	}
	// Wire modelHits to the modelReq count via atomic-like: use modelServer handler count.
	// We track via closure variable: modelReq.Count is the count.
	// Helper to read count:
	getModelHits := func() int {
		mu.Lock()
		defer mu.Unlock()
		return modelReq.Count
	}
	names := []string{"build", "setup", "director_tools", "dispatch_zero_model",
		"admin_asks_contractor", "harness_shaping", "verify_preview",
		"approval_by_genie", "meet_discussion", "conform_judges",
		"negative_owner_never_approves", "chain_case_skipped", "cleanup"}
	for _, name := range names {
		g.evidence.Cases = append(g.evidence.Cases, caseResult{Name: name, Status: "blocked"})
	}
	path := os.Getenv("RIVERSIDE_GATE_EVIDENCE")
	if path == "" || !filepath.IsAbs(path) {
		g.fail(t, "evidence: expected RIVERSIDE_GATE_EVIDENCE to be a fresh absolute JSON path")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		g.fail(t, "evidence: expected a fresh JSON file: %v", err)
	}
	t.Cleanup(func() {
		if t.Skipped() {
			g.evidence.Result = "skip"
		} else if !t.Failed() {
			g.evidence.Result = "pass"
		}
		// Record model hits for audit.
		g.evidence.Commits["model_hits"] = fmt.Sprintf("%d", getModelHits())
		out := json.NewEncoder(f)
		out.SetIndent("", "  ")
		err := out.Encode(g.evidence)
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			g.fail(t, "evidence: expected a complete JSON file: encode=%v close=%v", err, closeErr)
		}
	})
	defer g.step("cleanup", func(t *testing.T) { g.cleanup(t, getModelHits) })

	if !g.step("build", g.build) || !g.step("setup", g.setup) {
		return
	}
	if !g.step("director_tools", g.directorTools) {
		return
	}
	if !g.step("dispatch_zero_model", func(t *testing.T) { g.dispatchZeroModel(t, getModelHits) }) {
		return
	}
	g.step("admin_asks_contractor", g.adminAsks)
	g.step("harness_shaping", g.harnessShaping)
	g.step("verify_preview", g.verifyPreview)
	g.step("approval_by_genie", func(t *testing.T) { g.approvalByGenie(t, getModelHits) })
	g.step("meet_discussion", g.meetDiscussion)
	g.step("conform_judges", g.conformJudges)
	g.step("negative_owner_never_approves", g.negative)
	g.step("chain_case_skipped", g.chainSkipped)
}
