package agentos

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	ygit "github.com/qiangli/yoke/git"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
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

// A source wish records a short title, the agent that wrote it and the
// story's own tests, and says which commit it was built on.
func TestShapeSourceWishTitleAuthorTestsAndBase(t *testing.T) {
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
	_, base := seedShapeYoke(t, home)

	run := func(args ...string) (src.PR, error) {
		var out bytes.Buffer
		cmd := bashyShapeCmd()
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(append(args, "--json"))
		var pr src.PR
		if err := cmd.ExecuteContext(ctx); err != nil {
			return pr, err
		}
		return pr, json.Unmarshal(out.Bytes(), &pr)
	}
	long := "Add a greeting " + strings.Repeat("and more ", 30)
	pr, err := run("wish", "src/yoke", long+"\nSecond line with the detail.", "--test", "echo story-test-ran")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(pr.Title, "Second line") || len([]rune(pr.Title)) > 120 || !strings.HasPrefix(pr.Title, "Shape yoke: Add a greeting") {
		t.Fatalf("title = %q", pr.Title)
	}
	if pr.Author != "fake:worker" {
		t.Fatalf("author = %q", pr.Author)
	}
	if pr.TestResult != "pass" || !strings.Contains(pr.TestOutput, "fixture-gate-ran") || !strings.Contains(pr.TestOutput, "story-test-ran") {
		t.Fatalf("gate and story tests = %q %q", pr.TestResult, pr.TestOutput)
	}
	if got := notice.String(); !strings.Contains(got, base[:12]) || !strings.Contains(got, "bashy src upgrade yoke COMMIT") {
		t.Fatalf("base notice = %q", got)
	}
	failed, err := run("wish", "src/yoke", "Change it again", "--test", "echo story-test-ran; exit 3")
	if err != nil || failed.TestResult != "fail" {
		t.Fatalf("a failing story test must be recorded as a failure: %+v, %v", failed, err)
	}
	if _, err := run("verify", "src/yoke", failed.ID); err == nil || !strings.Contains(err.Error(), "failed its recorded repository gate") {
		t.Fatalf("verify of a proposal whose story test failed: %v", err)
	}
	if _, err := run("wish", "today", "A change to an app", "--test", "true", "--user", "fixture-owner"); err == nil || !strings.Contains(err.Error(), "bashy shape wish src/REPO REQUEST --test CMD") {
		t.Fatalf("--test on an app: %v", err)
	}
}
