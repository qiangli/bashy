// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Fake-run tests for the ask-route Bash# command (Sprint 762 D1).
//
// The script drives only `bashy kb search` (through a fake bashy) and
// writes its D2 route rows through the Go fence into a temp BASHY_HOME.
// No network, no real kb, no real registry is touched.
package askroute

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	// The Go block in ask-route.bsh imports it. go mod tidy reads only .go
	// files and would drop it from go.mod, and then no verb works.
	_ "github.com/qiangli/yoke/pkg/decision"
)

var (
	buildOnce sync.Once
	buildBin  string
	buildErr  error
	buildDir  string
)

func TestMain(m *testing.M) {
	var err error
	buildDir, err = os.MkdirTemp("", "ask-route-*")
	if err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(buildDir)
	os.Exit(code)
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "cmd", "bashy")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("bashy repository root (cmd/bashy) not found above test file")
		}
		dir = parent
	}
}

func bashyBin(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake bashy is a POSIX shell fixture")
	}
	if bin := os.Getenv("ASK_ROUTE_TEST_BASHY_BIN"); bin != "" {
		return bin
	}
	buildOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		bin := filepath.Join(buildDir, "bashy")
		cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/bashy")
		cmd.Dir = moduleRoot(t)
		if workspace := filepath.Join(filepath.Dir(cmd.Dir), "go.work"); fileExists(workspace) {
			cmd.Env = append(os.Environ(), "GOWORK="+workspace)
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = &buildError{err, string(out)}
			return
		}
		buildBin = bin
	})
	if buildErr != nil {
		t.Fatalf("build ./cmd/bashy: %v", buildErr)
	}
	return buildBin
}

type buildError struct {
	err error
	out string
}

func (e *buildError) Error() string { return e.err.Error() + "\n" + e.out }

// fakeBashy answers `kb search --json` with the real JSON shape:
// {"pages":[...],"report":{...}}. A hit carries one page with slug
// deploy-freeze-window; a miss carries an empty pages list (the real
// kb exits 0 on a miss with pages empty, so only the list length
// distinguishes hit from miss).
const fakeBashy = `#!/bin/sh
case "$1 $2" in
  "kb search")
    case "$*" in
      *"deploy freeze"*) printf '%s\n' '{"pages":[{"slug":"deploy-freeze-window","ref":"kb:deploy-freeze-window","title":"When the deploy freeze applies"}],"report":{"total":2,"eligible":2}}' ;;
      *) printf '%s\n' '{"pages":[],"report":{"total":2,"eligible":2}}' ;;
    esac
    ;;
  *) echo "fake bashy: unexpected $*" >&2; exit 1 ;;
esac
`

type fixture struct {
	t      *testing.T
	bin    string
	script string
	home   string
	rules  string
	fake   string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{
		t:      t,
		bin:    bashyBin(t),
		script: filepath.Join(moduleRoot(t), "examples", "ask-route", "ask-route.bsh"),
		home:   filepath.Join(root, "bhome"),
		rules:  filepath.Join(root, "rules"),
		fake:   filepath.Join(root, "fakebashy"),
	}
	for _, d := range []string{f.home, f.rules} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(f.fake, []byte(fakeBashy), 0o755); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) run(args ...string) (string, int) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.bin, append([]string{"--bashsharp", f.script}, args...)...)
	cmd.Env = append(os.Environ(),
		"BASHY_HOME="+f.home, "HOME="+f.home, "BASHY_HINTS=off",
		// The Go fence builds with HOME as its module cache; keep that
		// cache out of the temp home so cleanup can remove it.
		"GOMODCACHE="+filepath.Join(buildDir, "modcache"),
		"GOCACHE="+filepath.Join(buildDir, "gocache"),
		"ASK_ROUTE_BASHY_BIN="+f.fake, "ASK_ROUTE_RULE_DIRS="+f.rules)
	cmd.Dir = filepath.Dir(f.home)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		f.t.Fatalf("run %v: %v", args, err)
	}
	return string(out), code
}

type routeRow struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Key       string `json:"key"`
	Choice    string `json:"choice"`
	Reason    string `json:"reason"`
	Authority string `json:"authority"`
	Via       string `json:"via"`
	Labelled  bool   `json:"labelled"`
	Ref       string `json:"ref"`
	Decider   struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	} `json:"decider"`
	Replay map[string]any `json:"replay"`
}

func (f *fixture) rows() []routeRow {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.home, "decisions", "decisions.jsonl"))
	if err != nil {
		f.t.Fatalf("read route rows: %v", err)
	}
	var rows []routeRow
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var r routeRow
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			f.t.Fatalf("bad route row %q: %v", line, err)
		}
		rows = append(rows, r)
	}
	return rows
}

// keyOf runs the command once on a manager route and returns its key.
func (f *fixture) keyOf(question string) string {
	f.t.Helper()
	out, code := f.run("--kind", "fact", question)
	if code != 0 {
		f.t.Fatalf("key probe: exit %d\n%s", code, out)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "key: ") {
			return strings.TrimPrefix(line, "key: ")
		}
	}
	f.t.Fatalf("no key in output:\n%s", out)
	return ""
}

func (f *fixture) writeRule(key, answer string) {
	f.t.Helper()
	page := "---\ntype: rule\nrule_key: " + key + "\n---\n\n" + answer + "\n"
	if err := os.WriteFile(filepath.Join(f.rules, "rule-one.md"), []byte(page), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// A recorded rule answers without asking anyone.
func TestRuleHitAnswersWithoutAsking(t *testing.T) {
	f := newFixture(t)
	const q = "Should the release wait for the full gate?"
	key := f.keyOf(q)
	f.writeRule(key, "Wait for the full gate before the release.")
	out, code := f.run("--kind", "fact", q)
	if code != 0 {
		t.Fatalf("rule route: exit %d\n%s", code, out)
	}
	for _, want := range []string{"source: rule", "answer: Wait for the full gate", "key: " + key} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	rows := f.rows()
	last := rows[len(rows)-1]
	if last.Kind != "route" || last.Choice != "rule" || last.Key != key {
		t.Errorf("last row = %+v, want route/rule with the rule key", last)
	}
}

// A kb hit routes to the kb; with no rule and no kb hit the question
// falls through to the sprint manager.
func TestKBHitAndManagerFallthrough(t *testing.T) {
	f := newFixture(t)
	out, code := f.run("--kind", "fact", "When does the deploy freeze start this quarter?")
	if code != 0 || !strings.Contains(out, "source: kb") {
		t.Fatalf("kb route: exit %d\n%s", code, out)
	}
	if !strings.Contains(out, "deploy-freeze-window") {
		t.Errorf("kb route should name pages[0].slug in output:\n%s", out)
	}
	out, code = f.run("--kind", "fact", "Which venue runs the weekly report job?")
	if code != 0 || !strings.Contains(out, "source: manager") {
		t.Fatalf("manager route: exit %d\n%s", code, out)
	}
	rows := f.rows()
	if rows[0].Choice != "kb" || rows[1].Choice != "manager" {
		t.Errorf("choices = %q, %q; want kb, manager", rows[0].Choice, rows[1].Choice)
	}
	if !strings.Contains(rows[0].Reason, "deploy-freeze-window") || !strings.Contains(rows[0].Authority, "deploy-freeze-window") {
		t.Errorf("kb row = %+v, want pages[0].slug in reason and authority", rows[0])
	}
}

// A kb miss (the real kb exits 0 with {"pages":[],"report":{...}})
// must not be mistaken for a hit; the question falls through to the
// sprint manager. Regression test for the --brief miss, whose prose
// report matched none of the old miss patterns.
func TestKBMissFallsThroughToManager(t *testing.T) {
	f := newFixture(t)
	out, code := f.run("--kind", "fact", "Which venue runs the weekly report job?")
	if code != 0 {
		t.Fatalf("manager route on kb miss: exit %d\n%s", code, out)
	}
	if !strings.Contains(out, "source: manager") {
		t.Errorf("kb miss should fall through to manager, got:\n%s", out)
	}
	if strings.Contains(out, "source: kb") {
		t.Errorf("kb miss must not route to kb:\n%s", out)
	}
	rows := f.rows()
	last := rows[len(rows)-1]
	if last.Choice != "manager" {
		t.Errorf("last row choice = %q, want manager on kb miss", last.Choice)
	}
}

// A person question that fails the asking rule is refused with one
// line why, and the refusal is recorded.
func TestPersonQuestionFailingAskingRuleIsRefused(t *testing.T) {
	f := newFixture(t)
	out, code := f.run("--kind", "preference", "--to-person", "Should D1 use the foo.go path?")
	if code != 1 {
		t.Fatalf("refusal: exit %d, want 1\n%s", code, out)
	}
	if !strings.Contains(out, "refused:") || !strings.Contains(out, "plain terms") {
		t.Errorf("refusal line missing the failed part:\n%s", out)
	}
	rows := f.rows()
	if last := rows[len(rows)-1]; last.Choice != "refused" {
		t.Errorf("last row choice = %q, want refused", last.Choice)
	}
	// A non-person kind fails surely-can-answer / only-they-have-it.
	out, code = f.run("--kind", "fact", "--to-person", "What colour should the banner on the home page be?")
	if code != 1 || !strings.Contains(out, "not one only a person can answer") {
		t.Errorf("kind refusal: exit %d\n%s", code, out)
	}
}

// The logged override routes to the person and lands on the row.
func TestOverrideIsLogged(t *testing.T) {
	f := newFixture(t)
	out, code := f.run("--kind", "fact", "--to-person", "--override", "owner asked directly in chat",
		"What colour should the banner on the home page be?")
	if code != 0 || !strings.Contains(out, "source: person") {
		t.Fatalf("override route: exit %d\n%s", code, out)
	}
	rows := f.rows()
	last := rows[len(rows)-1]
	if last.Choice != "person" || !strings.Contains(last.Reason, "owner asked directly in chat") {
		t.Errorf("override row = %+v, want person with the override reason", last)
	}
	// A clean person question passes without an override.
	out, code = f.run("--kind", "preference", "--to-person", "Which of the two names do you prefer for the release?")
	if code != 0 || !strings.Contains(out, "source: person") {
		t.Fatalf("person route: exit %d\n%s", code, out)
	}
}

// The one file carries the whole skill.
func TestSkillFence(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(moduleRoot(t), "examples", "ask-route", "ask-route.bsh"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"~~~skill as guide", "name: ask-route", "asking rule", "rule_key", "decision.Append", "Sprint 760 N3", "accept-rule", "labelled"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("skill fence missing %q", want)
		}
	}
}

// outField returns the value of the first "name: value" output line.
func outField(out, name string) string {
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, name+": ") {
			return strings.TrimPrefix(line, name+": ")
		}
	}
	return ""
}

// count returns how many rows of the given kind made the given choice.
func count(rows []routeRow, kind, choice string) int {
	n := 0
	for _, r := range rows {
		if r.Kind == kind && r.Choice == choice {
			n++
		}
	}
	return n
}

// D3 acceptance: the same question asked twice reaches the person once.
// The first ask routes to the person; the answer is kept as a labelled
// row and drafted as a rule; one action accepts it; the second ask is
// answered from the rule (route row choice=rule) without reaching anyone.
func TestSameQuestionReachesThePersonOnce(t *testing.T) {
	f := newFixture(t)
	const q = "Which of the two names do you prefer for the release?"
	out, code := f.run("--kind", "preference", "--to-person", q)
	if code != 0 || !strings.Contains(out, "source: person") {
		t.Fatalf("first ask: exit %d\n%s", code, out)
	}
	key := outField(out, "key")

	out, code = f.run("answer", "--kind", "preference", "--by", "owner", "--answer", "Use the short name.", q)
	if code != 0 {
		t.Fatalf("answer: exit %d\n%s", code, out)
	}
	if outField(out, "key") != key {
		t.Errorf("answer key = %q, want the route key %q", outField(out, "key"), key)
	}
	if !strings.Contains(out, "draft: rule-"+key[:12]) || !strings.Contains(out, "accept: ask-route accept-rule "+key) {
		t.Errorf("answer should print the draft and the one accepting action:\n%s", out)
	}
	answerRow := outField(out, "answer-row")
	if answerRow == "" {
		t.Fatalf("answer should print its row id:\n%s", out)
	}
	page := filepath.Join(f.rules, "rule-"+key[:12]+".md")
	b, err := os.ReadFile(page)
	if err != nil {
		t.Fatalf("draft page: %v", err)
	}
	for _, want := range []string{"type: rule", "rule_key: " + key, "status: candidate", "answer_row: " + answerRow, "\nUse the short name.\n"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("draft page missing %q:\n%s", want, b)
		}
	}

	out, code = f.run("accept-rule", key, "--by", "owner")
	if code != 0 || !strings.Contains(out, "accepted: rule-"+key[:12]) {
		t.Fatalf("accept-rule: exit %d\n%s", code, out)
	}
	b, _ = os.ReadFile(page)
	if !strings.Contains(string(b), "status: validated") || !strings.Contains(string(b), "rule_key: "+key) {
		t.Errorf("accepted page must be validated and keep its rule_key:\n%s", b)
	}

	out, code = f.run("--kind", "preference", "--to-person", q)
	if code != 0 || !strings.Contains(out, "source: rule") || !strings.Contains(out, "answer: Use the short name.") {
		t.Fatalf("second ask should be answered from the rule: exit %d\n%s", code, out)
	}

	rows := f.rows()
	if got := count(rows, "route", "person"); got != 1 {
		t.Errorf("the person was reached %d times, want once", got)
	}
	if last := rows[len(rows)-1]; last.Kind != "route" || last.Choice != "rule" || last.Key != key {
		t.Errorf("last row = %+v, want route/rule with the question key", last)
	}
	var answered, accepted *routeRow
	for i := range rows {
		switch {
		case rows[i].Kind == "answer" && rows[i].Choice == "answered":
			answered = &rows[i]
		case rows[i].Kind == "answer" && rows[i].Choice == "rule":
			accepted = &rows[i]
		}
	}
	if answered == nil || accepted == nil {
		t.Fatalf("want an answered row and an accepted row, got %+v", rows)
	}
	if answered.ID != answerRow || !answered.Labelled || answered.Key != key || answered.Decider.Kind != "person" || answered.Decider.ID != "owner" || answered.Authority != "owner" || answered.Via != "human" {
		t.Errorf("answer row = %+v, want a labelled person row keyed like the route", *answered)
	}
	if answered.Replay["answer"] != "Use the short name." || answered.Replay["kind"] != "preference" {
		t.Errorf("answer row replay = %v, want the answer text and kind", answered.Replay)
	}
	if accepted.Ref != answerRow || !accepted.Labelled || accepted.Authority != "kb:rule-"+key[:12]+".md#"+key {
		t.Errorf("acceptance row = %+v, want ref to the answer row and the kb authority", *accepted)
	}
}

// A draft the person has not accepted never answers a route: the
// question still reaches the person.
func TestDraftDoesNotAnswerUntilAccepted(t *testing.T) {
	f := newFixture(t)
	const q = "Which of the two names do you prefer for the release?"
	out, code := f.run("answer", "--kind", "preference", "--answer", "Use the short name.", q)
	if code != 0 {
		t.Fatalf("answer: exit %d\n%s", code, out)
	}
	out, code = f.run("--kind", "preference", "--to-person", q)
	if code != 0 || !strings.Contains(out, "source: person") {
		t.Fatalf("draft must not answer: exit %d\n%s", code, out)
	}
	// Answering again while the draft is pending redrafts; once accepted,
	// a further answer reports the rule and drafts nothing.
	key := outField(out, "key")
	if out, code = f.run("accept-rule", key); code != 0 {
		t.Fatalf("accept-rule: exit %d\n%s", code, out)
	}
	out, code = f.run("answer", "--kind", "preference", "--answer", "Use the long name.", q)
	if code != 0 || !strings.Contains(out, "already accepted") {
		t.Errorf("answer after acceptance should report the rule: exit %d\n%s", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(f.rules, "rule-"+key[:12]+".md")); !strings.Contains(string(b), "Use the short name.") {
		t.Errorf("an accepted rule must not be overwritten by a later answer:\n%s", b)
	}
	out, code = f.run("accept-rule", key)
	if code != 0 || !strings.Contains(out, "already accepted") {
		t.Errorf("accepting twice is harmless: exit %d\n%s", code, out)
	}
	out, code = f.run("accept-rule", "0000000000000000")
	if code != 1 || !strings.Contains(out, "no rule draft") {
		t.Errorf("unknown key: exit %d\n%s", code, out)
	}
}

// An approval a person decided through the queue is an earlier row of
// the record; --from-record drafts the rule from it and links back.
func TestAnswerFromApprovalRecord(t *testing.T) {
	f := newFixture(t)
	const q = "Allow the nightly job to delete the old build cache?"
	approval := `{"schema":"bashy-decision-v1","id":"appr0001","at":"2026-12-01T00:00:00Z","kind":"approval","question":"` + q + `","key":"x","options":[{"id":"allow"},{"id":"deny"}],"choice":"allow","reason":"the cache is rebuilt each night","decider":{"kind":"person","id":"owner"},"via":"human","authority":"owner","labelled":true}` + "\n"
	dir := filepath.Join(f.home, "decisions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "decisions.jsonl"), []byte(approval), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code := f.run("answer", "--from-record", "appr0001", "--via", "chat")
	if code != 0 {
		t.Fatalf("answer --from-record: exit %d\n%s", code, out)
	}
	key := f.keyOf(q)
	if outField(out, "key") != key {
		t.Errorf("key = %q, want the route key %q of the approval question", outField(out, "key"), key)
	}
	rows := f.rows()
	var row *routeRow
	for i := range rows {
		if rows[i].Kind == "answer" {
			row = &rows[i]
		}
	}
	if row == nil {
		t.Fatalf("no answer row in %+v", rows)
	}
	if row.Choice != "allow" || row.Ref != "appr0001" || row.Via != "chat" || !row.Labelled || row.Replay["kind"] != "approval" {
		t.Errorf("answer row = %+v, want choice allow, ref appr0001, via chat, kind approval", *row)
	}
	if row.Replay["answer"] != "allow: the cache is rebuilt each night" {
		t.Errorf("replay answer = %v", row.Replay["answer"])
	}
	b, err := os.ReadFile(filepath.Join(f.rules, "rule-"+key[:12]+".md"))
	if err != nil || !strings.Contains(string(b), "kind: approval") || !strings.Contains(string(b), "\nallow: the cache is rebuilt each night\n") {
		t.Errorf("draft from approval: %v\n%s", err, b)
	}
	out, code = f.run("answer", "--from-record", "missing")
	if code != 1 || !strings.Contains(out, "no record row") {
		t.Errorf("unknown record: exit %d\n%s", code, out)
	}
}

func fileExists(path string) bool { _, err := os.Stat(path); return err == nil }

// Every verb answers --help from the real script, Go block included.
func TestHelpRuns(t *testing.T) {
	bin := bashyBin(t)
	home := t.TempDir()
	cache, err := exec.Command("go", "env", "GOMODCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"", "answer", "accept-rule"} {
		args := []string{"--bashsharp", "./ask-route.bsh"}
		if verb != "" {
			args = append(args, verb)
		}
		cmd := exec.Command(bin, append(args, "--help")...)
		cmd.Env = append(os.Environ(), "HOME="+home, "BASHY_HOME="+filepath.Join(home, ".bashy"),
			"GOMODCACHE="+strings.TrimSpace(string(cache)), "BASHY_HINTS=off")
		out, _ := cmd.CombinedOutput()
		if !strings.Contains(strings.ToLower(string(out)), "usage") {
			t.Errorf("ask-route %s --help shows no usage:\n%s", verb, out)
		}
	}
}
