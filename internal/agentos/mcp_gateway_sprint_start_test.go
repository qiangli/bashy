package agentos

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/policy/advice"
)

// The gate and the child's process-start check read one table: the argv's
// effects with the command it launches (atlas.ArgvEffects). `sprint start
// --instruction` starts the manager's session, so it is governed as that
// session (exec, spend) and waits for the person's approval; it was let
// through as a plain sprint call and refused one level down, where nobody
// could approve it.
func TestGatewaySprintStartInstructionWaitsForApproval(t *testing.T) {
	got := fakeMCPVerb(t)
	ctx, connect := mcpOutpostGatewayServer(t, "")
	for i, args := range [][]string{
		{"start", "5", "--owner", "robin", "--instruction", "go"},
		{"start", "5", "--instruction=go"},
	} {
		got.Calls = 0
		res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{fmt.Sprintf("task-start-%d", i), fmt.Sprintf("key-start-%d", i)}), "run_tool", map[string]any{"name": "sprint", "args": args})
		gated := mcpGatedDecode(t, res)
		if gated.State != yokemcp.GatedState || !slices.Contains(gated.Effects, atlas.EffSpend) || !slices.Contains(gated.Effects, atlas.EffExec) || got.Calls != 0 {
			t.Fatalf("%v: gated=%+v executed=%d", args, gated, got.Calls)
		}
	}
	// A start with no instruction launches nothing and stays a plain sprint call.
	got.Calls = 0
	res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{"task-plain", "key-plain"}), "run_tool", map[string]any{"name": "sprint", "args": []string{"start", "5"}})
	if out := mcpVerbDecode(t, res); res.IsError || out.ExitCode != 7 || got.Calls != 1 {
		t.Fatalf("plain start: %+v executed=%d", out, got.Calls)
	}
}

// One reading at both ends: what the gate groups is what the child checks.
func TestGatewayGateAndChildReadOneTable(t *testing.T) {
	p, err := loadGatewayPlan()
	if err != nil {
		t.Fatal(err)
	}
	for _, argv := range [][]string{
		{"sprint", "start", "5", "--instruction", "go"},
		{"sprint", "start", "5"},
		{"sprint", "board"},
		{"todo", "prepare", "5"},
		{"todo", "list"},
	} {
		_, effects := p.classify(argv)
		child := GatewayCommandEffects(append([]string{"bashy"}, argv...))
		if !sameEffects(effects, child) {
			t.Errorf("%v: gate reads %v, child reads %v", argv, effects, child)
		}
	}
}

func grantHostSend(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	// A separate host grant is outside the approved launch.
	if err := os.MkdirAll(filepath.Join(home, "defaults"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "defaults", "gateway-groups.yaml"), []byte("effects:\n  audit: [send]\n"), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestGatewayApprovedChildExcludesHostGrant(t *testing.T) {
	grantHostSend(t)
	p, err := loadGatewayPlan()
	if err != nil {
		t.Fatal(err)
	}
	if group := p.table.Group("", []string{atlas.EffSend}); group != "audit" {
		t.Fatalf("host send grant: %s", group)
	}
	in := yokemcp.RunToolInput{Name: "sprint", Args: []string{"start", "5", "--instruction", "go"}}
	p.admitted = gatewayArgv(in)
	old := gatewayVerbRun
	t.Cleanup(func() { gatewayVerbRun = old })
	called := false
	gatewayVerbRun = func(ctx context.Context, _ yokemcp.RunToolInput) (string, string, int) {
		called = true
		child, present, err := GatewayCapFromEnv(gatewayCapEnv(ctx))
		if err != nil || !present || len(child.Cap.Exceeded([]string{atlas.EffSend})) == 0 {
			t.Errorf("child must exclude host send grant: %+v present=%v err=%v", child, present, err)
		}
		return "", "", 0
	}
	out, err := p.run(context.Background(), in)
	if err != nil || out.ExitCode != 0 || !called {
		t.Fatalf("approved child: %+v called=%v err=%v", out, called, err)
	}
}

// The approval binds the exact argv. An approved run carries exactly the
// approved effects in its cap, and a changed argv under the same approval
// is refused before anything runs.
func TestGatewayApprovalBindsTheExactArgv(t *testing.T) {
	grantHostSend(t)
	approved := []string{"sprint", "start", "5", "--owner", "robin", "--instruction", "go"}
	p, err := loadGatewayPlan()
	if err != nil {
		t.Fatal(err)
	}
	in := yokemcp.RunToolInput{Name: "bashy", Args: approved, Dir: t.TempDir()}
	info, err := p.describe(context.Background(), in)
	if err != nil || info.Group != "approve" || info.Digest == "" {
		t.Fatalf("plan: %+v %v", info, err)
	}
	if err := rememberGatewayInput("task-bind", "key-bind", in, info.Digest); err != nil {
		t.Fatal(err)
	}
	var caps []advice.Cap
	var seen [][]string
	old := gatewayVerbRun
	t.Cleanup(func() { gatewayVerbRun = old })
	gatewayVerbRun = func(ctx context.Context, in yokemcp.RunToolInput) (string, string, int) {
		child, present, err := GatewayCapFromEnv(gatewayCapEnv(ctx))
		if err != nil || !present {
			t.Fatalf("child cap: %v %v", present, err)
		}
		caps = append(caps, child.Cap)
		seen = append(seen, append([]string{in.Name}, in.Args...))
		return "started", "", 0
	}
	run := func(args ...string) (int, string) {
		var stdout, stderr strings.Builder
		code := dispatchGateway(context.Background(), args, &stdout, &stderr)
		return code, stderr.String()
	}
	base := []string{"run", "--task", "task-bind", "--key", "key-bind", "--caller", "owner@example.test", "--approved-plan", info.Digest}
	// A changed argv under the same approval runs nothing.
	for _, changed := range [][]string{
		{"sprint", "start", "6", "--owner", "robin", "--instruction", "go"},
		{"sprint", "start", "5", "--owner", "robin", "--instruction", "go", "--force"},
		{"sprint", "start", "5", "--owner", "robin", "--instruction", "go on"},
	} {
		code, stderr := run(append(slices.Clone(base), append([]string{"--"}, changed...)...)...)
		if code != 126 || !strings.Contains(stderr, "the plan changed") || len(seen) != 0 {
			t.Fatalf("%v: code=%d stderr=%q ran=%v", changed, code, stderr, seen)
		}
	}
	// The exact argv runs, under a cap that holds the approved effects and
	// nothing wider.
	code, stderr := run(append(slices.Clone(base), append([]string{"--"}, approved...)...)...)
	if code != 0 || len(seen) != 1 || !slices.Equal(seen[0], append([]string{"sprint"}, approved[1:]...)) || len(caps) != 1 {
		t.Fatalf("approved run: code=%d stderr=%q ran=%v", code, stderr, seen)
	}
	_, gateEffects := p.classify(approved)
	for _, effect := range gateEffects {
		if over := caps[0].Exceeded([]string{effect}); len(over) > 0 {
			t.Errorf("approved run lacks %s: cap %v", effect, caps[0])
		}
	}
	for _, effect := range atlas.Effects() {
		if effect == atlas.EffPure || slices.Contains(gateEffects, effect) {
			continue
		}
		if over := caps[0].Exceeded([]string{effect}); len(over) == 0 {
			t.Errorf("approved run widened to %s: cap %v", effect, caps[0])
		}
	}
}

func sameEffects(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func TestGatewayPullAuditOutput(t *testing.T) {
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("BASHY_AUDIT", "off")
	old := gatewayVerbRun
	defer func() { gatewayVerbRun = old }()
	gatewayVerbRun = func(context.Context, yokemcp.RunToolInput) (string, string, int) { return "board", "warning", 0 }
	f, err := os.CreateTemp(t.TempDir(), "output")
	if err != nil {
		t.Fatal(err)
	}
	oldErr := os.Stderr
	defer func() { os.Stderr = oldErr; f.Close() }()
	os.Stderr = f
	code := dispatchGateway(t.Context(), []string{"run", "--", "sprint", "board"}, f, f)
	out, err := os.ReadFile(f.Name())
	if err != nil || code != 0 || string(out) != "boardwarning" {
		t.Fatalf("%d: %s %v", code, out, err)
	}
}
