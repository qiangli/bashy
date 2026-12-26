package startergate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/todo"
)

func freeVisitorAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	return addr
}

// Processes are confined to fixture homes and die before the fixture is removed.
func (g *gate) visitorProcess(t *testing.T, name string, cmd *exec.Cmd, address string) {
	t.Helper()
	log, err := os.Create(filepath.Join(g.scratch, name+".log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		log.Close()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	g.t.Cleanup(func() {
		_ = cmd.Process.Kill()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
		_ = log.Close()
	})
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		select {
		case err := <-done:
			b, _ := os.ReadFile(log.Name())
			t.Fatalf("%s stopped: %v %s", name, err, b)
		default:
		}
		c, err := net.DialTimeout("tcp", address, 100*time.Millisecond)
		if err == nil {
			c.Close()
			return
		}
	}
	b, _ := os.ReadFile(log.Name())
	t.Fatalf("%s did not listen: %s", name, b)
}

func (g *gate) visitorApp(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(g.ctx, filepath.Join(g.appDir, "bin", g.starter.Binary), args...)
	cmd.Dir = g.appDir
	cmd.Env = append(systemEnv(), "HOME="+g.owners["a"].home, "USERPROFILE="+g.owners["a"].home)
	g.recordAction("a", cmd.Args)
	return g.must(t, "shop "+args[0], capture(cmd, nil))
}

func (g *gate) visitorSiteSetup(t *testing.T) {
	g.visitorApp(t, "load", filepath.Join(g.appDir, g.starter.ShopData), "--json")
	raw := g.visitorApp(t, "start", "--json")
	var started struct {
		URL string `json:"url"`
	}
	if json.Unmarshal([]byte(raw), &started) != nil || started.URL == "" {
		t.Fatalf("shop start: %s", raw)
	}
	g.t.Cleanup(func() {
		cmd := exec.Command(filepath.Join(g.appDir, "bin", g.starter.Binary), "stop")
		cmd.Env = append(systemEnv(), "HOME="+g.owners["a"].home, "USERPROFILE="+g.owners["a"].home)
		_ = cmd.Run()
	})
	layer := filepath.Join(g.scratch, "site-layer")
	script := filepath.Join(g.root, "examples", "shaping", "website", "website.bsh")
	g.cli(t, "c", "--bashsharp", script, "enable", layer, "--site", started.URL, "--title", "Starter shop")
	config := filepath.Join(layer, "site.json")
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	cfg["visitor_questions"] = g.evidence.Mutation != "visitor-questions-off"
	writeJSON(t, config, cfg)
	build := g.appCommand(layer, "go", "build", "-o", filepath.Join(layer, "site-layer"), ".")
	build.Env = append(build.Env, "GOWORK=off")
	g.must(t, "build shipped website layer", capture(build, nil))
	address := freeVisitorAddress(t)
	layerCmd := exec.CommandContext(g.ctx, filepath.Join(layer, "site-layer"), "-addr", address)
	layerCmd.Dir, layerCmd.Env = layer, g.command(g.ctx, "c", nil).Env
	g.visitorProcess(t, "website-layer", layerCmd, address)
	g.siteURL = "http://" + address
	// Use the harness binary so the verifier has a fixed checker outside the candidate.
	// The build is the one the starter declares (spec/dag.md build ->
	// <binary>.bsh build: e.g. npm/tsc emit gitignored assets the server
	// embeds, then go build into bin/), copied to {output}; bin/ stays for
	// the dag test. The build is a bashy script on purpose: it proves the
	// verifier runs one.
	// Pass the prebuilt adapter root/cache and warm tool/npm caches explicitly
	// because shape verify runs buildScript in a sealed env that strips them;
	// without them `bashy npm` rebuilds toolchain/npm from seat c's sealed
	// GOPROXY and cannot locate the cached node runtime or npm cache.
	harness := filepath.Join(g.bin, executable("bashy"))
	var cacheExports string
	for _, k := range []string{"BASHY_BIN_CACHE", "npm_config_cache"} {
		if v := os.Getenv(k); v != "" {
			cacheExports += k + `="` + v + `"; `
		}
	}
	buildScript := `set -e; BASHY="$0"; BASHY_ADAPTERS_ROOT="` + g.bin + `"; BASHY_ADAPTER_CACHE="` + filepath.Join(g.bin, "cache") + `"; ` + cacheExports + `export BASHY BASHY_ADAPTERS_ROOT BASHY_ADAPTER_CACHE BASHY_BIN_CACHE npm_config_cache; "$BASHY" --bashsharp ./` + g.starter.Binary + `.bsh build; cp "bin/` + g.starter.Binary + `" "$1"`
	// A CLI app that is shaped is an installed command: register the base
	// build under the app's name, so first activation has a release
	// executable to retain for undo (the slot store requires one).
	g.cli(t, "c", "commands", "add", "starter",
		"--set", "exec.0="+filepath.Join(g.appDir, "bin", g.starter.Binary), "--set", "effects.0=read", "--set", "effects.1=write", "--set", "effects.2=net")
	g.cli(t, "c", "app", "add", "starter", "--set", "type=shaped", "--set", "source="+g.appDir,
		"--set", "shaping.kind=cli", "--set", "shaping.build.0="+harness, "--set", "shaping.build.1=-c",
		"--set", "shaping.build.2="+buildScript, "--set", "shaping.build.3="+harness, "--set", "shaping.build.4={output}",
		"--set", "shaping.test.0="+harness, "--set", "shaping.test.1=dag",
		"--set", "shaping.test.2=-f", "--set", "shaping.test.3="+filepath.Join(g.starter.SpecDir, "dag.md"), "--set", "shaping.test.4=test")
	g.cli(t, "c", "shape", "autonomy", "starter", "approve")
	g.cli(t, "c", "shape", "scope", "set", "edit", "--app", "starter", "--email", g.owners["a"].Email)
	// --outpost determines the caller tier from a stamp. No stamp => anonymous.
	// Without it, loopback is the local OWNER and would invalidate this test.
	_, port, _ := net.SplitHostPort(address)
	offline := exec.CommandContext(g.ctx, filepath.Join(g.bin, executable("outpost")), "apps", "add", "starter", "--scheme", "http", "--port", port, "--offline", "--json")
	offline.Env, offline.Dir = g.command(g.ctx, "c", nil).Env, g.owners["c"].home
	g.must(t, "isolated offline public-site registration (no daemon)", capture(offline, nil))
	g.evidence.Cases = append(g.evidence.Cases, caseResult{Name: "public_site_offline_registration", Status: "PASS"})
	address = freeVisitorAddress(t)
	var siteEnv []string
	if g.evidence.Mutation != "visitor-questions-off" {
		g.visitorTriageSetup(t)
		siteEnv = []string{"BASHY_AGENT=" + visitorIntakeAgent}
	}
	server := g.command(g.ctx, "c", siteEnv, "mcp", "serve", "--transport", "http", "--listen", address, "--tools", "site", "--site-dir", layer, "--site-app", "starter", "--outpost")
	g.visitorProcess(t, "site-mcp", server, address)
	g.evidence.Cases = append(g.evidence.Cases, caseResult{Name: "site_mcp_unsigned_transport", Status: "PASS"})
	g.siteMCPURL = "http://" + address + "/mcp"
	question, err := os.ReadFile(filepath.Join(g.appDir, g.pack.Source.Question))
	if err != nil {
		t.Fatal(err)
	}
	// The scenario file follows its question with a parenthetical fixture note.
	g.visitorQuestion, _, _ = strings.Cut(strings.TrimSpace(string(question)), "\n")
	if g.visitorQuestion != "Can I book on Saturday?" {
		t.Fatalf("unexpected visitor question in the pinned scenario: %q", g.visitorQuestion)
	}
	g.evidence.Decisions["site_setup"] = "website enable + shipped layer binary + offline public app registration + site MCP --outpost; direct unsigned loopback; no outpost daemon or satellite ingress"
}

func (g *gate) visitorOpenSite(t *testing.T) {
	// The fourth fake account has no circle membership. Its public request carries
	// no bearer credential or identity stamp, exactly like an anonymous visitor.
	g.recordAction("v", []string{"GET", g.siteURL})
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(g.siteURL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || resp.StatusCode != 200 || !strings.Contains(string(b), "_shaping/") {
		t.Fatalf("visitor did not open the shaped shop: status=%d err=%v", resp.StatusCode, err)
	}
}

func (g *gate) visitorMCP(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(g.ctx, 60*time.Second)
	t.Cleanup(cancel)
	client := mcp.NewClient(&mcp.Implementation{Name: "fake-visitor", Version: "1"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: g.siteMCPURL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func (g *gate) visitorBoundary(t *testing.T) {
	cs := g.visitorMCP(t)
	// A read-only shaping call is refused at the anonymous tier, proving this
	// client did not accidentally inherit the serving owner's loopback authority.
	for _, tool := range []struct {
		name string
		args map[string]any
	}{
		{"shape_pull", map[string]any{}}, {"shape_push", map[string]any{"base_revision": "fixture", "patch": "fixture", "why": "boundary probe", "expect": "refusal", "agent": "fake-visitor"}},
		{"shape_wish", map[string]any{"request": "boundary probe"}}, {"shape_verify", map[string]any{"id": "fixture"}}, {"shape_preview", map[string]any{"id": "fixture"}},
		{"shape_approve", map[string]any{"id": "fixture"}}, {"shape_undo", map[string]any{}},
	} {
		probe, err := cs.CallTool(g.ctx, &mcp.CallToolParams{Name: tool.name, Arguments: tool.args})
		text := ""
		if probe != nil {
			for _, c := range probe.Content {
				if c, ok := c.(*mcp.TextContent); ok {
					text += c.Text
				}
			}
		}
		if err != nil || probe == nil || !probe.IsError || !strings.Contains(text, "anonymous") || !strings.Contains(text, "refused") {
			t.Fatalf("%s anonymous boundary not proved: %v %s", tool.name, err, text)
		}
	}
}

const (
	visitorIntakeAgent = "fixture-site-intake"
	visitorTriageAgent = "fixture-triage-admin"
)

func (g *gate) visitorTriage(t *testing.T, agent, verb string, flags ...string) string {
	t.Helper()
	script := filepath.Join(g.root, "examples", "team-triage", "team-triage.bsh")
	env := []string{"TEAM_TRIAGE_BASHY_BIN=" + filepath.Join(g.bin, executable("bashy"))}
	if agent != "" {
		env = append(env, "BASHY_AGENT="+agent, "BASHY_PRINCIPAL="+g.owners["c"].Email)
	}
	args := append([]string{"--bashsharp", script, verb, "starter"}, flags...)
	return g.must(t, "team-triage "+verb, capture(g.command(g.ctx, "c", env, args...), nil))
}

func (g *gate) visitorTriageSetup(t *testing.T) {
	t.Helper()
	g.visitorTriage(t, "", "setup")
	g.cli(t, "c", "team", "assign", "admin:autofix", "--to", visitorTriageAgent)
	// Intake starts below the triage admin in the chain. The MCP transport
	// still derives the visitor's tier from the unsigned request.
	g.cli(t, "c", "team", "add", "intake", "--reports-to", "admin:autofix", "--scope", "host")
	g.cli(t, "c", "team", "assign", "intake", "--to", visitorIntakeAgent)
	path := strings.TrimSpace(g.cli(t, "c", "approve", "rules", "path", "starter"))
	want := filepath.Join(todo.AppRoot(filepath.Join(g.owners["c"].home, "bashy"), "starter"), "rules.yaml")
	if path != want {
		t.Fatalf("rules path = %q, want app fixture path %q", path, want)
	}
	const rules = `rules:
  - id: visitor-feature
    match: {kind: triage, labels: [site, visitor, feature]}
    allow: approve
`
	if err := os.WriteFile(path, []byte(rules), 0600); err != nil {
		t.Fatal(err)
	}
}

func (g *gate) pendingVisitorTriage(t *testing.T, itemID string) string {
	t.Helper()
	raw := g.cli(t, "c", "approve", "list", "--reports", "--json")
	var queue struct {
		Approvals []struct {
			ID     string
			State  string
			Holder string
			HeldAt string `json:"held_at"`
			Need   *ask.Need
		}
	}
	if err := json.Unmarshal([]byte(raw), &queue); err != nil {
		t.Fatalf("approve list: %v", err)
	}
	var ids []string
	for _, req := range queue.Approvals {
		if req.Need == nil || !slices.Contains(req.Need.Refs, "todo:"+itemID) {
			continue
		}
		if req.State != "pending" || req.Need.Kind != "triage" || req.Need.App != "starter" ||
			req.HeldAt != "admin:autofix" || req.Holder != visitorTriageAgent {
			t.Fatalf("todo %s: unexpected triage route: %s", itemID, raw)
		}
		ids = append(ids, req.ID)
	}
	if len(ids) != 1 || ids[0] == "" {
		t.Fatalf("todo %s: want one linked triage request, got %v", itemID, ids)
	}
	return ids[0]
}

func (g *gate) assertVisitorTriage(t *testing.T, itemID string) {
	t.Helper()
	g.visitorApproval = g.pendingVisitorTriage(t, itemID)
	dryRun := g.visitorTriage(t, visitorTriageAgent, "run", "--dry-run")
	for _, want := range []string{"would delegate " + itemID, "req=" + g.visitorApproval + ": rule visitor-feature"} {
		if !strings.Contains(dryRun, want) {
			t.Fatalf("team-triage dry-run missing %q: %s", want, dryRun)
		}
	}
	g.evidence.Cases = append(g.evidence.Cases, caseResult{Name: "visitor_triage_route_and_rule", Status: "PASS"})
}

func (g *gate) visitorAsk(t *testing.T) {
	cs := g.visitorMCP(t)
	store := todo.AppStore(filepath.Join(g.owners["c"].home, "bashy"), "starter")
	before := strings.TrimSpace(g.git(t, "-C", g.repo, "for-each-ref", "--format=%(refname) %(objectname)"))
	g.recordAction("v", []string{"site_request", "feature", g.visitorQuestion})
	result, err := cs.CallTool(g.ctx, &mcp.CallToolParams{Name: "site_request", Arguments: map[string]any{"kind": "feature", "question": g.visitorQuestion, "page": "/"}})
	if err != nil {
		t.Fatal(err)
	}
	text := ""
	for _, c := range result.Content {
		if c, ok := c.(*mcp.TextContent); ok {
			text += c.Text
		}
	}
	if g.evidence.Mutation == "visitor-questions-off" {
		after := strings.TrimSpace(g.git(t, "-C", g.repo, "for-each-ref", "--format=%(refname) %(objectname)"))
		rooms, _ := filepath.Glob(filepath.Join(g.owners["c"].home, ".bashy", "meet", "visitor-questions-*"))
		items, err := store.List()
		if err != nil {
			t.Fatal(err)
		}
		if !result.IsError || !strings.Contains(text, "does not take visitor questions") || before != after || len(rooms) != 0 || len(items) != 0 {
			t.Fatalf("visitor opt-out failed: %s storeChanged=%v rooms=%d appTodos=%d", text, before != after, len(rooms), len(items))
		}
		g.evidence.Decisions["visitor_opt_out"] = "refused at site_request; circle store HEAD unchanged; zero local visitor rooms; no admin/contractor send"
		t.Fatal("workflow FAIL at visitor_question: visitor questions disabled; no message sent")
	}
	var receipt struct {
		Accepted bool   `json:"accepted"`
		Filed    bool   `json:"filed"`
		Ref      string `json:"request_ref"`
	}
	if result.IsError || json.Unmarshal([]byte(text), &receipt) != nil || !receipt.Accepted || !receipt.Filed || receipt.Ref == "" {
		t.Fatalf("site_request failed: %s", text)
	}
	items, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	report := "<<<REQUEST\n" + g.visitorQuestion + "\nREQUEST>>>"
	var matches []string
	for _, item := range items {
		if item.Origin == "feedback:site" && item.Kind == "feature" &&
			strings.Contains(item.Body, fmt.Sprintf("Tier: %q\nRef: %q", "visitor", receipt.Ref)) &&
			strings.Contains(item.Body, report) {
			matches = append(matches, item.ID)
		}
	}
	if len(matches) != 1 {
		t.Fatalf("site_request %s: found %d matching fenced visitor feature todos in the app issue list, want 1", receipt.Ref, len(matches))
	}
	g.assertVisitorTriage(t, matches[0])
	g.visitorTodo, g.visitorRef = matches[0], receipt.Ref
	rooms, err := filepath.Glob(filepath.Join(g.owners["c"].home, ".bashy", "meet", "visitor-questions-*"))
	if err != nil || len(rooms) != 1 {
		t.Fatalf("visitor room count=%d err=%v", len(rooms), err)
	}
	g.visitorRoom = filepath.Base(rooms[0])
	g.evidence.Decisions["visitor_question"] = fmt.Sprintf("accepted request %s into %s; anonymous client", receipt.Ref, g.visitorRoom)
}

func (g *gate) visitorRead(t *testing.T) {
	g.cli(t, "a", "inbox", "--peek")
	raw := g.cli(t, "a", "meet", "read", g.visitorRoom, "--as", g.owners["a"].ID, "--peek", "--json")
	if strings.Count(raw, g.visitorQuestion) != 1 {
		t.Fatalf("admin did not read exactly one visitor question: %s", raw)
	}
	if _, err := os.Stat(filepath.Join(g.scratch, "harness-receipt")); !os.IsNotExist(err) {
		t.Fatal("visitor question dispatched harness before admin contact chat")
	}
	g.evidence.Decisions["admin_reads_question"] = "admin read exactly one quoted visitor question through inbox / meet read before contact chat"
}

func (g *gate) visitorDelegate(t *testing.T) {
	contractor := g.row["contractor"]
	agent := contractor.Adapter + ":" + contractor.Model
	g.cli(t, "c", "tools", "set", contractor.Adapter, "--set", "cli.binary="+filepath.Join(g.bin, executable("harness")))
	g.cli(t, "c", "model", "add", contractor.Model, "--provider", "openai", "--kind", "subscription", "--upstream", contractor.Model)
	rosters := filepath.Join(g.owners["c"].home, ".config", "bashy", "rosters")
	if err := os.MkdirAll(rosters, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rosters, "roles.yaml"), []byte(fmt.Sprintf("name: roles\nroles:\n  worker: %q\n", agent)), 0600); err != nil {
		t.Fatal(err)
	}

	// The triage wish allocates its own checkout. Restore the director's
	// harness config afterwards so its existing stages keep their fixture.
	config := filepath.Join(g.bin, executable("harness")) + ".json"
	original, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.WriteFile(config, original, 0600); err != nil {
			t.Error(err)
		}
	}()
	receipt := filepath.Join(g.scratch, "visitor-triage-harness-receipt")
	writeJSON(t, config, map[string]string{
		"git": gitBin(t), "candidate": ".", "patch": filepath.Join(g.starterDir, g.starter.Patch), "receipt": receipt,
	})

	// Unattended shaping is off by default: confirm the refusal before opting
	// this container's contractor seat in.
	triageScript := filepath.Join(g.root, "examples", "team-triage", "team-triage.bsh")
	triageEnv := []string{
		"TEAM_TRIAGE_BASHY_BIN=" + filepath.Join(g.bin, executable("bashy")),
		"BASHY_AGENT=" + visitorTriageAgent,
		"BASHY_PRINCIPAL=" + g.owners["c"].Email,
	}
	refusedCmd := g.command(g.ctx, "c", triageEnv, "--bashsharp", triageScript, "run", "starter")
	refusedOut, refusedErr := refusedCmd.CombinedOutput()
	if refusedErr == nil || !strings.Contains(string(refusedOut), "unattended shaping is off") {
		t.Fatalf("expected default unattended-shaping refusal before opt-in: err=%v out=%s", refusedErr, refusedOut)
	}
	g.cli(t, "c", "shape", "auto", "on")

	out := g.visitorTriage(t, visitorTriageAgent, "run")
	if !strings.Contains(out, "delegate "+g.visitorTodo) {
		t.Fatalf("team-triage did not delegate todo %s: %s", g.visitorTodo, out)
	}
	applied, err := os.ReadFile(receipt)
	if err != nil || !strings.HasPrefix(string(applied), "patch applied\n") {
		t.Fatalf("contractor patch receipt missing: %v", err)
	}
	status := g.visitorShapeStatus(t)
	var linked []shape.Candidate
	for _, candidate := range status.Candidates {
		if candidate.Todo == g.visitorTodo && candidate.Source.Kind == "feed" && candidate.Source.Ref == g.visitorTodo {
			linked = append(linked, candidate)
		}
	}
	if len(linked) != 1 || linked[0].ID == "" || linked[0].Rev == "" || linked[0].Status != shape.Ready {
		t.Fatalf("expected one ready candidate linked to todo %s, got %d: %+v", g.visitorTodo, len(linked), status.Candidates)
	}
	verifyCmd := g.command(g.ctx, "c", nil, "shape", "--json", "--user", g.owners["c"].Email, "verify", "starter", linked[0].ID)
	var stdout, stderr bytes.Buffer
	verifyCmd.Stdout = &stdout
	verifyCmd.Stderr = &stderr
	verifyErr := verifyCmd.Run()
	raw := stdout.String()
	if verifyErr != nil {
		var ev struct {
			Verdict *struct {
				Evidence string `json:"evidence"`
			} `json:"verdict"`
		}
		if json.Unmarshal(stdout.Bytes(), &ev) == nil && ev.Verdict != nil && ev.Verdict.Evidence != "" {
			if data, err := os.ReadFile(ev.Verdict.Evidence); err == nil {
				t.Fatalf("verify the triaged candidate: %v\nstderr=%s\nevidence:\n%s", verifyErr, stderr.String(), data)
			}
		}
		t.Fatalf("verify the triaged candidate: %v\nstdout=%s\nstderr=%s", verifyErr, raw, stderr.String())
	}
	var verified shape.Candidate
	if err := json.Unmarshal([]byte(raw), &verified); err != nil || verified.ID != linked[0].ID ||
		verified.TrackingItem != "todo:"+g.visitorTodo || verified.Status != shape.Verified ||
		verified.Verdict == nil || !verified.Verdict.Pass {
		t.Fatalf("shape verify: expected a passing verdict for %s: %v %s", linked[0].ID, err, raw)
	}
	g.visitorCandidate = verified.ID
	g.evidence.Decisions["visitor_triage_candidate"] = verified.ID
}

func (g *gate) visitorApproveView(t *testing.T, id string) (string, *ask.Decision) {
	t.Helper()
	var view struct {
		State    string
		Decision *ask.Decision
	}
	raw := g.cli(t, "c", "approve", "show", id, "--json")
	if err := json.Unmarshal([]byte(raw), &view); err != nil {
		t.Fatalf("approve show %s: %v", id, err)
	}
	return view.State, view.Decision
}

func (g *gate) visitorShapeStatus(t *testing.T) shape.Status {
	t.Helper()
	var status shape.Status
	raw := g.cli(t, "c", "shape", "--json", "--user", g.owners["c"].Email, "status", "starter")
	if err := json.Unmarshal([]byte(raw), &status); err != nil {
		t.Fatalf("shape status: %v", err)
	}
	return status
}

func (g *gate) visitorRequestStatus(t *testing.T, cs *mcp.ClientSession, ref, status, reply string) {
	t.Helper()
	g.recordAction("v", []string{"site_request_status", ref})
	result, err := cs.CallTool(g.ctx, &mcp.CallToolParams{Name: "site_request_status", Arguments: map[string]any{"ref": ref}})
	if err != nil || result.IsError {
		t.Fatalf("site_request_status: %v %+v", err, result)
	}
	payload, err := json.Marshal(result.StructuredContent)
	var got struct{ Status, Reply string }
	if err != nil || json.Unmarshal(payload, &got) != nil || got.Status != status || got.Reply != reply {
		t.Fatalf("site_request_status: want %q with reply %q, got %s", status, reply, payload)
	}
}

func (g *gate) visitorResolve(t *testing.T) {
	_, decision := g.visitorApproveView(t, g.visitorApproval)
	if decision == nil || !decision.Allowed() || decision.RuleID != "visitor-feature" {
		t.Fatalf("triage approval did not record visitor-feature: %+v", decision)
	}
	store := todo.AppStore(filepath.Join(g.owners["c"].home, "bashy"), "starter")
	item, err := todo.ResolveRef(store, g.visitorTodo)
	if err != nil || !strings.Contains(item.Body, "[triage] team-triage: delegate "+g.visitorTodo) ||
		!strings.Contains(item.Body, "for starter: rule visitor-feature") {
		t.Fatalf("todo missing delegated rule note: %+v, %v", item, err)
	}
	g.evidence.Decisions["visitor_triage_rule"] = decision.RuleID
	cs := g.visitorMCP(t)
	g.visitorRequestStatus(t, cs, g.visitorRef, "filed", "")

	before := g.visitorShapeStatus(t).Active
	raw := g.cli(t, "c", "shape", "--json", "--user", g.owners["c"].Email, "approve", "starter", g.visitorCandidate)
	var approved shape.Candidate
	if err := json.Unmarshal([]byte(raw), &approved); err != nil || approved.ID != g.visitorCandidate ||
		approved.Status != shape.Approved || approved.Rev == "" || approved.Rev == before {
		t.Fatalf("owner approval did not approve the triage candidate: %v %s", err, raw)
	}
	active := g.visitorShapeStatus(t)
	if active.Active != approved.Rev || active.Host == nil || active.Host.SourceRevision != approved.Rev ||
		active.Host.Pending || active.Host.Path == "" {
		t.Fatalf("approved revision has no active CLI artifact: %+v", active.Host)
	}
	if artifact, err := os.Stat(active.Host.Path); err != nil || !artifact.Mode().IsRegular() {
		t.Fatalf("active CLI artifact is missing: %v", err)
	}
	g.evidence.Decisions["visitor_active_revision"] = approved.Rev

	const reply = "Saturday booking is now available."
	g.cli(t, "c", "todo", "--app", "starter", "resolve", item.ID, reply)
	closed, err := todo.ResolveRef(store, item.ID)
	if err != nil || closed.Status != todo.StatusDone || closed.Resolution != reply ||
		closed.Created.IsZero() || closed.Closed == nil || closed.Closed.Before(closed.Created) {
		t.Fatalf("todo closure missing its reply or timestamps: %+v, %v", closed, err)
	}
	g.visitorRequestStatus(t, cs, g.visitorRef, "done", reply)
	g.evidence.Decisions["visitor_filing_to_close"] = closed.Closed.Sub(closed.Created).String()
}

func (g *gate) visitorOwnerOnly(t *testing.T) {
	// Both requests carry the site/visitor/feature labels. Switch the fixture
	// policy after the first decision to exercise an owner-only label rule.
	path := strings.TrimSpace(g.cli(t, "c", "approve", "rules", "path", "starter"))
	const rules = `rules:
  - id: visitor-owner-only
    match: {kind: triage, labels: [site, visitor, feature]}
    allow: owner
`
	if err := os.WriteFile(path, []byte(rules), 0600); err != nil {
		t.Fatal(err)
	}
	const question = "Can I get a 20 percent discount?"
	g.recordAction("v", []string{"site_request", "feature", question})
	cs := g.visitorMCP(t)
	result, err := cs.CallTool(g.ctx, &mcp.CallToolParams{Name: "site_request", Arguments: map[string]any{"kind": "feature", "question": question, "page": "/"}})
	if err != nil || result.IsError {
		t.Fatalf("site_request: %v %+v", err, result)
	}
	payload, err := json.Marshal(result.StructuredContent)
	var receipt struct {
		Filed bool
		Ref   string `json:"request_ref"`
	}
	if err != nil || json.Unmarshal(payload, &receipt) != nil || !receipt.Filed || receipt.Ref == "" {
		t.Fatalf("discount request was not filed: %s", payload)
	}
	store := todo.AppStore(filepath.Join(g.owners["c"].home, "bashy"), "starter")
	items, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, item := range items {
		if item.Origin == "feedback:site" && strings.Contains(item.Body, fmt.Sprintf("Ref: %q", receipt.Ref)) {
			ids = append(ids, item.ID)
		}
	}
	if len(ids) != 1 {
		t.Fatalf("want one todo for discount receipt %s, got %v", receipt.Ref, ids)
	}
	id := ids[0]
	req := g.pendingVisitorTriage(t, id)
	before := g.visitorShapeStatus(t)
	out := g.visitorTriage(t, visitorTriageAgent, "run")
	state, decision := g.visitorApproveView(t, req)
	after := g.visitorShapeStatus(t)
	if !strings.Contains(out, "escalate "+id+" ") || state != "pending" || decision != nil ||
		after.Active != before.Active || len(after.Candidates) != len(before.Candidates) ||
		slices.ContainsFunc(after.Candidates, func(candidate shape.Candidate) bool { return candidate.Todo == id }) {
		t.Fatalf("owner-only request did not stay pending without shaping: state=%s decision=%+v triage=%s", state, decision, out)
	}
	g.visitorRequestStatus(t, cs, receipt.Ref, "filed", "")
}
