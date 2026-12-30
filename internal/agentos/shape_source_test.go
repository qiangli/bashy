package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	ygit "github.com/qiangli/yoke/git"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/src"
	"github.com/qiangli/yoke/pkg/weave"
)

func seedShapeYoke(t *testing.T, home string) (string, string) {
	t.Helper()
	return seedSrcRepo(t, home, "github.com/qiangli/yoke", map[string]string{
		"README.md":        "seeded source checkout\n",
		".bashy/gate":      "grep -q 'Hello, Shaping!' public/index.html\necho fixture-gate-ran\n",
		"contract.bsh":     "@effects(\"read\")\n",
		"checks/smoke.bsh": "test -f README.md\ngrep -q 'Hello, Shaping!' public/index.html\n",
	})
}

func decodeSourceResult(t *testing.T, res *mcpsdk.CallToolResult, dst any) {
	t.Helper()
	if res.IsError {
		t.Fatalf("source tool refused: %v", res.Content[0].(*mcpsdk.TextContent).Text)
	}
	data, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ Result json.RawMessage }
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out.Result, dst); err != nil {
		t.Fatalf("result %s: %v", data, err)
	}
}

func TestGatewayShapeSourceProposal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses POSIX shell gates")
	}
	ctx, connect := gatewayTypedServer(t)
	home := src.Home()
	t.Setenv("BASHY_GATE", "")
	t.Setenv("BASHY_PRINCIPAL", "") // the CLI-resolved user is the principal (742a032c)
	t.Setenv("BASHY_SHAPE_RUNNER", "/bin/sh")
	t.Setenv("GOPROXY", "off")
	oldActor := shapeAuthoredActor
	shapeAuthoredActor = func(string) (string, error) { return "fixture-owner", nil }
	t.Cleanup(func() { shapeAuthoredActor = oldActor })
	stubShapingAgent(t)

	const selector = "github.com/qiangli/yoke"
	const target = "src/" + selector
	dir, base := seedShapeYoke(t, home)
	localDir, localBase := seedSrcRepo(t, home, "local/yoke", map[string]string{
		"README.md": "another checkout\n",
		"Makefile":  "test:\n\tgrep -q 'Hello, Shaping!' public/index.html\n\t@echo fixture-make-gate-ran\n",
	})

	call := func(tier, tool string, args map[string]any) *mcpsdk.CallToolResult {
		t.Helper()
		key := tier + "-" + tool
		res, err := connect(gatewayShapeCaller{tier: tier, user: tier + "@example.com", client: "Duet", task: key, key: key}).
			CallTool(ctx, &mcpsdk.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	cli := func(dst any, args ...string) {
		t.Helper()
		var out bytes.Buffer
		cmd := bashyShapeCmd()
		cmd.SetOut(&out)
		cmd.SetArgs(append(args, "--json"))
		if err := cmd.ExecuteContext(ctx); err != nil {
			t.Fatalf("shape %v: %v (%s)", args, err, &out)
		}
		if err := json.Unmarshal(out.Bytes(), dst); err != nil {
			t.Fatalf("shape %v: %v (%s)", args, err, &out)
		}
	}
	checkProposal := func(p src.PR, repo string) {
		t.Helper()
		stored, err := src.GetPR(home, p.ID)
		if err != nil || stored.Repo != repo || stored.State != src.PRStateOpen || stored.TestResult != "pass" ||
			!strings.Contains(stored.TestOutput, "fixture-gate-ran") {
			t.Fatalf("stored proposal = %+v, %v", stored, err)
		}
		if head, err := ygit.ResolveCommit(dir, stored.Head); err != nil || head == base || head != stored.HeadSHA {
			t.Fatalf("topic branch = %s, %v, PR = %+v", head, err, stored)
		}
		if live, err := ygit.ResolveCommit(dir, "HEAD"); err != nil || live != base {
			t.Fatalf("live checkout changed before approval: %s, %v", live, err)
		}
	}

	wish := map[string]any{"app": target, "request": "Add a greeting"}
	for _, tier := range []string{"member", "account"} {
		for tool, args := range map[string]map[string]any{
			"shape_wish": wish, "shape_approve": {"app": target, "id": "1"}, "shape_undo": {"app": target},
		} {
			res := call(tier, tool, args)
			if msg := res.Content[0].(*mcpsdk.TextContent).Text; !res.IsError ||
				!strings.Contains(msg, "require the host owner tier") || !strings.Contains(msg, "Ask the host owner") {
				t.Fatalf("%s %s = %s", tier, tool, msg)
			}
			if _, err := weave.GatewayTaskOnHost(tier + "-" + tool); err == nil {
				t.Fatalf("%s %s claimed a gateway task", tier, tool)
			}
		}
	}

	var proposal, preview src.PR
	decodeSourceResult(t, call("owner", "shape_wish", wish), &proposal)
	checkProposal(proposal, selector)
	// Use the short name against the PR filed under the full selector.
	idArgs := map[string]any{"app": "src/yoke", "id": proposal.ID}
	decodeSourceResult(t, call("owner", "shape_preview", idArgs), &preview)
	if preview.ID != proposal.ID || preview.HeadSHA != proposal.HeadSHA || preview.TestResult != "pass" {
		t.Fatalf("preview = %+v", preview)
	}
	wrong, err := connect(gatewayShapeCaller{tier: "owner", user: "owner@example.com", client: "Dots", task: "wrong-repo", key: "wrong-repo"}).
		CallTool(ctx, &mcpsdk.CallToolParams{Name: "shape_preview", Arguments: map[string]any{"app": "src/local/yoke", "id": proposal.ID}})
	if err != nil || !wrong.IsError || !strings.Contains(wrong.Content[0].(*mcpsdk.TextContent).Text, "belongs to "+target) {
		t.Fatalf("preview on the wrong checkout: %+v, %v", wrong, err)
	}
	var diff string
	decodeSourceResult(t, call("owner", "shape_diff", idArgs), &diff)
	if !strings.Contains(diff, "+Hello, Shaping!") {
		t.Fatalf("diff = %q", diff)
	}
	var proof struct{ Verdict string }
	decodeSourceResult(t, call("owner", "shape_verify", idArgs), &proof)
	if proof.Verdict != "pass" {
		t.Fatalf("verify = %+v", proof)
	}
	for tool, args := range map[string]map[string]any{"shape_approve": idArgs, "shape_undo": {"app": target}} {
		res := call("owner", tool, args)
		if gated := mcpGatedDecode(t, res); gated.State != yokemcp.GatedState {
			t.Fatalf("%s = %+v", tool, gated)
		}
		if _, err := weave.GatewayTaskOnHost("owner-" + tool); err == nil {
			t.Fatalf("%s claimed the pull route's task", tool)
		}
	}
	checkProposal(proposal, selector)

	// The approval conductor executes these exact shape command lines.
	undo, _ := atlas.LookupTypedTool("shape_undo")
	var closed src.PR
	cli(&closed, undo.Argv(target, "")[1:3]...)
	if closed.ID != proposal.ID || closed.State != src.PRStateClosed {
		t.Fatalf("undo = %+v", closed)
	}
	var open []src.PR
	cli(&open, "status", target)
	if len(open) != 0 {
		t.Fatalf("undo left an open proposal: %+v", open)
	}

	var local src.PR
	cli(&local, "wish", "src/yoke", "Add the greeting through the CLI")
	checkProposal(local, "yoke")
	cli(&preview, "preview", target, local.ID)
	if preview.ID != local.ID {
		t.Fatalf("CLI preview = %+v", preview)
	}
	cli(&proof, "verify", target, local.ID)
	approve, _ := atlas.LookupTypedTool("shape_approve")
	var merged src.PR
	cli(&merged, approve.Argv(target, local.ID)[1:4]...)
	if merged.State != src.PRStateMerged || merged.MergedSHA != local.HeadSHA {
		t.Fatalf("approve = %+v", merged)
	}
	if live, err := ygit.ResolveCommit(dir, "local"); err != nil || live != merged.MergedSHA {
		t.Fatalf("merged local = %s, %v", live, err)
	}
	if pristine, err := ygit.ResolveCommit(dir, "pristine"); err != nil || pristine != base {
		t.Fatalf("pristine changed: %s, %v", pristine, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "public", "index.html")); err != nil {
		t.Fatalf("merged greeting missing: %v", err)
	}

	var private src.PR
	cli(&private, "wish", "src/local/yoke", "Add a greeting to the local checkout")
	if head, err := ygit.ResolveCommit(localDir, private.Head); err != nil || head != private.HeadSHA ||
		head == localBase || private.Repo != "local/yoke" || private.TestResult != "pass" ||
		!strings.Contains(private.TestOutput, "fixture-make-gate-ran") {
		t.Fatalf("local checkout proposal = %+v, topic %s, %v", private, head, err)
	}
}

type shapeSourceFixture struct {
	home   string
	dir    string
	base   string
	notice *bytes.Buffer
	run    func(args ...string) (src.PR, error)
	runRaw func(args ...string) ([]byte, error)
}

func newShapeSourceFixture(t *testing.T) shapeSourceFixture {
	return shapeFixture(t, seedShapeYoke)
}
func shapeFixture(t *testing.T, seed func(*testing.T, string) (string, string)) shapeSourceFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses POSIX shell gates")
	}
	ctx, _ := gatewayTypedServer(t)
	home := src.Home()
	t.Setenv("BASHY_GATE", "")
	t.Setenv("BASHY_PRINCIPAL", "")
	t.Setenv("BASHY_AGENT", "")
	t.Setenv("BASHY_SHAPE_RUNNER", "/bin/sh")
	t.Setenv("GOPROXY", "off")
	oldActor := shapeAuthoredActor
	shapeAuthoredActor = func(string) (string, error) { return "fixture-owner", nil }
	t.Cleanup(func() { shapeAuthoredActor = oldActor })
	stubShapingAgent(t)
	var notice bytes.Buffer
	oldNotice := shapeSourceNotice
	shapeSourceNotice = &notice
	t.Cleanup(func() { shapeSourceNotice = oldNotice })
	dir, base := seed(t, home)

	runRaw := func(args ...string) ([]byte, error) {
		var out bytes.Buffer
		cmd := bashyShapeCmd()
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(append(args, "--json"))
		err := cmd.ExecuteContext(ctx)
		return out.Bytes(), err
	}
	run := func(args ...string) (src.PR, error) {
		raw, err := runRaw(args...)
		var pr src.PR
		if err != nil {
			return pr, err
		}
		return pr, json.Unmarshal(raw, &pr)
	}
	return shapeSourceFixture{home: home, dir: dir, base: base, notice: &notice, run: run, runRaw: runRaw}
}

func TestShapeSourceWishBuildsInIsolation(t *testing.T) {
	f := newShapeSourceFixture(t)
	pr, err := f.run("wish", "src/yoke", "Add a greeting")
	if err != nil {
		t.Fatal(err)
	}
	if pr.State != src.PRStateOpen || pr.HeadSHA == "" || pr.HeadSHA == f.base {
		t.Fatalf("proposal = %+v (base %s)", pr, f.base)
	}
	if head, err := ygit.ResolveCommit(f.dir, pr.Head); err != nil || head != pr.HeadSHA {
		t.Fatalf("topic branch %s = %s, %v; want %s", pr.Head, head, err, pr.HeadSHA)
	}
	if live, err := ygit.ResolveCommit(f.dir, "HEAD"); err != nil || live != f.base {
		t.Fatalf("live HEAD changed before approval: %s, %v; want %s", live, err, f.base)
	}
	if local, err := ygit.ResolveCommit(f.dir, "local"); err != nil || local != f.base {
		t.Fatalf("local branch changed before approval: %s, %v; want %s", local, err, f.base)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "public", "index.html")); !os.IsNotExist(err) {
		t.Fatalf("live working tree modified before approval: err=%v", err)
	}
}

func TestShapeSourceWishNamesBase(t *testing.T) {
	f := newShapeSourceFixture(t)
	if _, err := f.run("wish", "src/yoke", "Add a greeting"); err != nil {
		t.Fatal(err)
	}
	if got := f.notice.String(); !strings.Contains(got, f.base[:12]) || !strings.Contains(got, "bashy src upgrade yoke COMMIT") {
		t.Fatalf("base notice = %q; want %s and upgrade command", got, f.base[:12])
	}
}

func TestShapeSourceWishTitleAndAuthor(t *testing.T) {
	f := newShapeSourceFixture(t)
	long := "Add a greeting " + strings.Repeat("and more ", 30)
	pr, err := f.run("wish", "src/yoke", long+"\nSecond line with the detail.")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(pr.Title, "Second line") || len([]rune(pr.Title)) > 120 || !strings.HasPrefix(pr.Title, "Shape yoke: Add a greeting") {
		t.Fatalf("title = %q", pr.Title)
	}
	if pr.Author != "fake:worker" {
		t.Fatalf("author = %q; want fake:worker", pr.Author)
	}
}

func TestShapeSourceWishRecordsStoryTestsAfterGate(t *testing.T) {
	f := newShapeSourceFixture(t)
	pr, err := f.run("wish", "src/yoke", "Add a greeting", "--test", "echo story-test-ran")
	if err != nil {
		t.Fatal(err)
	}
	gateIdx := strings.Index(pr.TestOutput, "fixture-gate-ran")
	storyIdx := strings.Index(pr.TestOutput, "story-test-ran")
	if pr.TestResult != "pass" || gateIdx < 0 || storyIdx < 0 || gateIdx >= storyIdx {
		t.Fatalf("gate and story tests = %q %q", pr.TestResult, pr.TestOutput)
	}
}

func TestShapeSourceVerifyAndApproveRefuseFailedTest(t *testing.T) {
	f := newShapeSourceFixture(t)
	failed, err := f.run("wish", "src/yoke", "Change it again", "--test", "echo story-test-ran; exit 3")
	if err != nil || failed.TestResult != "fail" {
		t.Fatalf("failing story test must be recorded as fail: %+v, %v", failed, err)
	}
	if _, err := f.runRaw("verify", "src/yoke", failed.ID); err == nil || !strings.Contains(err.Error(), "failed its recorded repository gate") {
		t.Fatalf("verify of a proposal whose recorded test failed: %v", err)
	}
	if _, err := f.run("approve", "src/yoke", failed.ID); err == nil || !strings.Contains(err.Error(), "recorded test failed") {
		t.Fatalf("approve of a proposal whose recorded test failed: %v", err)
	}
	if local, err := ygit.ResolveCommit(f.dir, "local"); err != nil || local != f.base {
		t.Fatalf("local branch moved after refused approve: %s, %v", local, err)
	}
}

func TestShapeSourceApproveMergesIntoLocalOnly(t *testing.T) {
	f := newShapeSourceFixture(t)
	pr, err := f.run("wish", "src/yoke", "Add a greeting")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.runRaw("verify", "src/yoke", pr.ID); err != nil {
		t.Fatal(err)
	}
	merged, err := f.run("approve", "src/yoke", pr.ID)
	if err != nil {
		t.Fatal(err)
	}
	if merged.State != src.PRStateMerged || merged.MergedSHA != pr.HeadSHA {
		t.Fatalf("approve = %+v", merged)
	}
	if local, err := ygit.ResolveCommit(f.dir, "local"); err != nil || local != merged.MergedSHA {
		t.Fatalf("local = %s, %v; want %s", local, err, merged.MergedSHA)
	}
	if pristine, err := ygit.ResolveCommit(f.dir, "pristine"); err != nil || pristine != f.base {
		t.Fatalf("pristine moved: %s, %v; want %s", pristine, err, f.base)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "public", "index.html")); err != nil {
		t.Fatalf("merged greeting missing from local checkout: %v", err)
	}
}

func TestShapeSourceRefusesTestFlagOnApp(t *testing.T) {
	f := newShapeSourceFixture(t)
	if _, err := f.run("wish", "today", "A change to an app", "--test", "true", "--user", "fixture-owner"); err == nil || !strings.Contains(err.Error(), "bashy shape wish src/REPO REQUEST --test CMD") {
		t.Fatalf("--test on an app: %v", err)
	}
}

func TestShapeSourceUndoApprovedProposals(t *testing.T) {
	f := newShapeSourceFixture(t)
	newShapingDelegate = func(agent string) shape.Delegator {
		return stubShapingDelegate{agent: agent, includeTask: true}
	}

	pr1, err := f.run("wish", "src/yoke", "First approved change")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.runRaw("verify", "src/yoke", pr1.ID); err != nil {
		t.Fatal(err)
	}
	merged1, err := f.run("approve", "src/yoke", pr1.ID)
	if err != nil {
		t.Fatal(err)
	}

	pr2, err := f.run("wish", "src/yoke", "Second approved change")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.runRaw("verify", "src/yoke", pr2.ID); err != nil {
		t.Fatal(err)
	}
	merged2, err := f.run("approve", "src/yoke", pr2.ID)
	if err != nil {
		t.Fatal(err)
	}

	rawUndo2, err := f.runRaw("undo", "src/yoke")
	if err != nil {
		t.Fatalf("first undo: %v", err)
	}
	var undone2 struct {
		ID       string `json:"id"`
		State    string `json:"state"`
		UndoneBy string `json:"undone_by"`
		UndoneAt string `json:"undone_at"`
		UndoSHA  string `json:"undo_sha"`
	}
	if err := json.Unmarshal(rawUndo2, &undone2); err != nil {
		t.Fatal(err)
	}
	if undone2.ID != merged2.ID || undone2.State != "undone" || undone2.UndoneBy != "fixture-owner" || undone2.UndoneAt == "" || undone2.UndoSHA == "" {
		t.Fatalf("first undo record = %+v", undone2)
	}
	localAfterUndo2, err := ygit.ResolveCommit(f.dir, "local")
	if err != nil || localAfterUndo2 != undone2.UndoSHA || localAfterUndo2 == merged1.MergedSHA || localAfterUndo2 == merged2.MergedSHA {
		t.Fatalf("local after first undo = %s, %v; want new commit %s", localAfterUndo2, err, undone2.UndoSHA)
	}
	if anc, err := ygit.IsAncestor(f.dir, merged2.MergedSHA, localAfterUndo2); err != nil || !anc {
		t.Fatalf("first undo did not preserve history %s -> %s: %v, %v", merged2.MergedSHA, localAfterUndo2, anc, err)
	}
	bodyAfterUndo2, err := os.ReadFile(filepath.Join(f.dir, "public", "index.html"))
	if err != nil || !strings.Contains(string(bodyAfterUndo2), "First approved change") || strings.Contains(string(bodyAfterUndo2), "Second approved change") {
		t.Fatalf("tree after first undo = %q, %v", bodyAfterUndo2, err)
	}

	rawUndo1, err := f.runRaw("undo", "src/yoke")
	if err != nil {
		t.Fatalf("second undo: %v", err)
	}
	var undone1 struct {
		ID       string `json:"id"`
		State    string `json:"state"`
		UndoneBy string `json:"undone_by"`
		UndoneAt string `json:"undone_at"`
		UndoSHA  string `json:"undo_sha"`
	}
	if err := json.Unmarshal(rawUndo1, &undone1); err != nil {
		t.Fatal(err)
	}
	if undone1.ID != merged1.ID || undone1.State != "undone" || undone1.UndoneBy != "fixture-owner" || undone1.UndoneAt == "" || undone1.UndoSHA == "" {
		t.Fatalf("second undo record = %+v", undone1)
	}
	localAfterUndo1, err := ygit.ResolveCommit(f.dir, "local")
	if err != nil || localAfterUndo1 != undone1.UndoSHA || localAfterUndo1 == f.base {
		t.Fatalf("local after second undo = %s, %v; want new commit %s", localAfterUndo1, err, undone1.UndoSHA)
	}
	if anc, err := ygit.IsAncestor(f.dir, localAfterUndo2, localAfterUndo1); err != nil || !anc {
		t.Fatalf("second undo did not preserve history %s -> %s: %v, %v", localAfterUndo2, localAfterUndo1, anc, err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "public", "index.html")); !os.IsNotExist(err) {
		t.Fatalf("public/index.html still exists after undoing first proposal: %v", err)
	}
	if pristine, err := ygit.ResolveCommit(f.dir, "pristine"); err != nil || pristine != f.base {
		t.Fatalf("pristine moved: %s, %v; want %s", pristine, err, f.base)
	}
}

func TestShapeSourceUndoRefusesLaterCommitsOnTop(t *testing.T) {
	f := newShapeSourceFixture(t)
	pr, err := f.run("wish", "src/yoke", "Approved change")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.runRaw("verify", "src/yoke", pr.ID); err != nil {
		t.Fatal(err)
	}
	merged, err := f.run("approve", "src/yoke", pr.ID)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(f.dir, "NOTES.md"), []byte("manual follow-up\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ygit.Add(ygit.AddOptions{RepoPath: f.dir, All: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := ygit.Commit(ygit.CommitOptions{
		RepoPath:    f.dir,
		Message:     "manual commit on local",
		AuthorName:  "fixture-owner",
		AuthorEmail: "fixture-owner@example.invalid",
	}); err != nil {
		t.Fatal(err)
	}
	top, err := ygit.ResolveCommit(f.dir, "local")
	if err != nil || top == merged.MergedSHA {
		t.Fatalf("manual commit on local = %s, %v", top, err)
	}

	_, err = f.runRaw("undo", "src/yoke")
	if err == nil || !strings.Contains(err.Error(), top[:8]) || !strings.Contains(err.Error(), "manual commit on local") ||
		!strings.Contains(err.Error(), "bashy src log yoke") || !strings.Contains(err.Error(), "bashy src revert yoke") ||
		strings.Contains(err.Error(), "--apply") {
		t.Fatalf("undo with later commit on top = %v; want refusal naming %s, subject, and non-destructive inspection/preview commands without --apply", err, top[:8])
	}
	if cur, rerr := ygit.ResolveCommit(f.dir, "local"); rerr != nil || cur != top {
		t.Fatalf("local moved on refused undo: %s, %v; want %s", cur, rerr, top)
	}
	if stored, gerr := src.GetPR(f.home, pr.ID); gerr != nil || stored.State != src.PRStateMerged {
		t.Fatalf("PR record mutated on refused undo: %+v, %v", stored, gerr)
	}
	if pristine, perr := ygit.ResolveCommit(f.dir, "pristine"); perr != nil || pristine != f.base {
		t.Fatalf("pristine moved: %s, %v", pristine, perr)
	}
}

func TestShapeSourceUndoClosesOpenProposalFirst(t *testing.T) {
	f := newShapeSourceFixture(t)
	newShapingDelegate = func(agent string) shape.Delegator {
		return stubShapingDelegate{agent: agent, includeTask: true}
	}

	pr1, err := f.run("wish", "src/yoke", "Approved base change")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.runRaw("verify", "src/yoke", pr1.ID); err != nil {
		t.Fatal(err)
	}
	merged1, err := f.run("approve", "src/yoke", pr1.ID)
	if err != nil {
		t.Fatal(err)
	}

	openPR, err := f.run("wish", "src/yoke", "Open follow-up proposal")
	if err != nil {
		t.Fatal(err)
	}
	closed, err := f.run("undo", "src/yoke")
	if err != nil {
		t.Fatal(err)
	}
	if closed.ID != openPR.ID || closed.State != src.PRStateClosed {
		t.Fatalf("undo with open proposal = %+v; want closed %s", closed, openPR.ID)
	}
	if local, rerr := ygit.ResolveCommit(f.dir, "local"); rerr != nil || local != merged1.MergedSHA {
		t.Fatalf("local moved when closing open proposal: %s, %v; want %s", local, rerr, merged1.MergedSHA)
	}
	if stored1, gerr := src.GetPR(f.home, merged1.ID); gerr != nil || stored1.State != src.PRStateMerged {
		t.Fatalf("approved proposal changed when closing open proposal: %+v, %v", stored1, gerr)
	}
}

func TestShapeSourceUndoNothingToUndoNamesFix(t *testing.T) {
	f := newShapeSourceFixture(t)
	_, err := f.runRaw("undo", "src/yoke")
	if err == nil || !strings.Contains(err.Error(), "bashy shape wish src/yoke") {
		t.Fatalf("undo with nothing to undo = %v; want actionable fix naming bashy shape wish src/yoke", err)
	}
	if pristine, perr := ygit.ResolveCommit(f.dir, "pristine"); perr != nil || pristine != f.base {
		t.Fatalf("pristine moved: %s, %v", pristine, perr)
	}
}

type funcShapingDelegate func(req shape.DelegateRequest) (shape.DelegateResult, error)

func (fn funcShapingDelegate) Delegate(_ context.Context, req shape.DelegateRequest) (shape.DelegateResult, error) {
	return fn(req)
}

func TestShapeSourceReworkUpdatesProposalAndRerunsTest(t *testing.T) {
	f := newShapeSourceFixture(t)
	round := 0
	var reworkedAgent string
	var sawPriorFile bool
	newShapingDelegate = func(agent string) shape.Delegator {
		return funcShapingDelegate(func(req shape.DelegateRequest) (shape.DelegateResult, error) {
			round++
			if err := os.MkdirAll(filepath.Join(req.Dir, "public"), 0o755); err != nil {
				return shape.DelegateResult{}, err
			}
			if round == 1 {
				if err := os.WriteFile(filepath.Join(req.Dir, "round1.txt"), []byte("round-1\n"), 0o644); err != nil {
					return shape.DelegateResult{}, err
				}
				if err := os.WriteFile(filepath.Join(req.Dir, "public", "index.html"), []byte("Hello, Shaping!\ndraft\n"), 0o644); err != nil {
					return shape.DelegateResult{}, err
				}
			} else {
				reworkedAgent = req.Agent
				if _, err := os.Stat(filepath.Join(req.Dir, "round1.txt")); err == nil {
					sawPriorFile = true
				}
				if err := os.WriteFile(filepath.Join(req.Dir, "public", "index.html"), []byte("Hello, Shaping!\n"+req.Task+"\n"), 0o644); err != nil {
					return shape.DelegateResult{}, err
				}
			}
			return shape.DelegateResult{Agent: agent, Output: "COVERED:\n- Updated greeting"}, nil
		})
	}

	pr1, err := f.run("wish", "src/yoke", "Initial greeting\nExtra details", "--agent", "fake:author", "--test", "grep -q 'tighten wording' public/index.html && echo rework-story-test-ran")
	if err != nil {
		t.Fatal(err)
	}
	if pr1.TestResult != "fail" || pr1.Author != "fake:author" {
		t.Fatalf("initial proposal = %+v; want fail by fake:author", pr1)
	}

	pr2, err := f.run("wish", "src/yoke", "--rework", pr1.ID, "Please tighten wording")
	if err != nil {
		t.Fatalf("rework wish: %v", err)
	}
	if !sawPriorFile || reworkedAgent != "fake:author" {
		t.Fatalf("rework delegate sawPriorFile=%v agent=%q; want clone of proposal head and fake:author", sawPriorFile, reworkedAgent)
	}
	if pr2.ID != pr1.ID || pr2.Title != pr1.Title || pr2.Author != "fake:author" || pr2.State != src.PRStateOpen {
		t.Fatalf("reworked proposal metadata = %+v; want same ID/title/author as %+v", pr2, pr1)
	}
	if pr2.HeadSHA == pr1.HeadSHA {
		t.Fatalf("reworked head SHA did not advance: %s", pr2.HeadSHA)
	}
	if anc, err := ygit.IsAncestor(f.dir, pr1.HeadSHA, pr2.HeadSHA); err != nil || !anc {
		t.Fatalf("reworked commit %s does not descend from %s: %v, %v", pr2.HeadSHA, pr1.HeadSHA, anc, err)
	}
	gateIdx := strings.Index(pr2.TestOutput, "fixture-gate-ran")
	storyIdx := strings.Index(pr2.TestOutput, "rework-story-test-ran")
	if pr2.TestResult != "pass" || gateIdx < 0 || storyIdx < 0 || gateIdx >= storyIdx {
		t.Fatalf("rework test result/output = %q %q", pr2.TestResult, pr2.TestOutput)
	}
	if live, err := ygit.ResolveCommit(f.dir, "HEAD"); err != nil || live != f.base {
		t.Fatalf("live HEAD moved before approve: %s, %v", live, err)
	}
	if local, err := ygit.ResolveCommit(f.dir, "local"); err != nil || local != f.base {
		t.Fatalf("local moved before approve: %s, %v", local, err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "round1.txt")); !os.IsNotExist(err) {
		t.Fatalf("live working tree modified before approve: %v", err)
	}
}

func TestShapeSourceReworkFailedTestBlocksApprove(t *testing.T) {
	f := newShapeSourceFixture(t)
	round := 0
	newShapingDelegate = func(agent string) shape.Delegator {
		return funcShapingDelegate(func(req shape.DelegateRequest) (shape.DelegateResult, error) {
			round++
			if err := os.MkdirAll(filepath.Join(req.Dir, "public"), 0o755); err != nil {
				return shape.DelegateResult{}, err
			}
			body := "Hello, Shaping!\nmarker-ok\n"
			if round > 1 {
				body = "Hello, Shaping!\nmarker-removed\n"
			}
			if err := os.WriteFile(filepath.Join(req.Dir, "public", "index.html"), []byte(body), 0o644); err != nil {
				return shape.DelegateResult{}, err
			}
			return shape.DelegateResult{Agent: agent, Output: "COVERED:\n- Updated greeting"}, nil
		})
	}

	pr1, err := f.run("wish", "src/yoke", "Initial passing proposal", "--test", "grep -q 'marker-ok' public/index.html")
	if err != nil || pr1.TestResult != "pass" {
		t.Fatalf("initial proposal = %+v, %v; want pass", pr1, err)
	}

	pr2, err := f.run("wish", "src/yoke", "--rework", pr1.ID, "Drop the marker in rework")
	if err != nil {
		t.Fatalf("rework wish: %v", err)
	}
	if pr2.ID != pr1.ID || pr2.TestResult != "fail" {
		t.Fatalf("reworked proposal = %+v; want same ID with fail", pr2)
	}
	if _, err := f.runRaw("verify", "src/yoke", pr2.ID); err == nil || !strings.Contains(err.Error(), "failed its recorded repository gate") {
		t.Fatalf("verify after failed rework = %v", err)
	}
	if _, err := f.run("approve", "src/yoke", pr2.ID); err == nil || !strings.Contains(err.Error(), "recorded test failed") {
		t.Fatalf("approve after failed rework = %v", err)
	}
	if local, err := ygit.ResolveCommit(f.dir, "local"); err != nil || local != f.base {
		t.Fatalf("local moved after refused approve: %s, %v", local, err)
	}
}

func TestShapeSourceReworkRefusesNonOpenProposal(t *testing.T) {
	f := newShapeSourceFixture(t)
	newShapingDelegate = func(agent string) shape.Delegator {
		return stubShapingDelegate{agent: agent, includeTask: true}
	}

	closedPR, err := f.run("wish", "src/yoke", "Proposal to close")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.run("undo", "src/yoke"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.run("wish", "src/yoke", "--rework", closedPR.ID, "Rework closed"); err == nil ||
		!strings.Contains(err.Error(), "closed") || !strings.Contains(err.Error(), "bashy shape wish src/yoke") ||
		strings.Contains(err.Error(), "--apply") {
		t.Fatalf("rework of closed proposal = %v; want refusal naming state and bashy shape wish src/yoke", err)
	}

	mergedPR, err := f.run("wish", "src/yoke", "Proposal to approve")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.runRaw("verify", "src/yoke", mergedPR.ID); err != nil {
		t.Fatal(err)
	}
	merged, err := f.run("approve", "src/yoke", mergedPR.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.run("wish", "src/yoke", "--rework", merged.ID, "Rework merged"); err == nil ||
		!strings.Contains(err.Error(), "merged") || !strings.Contains(err.Error(), "bashy shape wish src/yoke") ||
		strings.Contains(err.Error(), "--apply") {
		t.Fatalf("rework of merged proposal = %v; want refusal naming state and bashy shape wish src/yoke", err)
	}
	if local, err := ygit.ResolveCommit(f.dir, "local"); err != nil || local != merged.MergedSHA {
		t.Fatalf("local moved after refused rework: %s, %v", local, err)
	}
}

func TestShapeSourceRefusesReworkFlagOnApp(t *testing.T) {
	f := newShapeSourceFixture(t)
	if _, err := f.run("wish", "today", "A note on an app", "--rework", "1", "--user", "fixture-owner"); err == nil ||
		!strings.Contains(err.Error(), "bashy shape wish src/REPO --rework ID NOTE") {
		t.Fatalf("--rework on an app = %v", err)
	}
}

func messageShapeFixture(t *testing.T, path string) shapeSourceFixture {
	f := shapeFixture(t, func(t *testing.T, home string) (string, string) {
		return seedSrcRepo(t, home, "github.com/qiangli/yoke", map[string]string{
			"go.mod":          "module fixture\n\ngo 1.24\n",
			"pkg/mbcmd/text":  "old",
			"pkg/mbcmd/mb.go": "package mbcmd\nimport _ \"embed\"\n//go:embed text\nvar Message string\n",
			"cmd/yoke-pack/main.go": `package main
import ("fmt"; "os"; "fixture/pkg/mbcmd")
func main(){if os.Args[1]=="mb"{fmt.Print(mbcmd.Message)}}
`,
			".bashy/gate":      "test -f pkg/mbcmd/text\n",
			"contract.bsh":     "@effects(\"read\")\n",
			"checks/smoke.bsh": "test -f pkg/mbcmd/text\n",
		})
	})
	newShapingDelegate = func(agent string) shape.Delegator { return stubShapingDelegate{agent: agent, view: path} }
	return f
}

func TestShapeSourceMessagePack(t *testing.T) {
	f := messageShapeFixture(t, "pkg/mbcmd/text")
	pr, err := f.run("wish", "src/yoke", "Change the message")
	packCheck(t, err)
	_, err = f.runRaw("verify", "src/yoke", pr.ID)
	packCheck(t, err)
	_, err = f.run("approve", "src/yoke", pr.ID)
	packCheck(t, err)
	p := yokeStore.Packs("mb")[0]
	if p.Program == "" || p.Problem != "" {
		t.Fatalf("active pack: %+v", p)
	}
	out, err := exec.Command(p.Program, "mb").CombinedOutput()
	if err != nil || string(out) != "Hello, Shaping!" {
		t.Fatal(string(out), err)
	}
	_, err = f.run("undo", "src/yoke")
	packCheck(t, err)
	if active := yokeStore.Packs("")[0]; active.Version != "" || active.Problem != "" {
		t.Fatalf("after undo: %+v", active)
	}
}

func TestShapeSourceFoundation(t *testing.T) {
	f := messageShapeFixture(t, "pkg/fleet/foundation.go")
	pr, err := f.run("wish", "src/yoke", "Change the foundation")
	packCheck(t, err)
	_, err = f.run("approve", "src/yoke", pr.ID)
	if err == nil || !strings.Contains(err.Error(), "needs a new bashy") {
		t.Fatal(err)
	}
	if yokeStore.Packs("")[0].Version != "" {
		t.Fatal("foundation activated")
	}
}
