package teamtriage

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The fake stands in for every bashy verb the skill-script composes; the
// script's own JSON reading goes through the real `bashy jq` on PATH. The
// rules verdict is the fake's answer to `approve rules check`, so the test
// pins only what the script does with a verdict, never rule logic.
const fakeVerb = `#!/bin/sh
set -eu
printf '%s\n' "$*" >> "$TRACE"
case "$*" in
  'team show --json') echo '{"roles":[]}' ;;
  'team add '*) ;;
  'approve rules path '*) echo none ;;
  'approve rules init '*) echo "rules: wrote starter" ;;
  'approve rules show '*) echo '{"path":"x","triage":{"bug":"p1","feature":"p2","park":[{"tier":"visitor","kind":"feature"}]}}' ;;
  'approve list --reports --json') cat "$FIXTURE/list.json" ;;
  'todo --app shop show '*) cat "$FIXTURE/todo-$5.json" ;;
  'approve rules check '*)
    case "$*" in
      *'--label hours'*) echo '{"allowed":true,"rule_id":"extra-hours","cause":"","path":"x"}' ;;
      *) echo '{"allowed":false,"rule_id":"","cause":"no rule with allow: approve matches this request","path":"x"}' ;;
    esac ;;
  'todo --app shop edit '*) cat > /dev/null 2>&1 || true ;;
  'shape wish '*|'approve allow '*) ;;
  *) echo "fake: unexpected $*" >&2; exit 2 ;;
esac
`

func node(kind, title string) string {
	return `{"t":"header"}` + "\n" + `{"t":"node","type":"` + kind + `","name":"` + title + `","attrs":{"body":"report"}}` + "\n"
}

func setup(t *testing.T) (dir, script string, env []string) {
	t.Helper()
	dir = t.TempDir()
	fake := filepath.Join(dir, "verb")
	if err := os.WriteFile(fake, []byte(fakeVerb), 0o755); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(dir, "fixture")
	if err := os.MkdirAll(fixture, 0o755); err != nil {
		t.Fatal(err)
	}
	list := `{"approvals":[
 {"id":"r1","state":"pending","need":{"kind":"triage","app":"shop","refs":["todo:fb-1"],"labels":["site","feature","visitor","hours"],"source":"site"}},
 {"id":"r2","state":"pending","need":{"kind":"triage","app":"shop","refs":["todo:fb-2"],"labels":["site","feature","visitor"],"source":"site"}},
 {"id":"r3","state":"pending","need":{"kind":"triage","app":"shop","refs":["todo:fb-3"],"labels":["site","bug","member"],"source":"site"}},
 {"id":"r4","state":"pending","need":{"kind":"triage","app":"shop","refs":["todo:fb-4"],"labels":["cli","feature","member"],"source":"cli"}},
 {"id":"r5","state":"pending","need":{"kind":"triage","app":"other","refs":["todo:fb-5"],"labels":["feature"]}},
 {"id":"r6","state":"allowed","need":{"kind":"triage","app":"shop","refs":["todo:fb-6"]}}
]}`
	files := map[string]string{
		"list.json":      list,
		"todo-fb-1.json": node("feature", "open on a new day"),
		"todo-fb-2.json": node("feature", "add a colour"),
		"todo-fb-3.json": node("bug", "checkout fails"),
		"todo-fb-4.json": node("feature", "export to csv"),
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(fixture, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	script, err := filepath.Abs("team-triage.bsh")
	if err != nil {
		t.Fatal(err)
	}
	env = append(os.Environ(), "TEAM_TRIAGE_BASHY_BIN="+fake, "TRACE="+filepath.Join(dir, "trace"), "FIXTURE="+fixture)
	return dir, script, env
}

func run(t *testing.T, env []string, script string, args ...string) string {
	t.Helper()
	cmd := exec.Command("bashy", append([]string{"--bashsharp", script}, args...)...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestRunDecidesByVerdictPolicyAndKind(t *testing.T) {
	dir, script, env := setup(t)
	out := run(t, env, script, "run", "shop")
	for _, want := range []string{
		"delegate fb-1 (feature, p2) req=r1: rule extra-hours",
		"park fb-2 (feature, p2) req=r2: park visitor:feature",
		"delegate fb-3 (bug, p1) req=r3: bug",
		"escalate fb-4 (feature, p2) req=r4: no rule with allow: approve matches this request",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "fb-5") || strings.Contains(out, "fb-6") {
		t.Errorf("another app's or a decided request was acted on:\n%s", out)
	}
	trace, _ := os.ReadFile(filepath.Join(dir, "trace"))
	tr := string(trace)
	for _, want := range []string{
		"shape wish shop open on a new day --todo fb-1 --source feed:fb-1",
		"approve allow r1 --reason",
		"approve allow r2 --reason",
		"shape wish shop checkout fails --todo fb-3 --source feed:fb-3",
		"todo --app shop edit fb-4 --priority p2",
		"approve rules check shop --kind triage --label feature --tier visitor --source site --label site --label feature --label visitor --label hours --json",
	} {
		if !strings.Contains(tr, want) {
			t.Errorf("trace lacks %q:\n%s", want, tr)
		}
	}
	if strings.Contains(tr, "approve allow r4") || strings.Contains(tr, "--todo fb-4") {
		t.Errorf("an escalated request was answered or shaped:\n%s", tr)
	}
}

func TestSetupLinksSeatHolderAsWorkflowTriageRole(t *testing.T) {
	dir := t.TempDir()
	fake := `#!/bin/sh
set -eu
printf '%s\n' "$*" >> "$TRACE"
case "$*" in
  'team show --json') echo '{"roles":[{"label":"admin:autofix","reports_to":"steward","scope":"host","holder":"shop-agent","liveness":"live"}]}' ;;
  'team add '*) ;;
  'approve rules path '*) echo none ;;
  'approve rules init '*) ;;
  'approve rules show '*) echo '{"path":"x","triage":{}}' ;;
  'workflow show auto-issue-resolution') echo '{"name":"auto-issue-resolution"}' ;;
  'workflow link auto-issue-resolution triage shop-agent') ;;
  *) echo "fake: unexpected $*" >&2; exit 2 ;;
esac
`
	fakePath := filepath.Join(dir, "verb")
	if err := os.WriteFile(fakePath, []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs("team-triage.bsh")
	if err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "TEAM_TRIAGE_BASHY_BIN="+fakePath, "TRACE="+filepath.Join(dir, "trace"))
	if out := run(t, env, script, "setup", "shop"); !strings.Contains(out, "workflow: linked shop-agent as triage role") {
		t.Fatalf("setup output lacks workflow link line:\n%s", out)
	}
	trace, _ := os.ReadFile(filepath.Join(dir, "trace"))
	if !strings.Contains(string(trace), "workflow link auto-issue-resolution triage shop-agent") {
		t.Fatalf("trace lacks workflow link call:\n%s", trace)
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	dir, script, env := setup(t)
	out := run(t, env, script, "run", "shop", "--dry-run")
	if !strings.Contains(out, "dry-run: would delegate fb-1") {
		t.Fatalf("dry-run output:\n%s", out)
	}
	trace, _ := os.ReadFile(filepath.Join(dir, "trace"))
	for _, verb := range []string{"edit fb-", "shape wish", "approve allow"} {
		if strings.Contains(string(trace), verb) {
			t.Fatalf("dry-run ran %q:\n%s", verb, trace)
		}
	}
}

func TestSetupSeatsRoleAndWritesRules(t *testing.T) {
	dir, script, env := setup(t)
	run(t, env, script, "setup", "shop")
	trace, _ := os.ReadFile(filepath.Join(dir, "trace"))
	for _, want := range []string{
		"team add admin:autofix --reports-to steward --scope host --decides triage",
		"approve rules init shop",
	} {
		if !strings.Contains(string(trace), want) {
			t.Fatalf("trace lacks %q:\n%s", want, trace)
		}
	}
}

func TestStatusListsQueueOnly(t *testing.T) {
	dir, script, env := setup(t)
	out := run(t, env, script, "status", "shop")
	if !strings.Contains(out, "fb-1 feature p2 tier=visitor req=r1") {
		t.Fatalf("status output:\n%s", out)
	}
	trace, _ := os.ReadFile(filepath.Join(dir, "trace"))
	if strings.Contains(string(trace), "approve rules check") || strings.Contains(string(trace), " edit fb-") {
		t.Fatalf("status acted:\n%s", trace)
	}
}
