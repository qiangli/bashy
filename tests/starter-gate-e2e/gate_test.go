package startergate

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
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qiangli/bashy/tests/starter-gate-e2e/recipe"
)

const override = "BASHY_CIRCLE_STORAGE_TEST_LOCAL=1"
const circle = "team"
const directorIdentity = "owner-genie"

type starter struct {
	VisitorPatch   string   `yaml:"visitor_patch"`
	ImportCount    int      `yaml:"import_count"`
	ShopData       string   `yaml:"shop_data"`
	Pack           string   `yaml:"pack"`
	Repo           string   `yaml:"repo"`
	AppCommit      string   `yaml:"app_commit"`
	SpecCommit     string   `yaml:"spec_commit"`
	SpecDir        string   `yaml:"spec_dir"`
	BaseContract   string   `yaml:"base_contract"`
	ChangeContract string   `yaml:"change_contract"`
	BaseChecks     int      `yaml:"base_checks"`
	ChangeChecks   int      `yaml:"change_checks"`
	BeforeFailures []string `yaml:"before_failures"`
	FirstMessage   string   `yaml:"first_message"`
	Sheet          string   `yaml:"sheet"`
	Patch          string   `yaml:"patch"`
	Binary         string   `yaml:"binary"`
}
type caseResult struct {
	Name    string  `json:"name"`
	Status  string  `json:"status"`
	Seconds float64 `json:"seconds"`
	Reason  string  `json:"reason,omitempty"`
	// Log keeps the failing command's own output (stdout and stderr, bounded)
	// so a red stage carries its cause in the evidence, not only in the test log.
	Log string `json:"log,omitempty"`
}
type judgment struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}
type evidence struct {
	Recipe                 *recipeEvidence       `json:"recipe,omitempty"`
	ApprovalDelegationGap  string                `json:"approval_matched_delegation_unavailable,omitempty"`
	OwnerDelegationRefusal string                `json:"owner_delegation_refusal,omitempty"`
	OwnerApprovalPending   bool                  `json:"owner_approval_pending,omitempty"`
	DirectorSettings       map[string]string     `json:"director_settings"`
	QuestionForwardNote    string                `json:"question_forward_note,omitempty"`
	IdentityRefusal        string                `json:"identity_refusal,omitempty"`
	Decisions              map[string]string     `json:"decisions"`
	DelegationRefusal      string                `json:"delegation_refusal,omitempty"`
	Forwarded              bool                  `json:"forwarded,omitempty"`
	ModelToolResults       []string              `json:"model_tool_results,omitempty"`
	Platform               string                `json:"platform"`
	StartCapRefusal        string                `json:"start_cap_nonzero_refusal,omitempty"`
	Mode                   string                `json:"mode"`
	Result                 string                `json:"result"`
	Mutation               string                `json:"mutation,omitempty"`
	Commits                map[string]string     `json:"commits"`
	Cases                  []caseResult          `json:"cases"`
	Judges                 map[string][]judgment `json:"judges"`
	ModelCalls             map[string]int        `json:"model_calls"`
}
type gate struct {
	visitorApproval, visitorRef, visitorCandidate                                                        string
	siteURL, siteMCPURL, visitorQuestion, visitorRoom, visitorTodo                                       string
	lastFailure                                                                                          string
	pack                                                                                                 *recipe.Inputs
	row                                                                                                  map[string]recipe.Seat
	actions                                                                                              []map[string]string
	recipeName                                                                                           string
	t                                                                                                    *testing.T
	ctx                                                                                                  context.Context
	root, bin, scratch, mode, address, repo, appDir, candidateDir, starterDir, approvalID, approvalToken string
	owners                                                                                               map[string]*owner
	evidence                                                                                             evidence
	starter                                                                                              starter
	model                                                                                                *httptest.Server
	mu                                                                                                   sync.Mutex
	hits                                                                                                 int
	genieSeats                                                                                           map[string]bool
	approvalScript                                                                                       string
	toolSent                                                                                             bool
	questionMode                                                                                         bool
	stewardLog                                                                                           string
}
type owner struct{ Email, ID, Token, name, home, state, control string }
type result struct {
	stdout, stderr string
	err            error
}

func capture(cmd *exec.Cmd, stdin io.Reader) result {
	var out, er bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, &out, &er
	cmd.WaitDelay = 3 * time.Second
	err := cmd.Run()
	return result{out.String(), er.String(), err}
}
func (r result) detail() string                       { return strings.TrimSpace(r.stderr + "\n" + r.stdout) }
func (g *gate) fail(t *testing.T, f string, a ...any) { t.Helper(); t.Fatalf(f, a...) }
func (g *gate) must(t *testing.T, label string, r result) string {
	t.Helper()
	if r.err != nil {
		g.noteFailure(fmt.Sprintf("%s: %v\n%s", label, r.err, r.detail()))
		g.fail(t, "%s: %v\n%s", label, r.err, r.detail())
	}
	return r.stdout
}

// noteFailure remembers the latest failing command's output for the stage's
// evidence (bounded, newest wins).
func (g *gate) noteFailure(text string) {
	const max = 16 << 10
	if len(text) > max {
		text = text[:max] + "\n[truncated]"
	}
	g.mu.Lock()
	g.lastFailure = text
	g.mu.Unlock()
}
func (g *gate) step(name string, fn func(*testing.T)) bool {
	started := time.Now()
	i := len(g.evidence.Cases)
	g.evidence.Cases = append(g.evidence.Cases, caseResult{Name: name, Status: "FAIL"})
	return g.t.Run(name, func(t *testing.T) {
		t.Cleanup(func() {
			g.evidence.Cases[i].Seconds = time.Since(started).Seconds()
			if t.Skipped() {
				g.evidence.Cases[i].Status = "SKIP"
			} else if !t.Failed() {
				g.evidence.Cases[i].Status = "PASS"
			} else {
				g.mu.Lock()
				g.evidence.Cases[i].Log = g.lastFailure
				g.lastFailure = ""
				g.mu.Unlock()
			}
		})
		fn(t)
	})
}
func (g *gate) modelCalls() int { g.mu.Lock(); defer g.mu.Unlock(); return g.hits }
func (g *gate) serveModel(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" {
		http.NotFound(w, r)
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.hits++
	var body struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
		for _, m := range body.Messages {
			if m.Role == "tool" {
				g.evidence.ModelToolResults = append(g.evidence.ModelToolResults, string(m.Content))
			}
		}
	}
	delta := map[string]any{"content": "Approval recorded."}
	if g.questionMode {
		delta["content"] = `{"verdict":"allow","reason":"Use the verified candidate."}`
	}
	reason := "stop"
	if !g.toolSent && g.approvalScript != "" {
		args, _ := json.Marshal(map[string]string{"script": g.approvalScript})
		delta = map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "approve_candidate", "type": "function", "function": map[string]string{"name": "bashy", "arguments": string(args)}}}}
		reason = "tool_calls"
		g.toolSent = true
	}
	chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": reason}}})
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
}
func TestGate(t *testing.T) {
	mode := os.Getenv("STARTER_GATE_MODE")
	if mode == "" {
		t.Skip("run the starter gate dag")
	}
	if mode != "native" && mode != "seated" {
		t.Fatal("STARTER_GATE_MODE must be native or seated")
	}
	root, _ := filepath.Abs("../..")
	budget := 15 * time.Minute
	if os.Getenv("STARTER_GATE_RECIPE") == "paid-work" {
		// Three legs each verify and activate the real starter (its npm and Go
		// build plus its spec DAG): about 190 s + 60 s a leg on the gate host
		// with warm caches (Sprint 926 run 23: 935 s in all). The paid-work
		// steps themselves take seconds.
		budget = 25 * time.Minute
	}
	ctx, cancel := context.WithTimeout(t.Context(), budget)
	defer cancel()
	g := &gate{t: t, ctx: ctx, root: root, scratch: t.TempDir(), mode: mode, owners: map[string]*owner{}, evidence: evidence{Mode: mode, Result: "FAIL", Mutation: os.Getenv("STARTER_GATE_MUTATION"), Commits: map[string]string{}, Judges: map[string][]judgment{}, ModelCalls: map[string]int{}}}
	// Go marks module-cache files read-only; a seat's cache inside the scratch
	// tree would make t.TempDir's RemoveAll fail after a passing run. This
	// cleanup is registered after TempDir's, so it runs first.
	t.Cleanup(func() {
		_ = filepath.WalkDir(g.scratch, func(p string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				_ = os.Chmod(p, 0o755)
			}
			return nil
		})
	})
	g.evidence.Decisions = map[string]string{}
	g.evidence.DirectorSettings = map[string]string{}
	path := os.Getenv("STARTER_GATE_EVIDENCE")
	members := os.Getenv("STARTER_GATE_MEMBERS") == "1"
	if (members || os.Getenv("STARTER_GATE_RECIPE") == "published") && path == "" && mode == "native" {
		path = filepath.Join(g.scratch, "evidence.json")
	}
	if !filepath.IsAbs(path) {
		t.Fatal("set STARTER_GATE_EVIDENCE to a fresh absolute file path")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if !t.Failed() {
			g.evidence.Result = "PASS"
		}
		if members {
			t.Logf("member journey %s (%s)", g.evidence.Result, mode)
		} else {
			t.Logf("starter gate %s (%s): product ships with director answering off; answering-on is contractor-seat opt-in coverage", g.evidence.Result, mode)
		}
		g.evidence.ModelCalls["total"] = g.modelCalls()
		e := json.NewEncoder(f)
		e.SetIndent("", "  ")
		if err := e.Encode(g.evidence); err != nil {
			t.Error(err)
		}
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
	g.bin = filepath.Join(g.scratch, "bin")
	g.evidence.Platform = runtime.GOOS + "/" + runtime.GOARCH
	g.model = httptest.NewServer(http.HandlerFunc(g.serveModel))
	t.Cleanup(g.model.Close)
	if os.Getenv("STARTER_GATE_RECIPE") == "published" {
		g.publishedJourney(t)
		return
	}
	if os.Getenv("STARTER_GATE_RECIPE") == "paid-work" {
		g.paidWorkJourney(t)
		return
	}
	if members {
		g.memberJourney(t)
		return
	}
	type stage struct {
		name string
		fn   func(*testing.T)
	}
	stages := []stage{
		{"build", g.build}, {"starter", g.prepareStarter}, {"setup", g.setup}, {"base_contract", g.baseContract}, {"before_change", g.beforeChange},
		{"director_tools", g.directorTools}, {"admin_asks_contractor", g.adminAsks}, {"vacant_steward_refused", g.vacantSteward}, {"steward_binding", g.stewardBinding}, {"steward_live", g.startSteward}, {"dispatch_zero_model", g.dispatch},
		{"harness_question", g.harnessQuestion},
		{"verify_preview", g.verifyPreview}, {"meet_discussion", g.meetDiscussion}, {"approval_by_genie", g.approvalStage}, {"after_change", g.afterChange},
		{"harness_question_answering_on", g.harnessQuestionAnsweringOn},
	}
	if name := os.Getenv("STARTER_GATE_RECIPE"); name != "" {
		g.recipeName = name
		stages = append(stages[:len(stages)-1],
			stage{"admin_load", g.recipeLoad},
			stage{"judge", g.recipeJudge},
			stage{"result_row", g.recipeResult},
			stage{"scrub", g.recipeScrub},
			stage{"publish_scratch", g.recipePublish})
	}
	for _, s := range stages {
		if g.recipeName == "visitor-aoc" && s.name == "admin_asks_contractor" {
			for _, extra := range []stage{{"site_setup", g.visitorSiteSetup}, {"visitor_open_site", g.visitorOpenSite}, {"anonymous_shape_refusals", g.visitorBoundary}, {"visitor_question", g.visitorAsk}, {"admin_reads_question", g.visitorRead}, {"visitor_triage_candidate", g.visitorDelegate}, {"visitor_resolved", g.visitorResolve}, {"visitor_owner_only", g.visitorOwnerOnly}} {
				if !g.step(extra.name, extra.fn) {
					return
				}
			}
		}
		if mode == "native" && (s.name == "steward_live" || s.name == "dispatch_zero_model" || s.name == "harness_question" || s.name == "harness_question_answering_on" || s.name == "verify_preview" || s.name == "meet_discussion" || s.name == "approval_by_genie" || s.name == "after_change") {
			reason := "requires a live steward in an isolated OS scope; run the container lane after R6k"
			g.evidence.Cases = append(g.evidence.Cases, caseResult{Name: s.name, Status: "NOT_RUN", Reason: reason})
			t.Logf("NOT_RUN %s: %s", s.name, reason)
			continue
		}
		// One account scope holds one steward seat: the opt-in answering path runs
		// in its own container workflow, and that workflow runs only that path.
		if !answeringWorkflow(g.evidence.Mutation) && s.name == "harness_question_answering_on" {
			reason := "runs in its own container workflow (answering-on): one account scope holds one steward seat"
			g.evidence.Cases = append(g.evidence.Cases, caseResult{Name: s.name, Status: "NOT_RUN", Reason: reason})
			t.Logf("NOT_RUN %s: %s", s.name, reason)
			continue
		}
		if answeringWorkflow(g.evidence.Mutation) && (s.name == "verify_preview" || s.name == "meet_discussion" || s.name == "approval_by_genie" || s.name == "after_change") {
			reason := "the answering-on workflow runs only the answering path"
			g.evidence.Cases = append(g.evidence.Cases, caseResult{Name: s.name, Status: "NOT_RUN", Reason: reason})
			t.Logf("NOT_RUN %s: %s", s.name, reason)
			continue
		}
		name := s.name
		if g.recipeName != "" {
			if mapped := map[string]string{"starter": "pack_inputs", "setup": "accounts", "admin_asks_contractor": "request", "dispatch_zero_model": "dispatch", "approval_by_genie": "owner_approval"}[name]; mapped != "" {
				name = mapped
			}
		}
		if g.soloRecipe() {
			switch s.name {
			case "director_tools":
				name, s.fn = "harness_tools", g.harnessTools
			case "admin_asks_contractor":
				name, s.fn = "shape_wish", g.shapeWish
			case "vacant_steward_refused", "steward_binding", "steward_live", "dispatch_zero_model", "harness_question", "meet_discussion":
				continue // Solo has no director or circle request to itself.
			}
		}
		if !g.step(name, s.fn) {
			return
		}
	}
	if mode == "native" {
		for _, name := range []string{"start-cap", "no-approval", "no-owner-delegation", "no-identity", "answering-no-delegation"} {
			reason := "seated workflow mutation; not covered by native preflight"
			g.evidence.Cases = append(g.evidence.Cases, caseResult{Name: "negative/" + name, Status: "NOT_RUN", Reason: reason})
			t.Logf("NOT_RUN negative/%s: %s", name, reason)
		}
	}
}
func TestStarterNamesStayInData(t *testing.T) {
	forbidden := "river" + "side"
	allowed := filepath.Join("starters", forbidden+"-bikes") + string(filepath.Separator)
	err := filepath.WalkDir(".", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(path, allowed) {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(strings.ToLower(path), forbidden) || bytes.Contains(bytes.ToLower(b), []byte(forbidden)) {
			t.Errorf("starter identity leaked into %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
