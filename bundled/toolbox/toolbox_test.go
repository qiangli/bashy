package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type counterResult struct {
	PID   int   `json:"pid"`
	Count int64 `json:"count"`
}

func counterServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "counter", Version: "1"}, nil)
	var count atomic.Int64
	mcp.AddTool(server, &mcp.Tool{Name: "step"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, counterResult, error) {
		return nil, counterResult{PID: os.Getpid(), Count: count.Add(1)}, nil
	})
	return server
}

func TestStdioFixture(t *testing.T) {
	if os.Getenv("TOOLBOX_STDIO_FIXTURE") != "1" {
		return
	}
	if err := counterServer().Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// moduleCache fills the module cache once, so that no first call reports a
// download between the lines a test reads as the answer.
var moduleCache = sync.OnceValues(func() ([]byte, error) {
	return exec.Command("go", "mod", "download").CombinedOutput()
})

func isolatedToolbox(t *testing.T) context.Context {
	t.Helper()
	if out, err := moduleCache(); err != nil {
		t.Fatalf("go mod download: %v: %s", err, out)
	}
	for _, name := range []string{"GOMODCACHE", "GOCACHE"} {
		out, err := exec.Command("go", "env", name).Output()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv(name, string(bytes.TrimSpace(out)))
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	t.Setenv("BASHY_ASK_DIR", filepath.Join(home, "ask"))
	t.Setenv("BASHY_AGENT", "")
	t.Setenv("BASHY_HINTS", "off")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GOPROXY", "off")
	fakeBashyApprove(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	return ctx
}

func toolbox(t *testing.T, ctx context.Context, args ...string) []byte {
	t.Helper()
	out, err := exec.CommandContext(ctx, "./bin/toolbox", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("toolbox %v: %v\n%s", args, err, out)
	}
	return out
}

func decideApproval(t *testing.T, ctx context.Context, decision, id string) {
	t.Helper()
	if _, status := runFixture(t, ctx, "bashy", "approve", decision, id); status != 0 {
		t.Fatalf("approve %s: exit %d", decision, status)
	}
}

func pendingGrant(t *testing.T, ctx context.Context, name string) string {
	t.Helper()
	out, status := runFixture(t, ctx, "./bin/toolbox", "grant", name, "--json")
	var fields struct {
		Name, Approval string
		Granted        bool
	}
	if err := json.Unmarshal(out, &fields); err != nil || status != 6 ||
		fields.Approval == "" || fields.Name != name || fields.Granted {
		t.Fatalf("grant: expected an approval and exit 6, got %d: %v\n%s", status, err, out)
	}
	return fields.Approval
}

func grantTool(t *testing.T, ctx context.Context, name string) {
	t.Helper()
	decideApproval(t, ctx, "allow", pendingGrant(t, ctx, name))
	toolbox(t, ctx, "grant", name)
}

func TestGrantApprovalDecision(t *testing.T) {
	ctx := isolatedToolbox(t)
	const name = "approval-probe"
	add := func() {
		t.Helper()
		toolbox(t, ctx, "add", name, "--secret", "TEST_TOKEN=fixture-token", "--", "bashy", "mcp", "serve", "--tools", "echo")
	}
	add()
	t.Setenv("BASHY_AGENT", "fixture-agent")
	id := pendingGrant(t, ctx, name)
	checkApproval(t, ctx, id, "grant "+name,
		[]string{"address:", "commit:", "licence:", "kind:mcp", "effects:read,write,exec,net"}, []string{"credentials"})
	out, err := exec.CommandContext(ctx, "bashy", "approve", "allow", id).CombinedOutput()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 ||
		!bytes.Contains(out, []byte("only the human")) {
		t.Fatalf("agent allow: %v\n%s", err, out)
	}
	if again := pendingGrant(t, ctx, name); again != id {
		t.Fatalf("grant retry returned %q, want %q", again, id)
	}
	t.Setenv("BASHY_AGENT", "")
	decideApproval(t, ctx, "deny", id)
	if _, status := runFixture(t, ctx, "./bin/toolbox", "grant", name, "--json"); status != 1 {
		t.Fatalf("denied grant exited %d, want 1", status)
	}
	toolbox(t, ctx, "rm", name)
	add()
	allowed := pendingGrant(t, ctx, name)
	if allowed == id {
		t.Fatal("a new attachment inherited the old decision")
	}
	decideApproval(t, ctx, "allow", allowed)
	for range 2 {
		record := decodeTool(t, toolbox(t, ctx, "grant", name, "--json"))
		if !record.Granted {
			t.Fatalf("approved grant: %+v", record)
		}
	}
	toolbox(t, ctx, "rm", name)
	add()
	if again := pendingGrant(t, ctx, name); again == allowed {
		t.Fatal("a new attachment inherited the old allow")
	}
}

func TestGrantRequiresTypedApproval(t *testing.T) {
	ctx := isolatedToolbox(t)
	const name = "legacy-grant"
	toolbox(t, ctx, "add", name, "--", "bashy", "mcp", "serve", "--tools", "echo")
	checkUnsupportedApproval(t, ctx, "grant", name, "--json")
	tools := attachedTools(t, ctx)
	if len(tools) != 1 || tools[0].Name != name || tools[0].Granted {
		t.Fatalf("older Bashy changed the grant: %+v", tools)
	}
}

func TestBridgeSharesChild(t *testing.T) {
	ctx := isolatedToolbox(t)
	t.Setenv("TOOLBOX_STDIO_FIXTURE", "1")
	testExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	toolbox(t, ctx, "add", "counter-bridge", "--", testExe, "-test.run=^TestStdioFixture$")
	refused, err := exec.CommandContext(ctx, "./bin/toolbox", "call", "counter-bridge", "step").CombinedOutput()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 || !bytes.Contains(refused, []byte("has no grant")) {
		t.Fatalf("ungranted call: %v\n%s", err, refused)
	}
	grantTool(t, ctx, "counter-bridge")
	called := toolbox(t, ctx, "call", "counter-bridge", "step", "--json")
	var direct struct{ Result counterResult }
	if err := json.Unmarshal(called, &direct); err != nil || direct.Result.Count != 1 {
		t.Fatalf("stdio call: %v\n%s", err, called)
	}

	bridge := exec.CommandContext(ctx, "./bin/toolbox", "serve", "counter-bridge", "--json")
	stdout, err := bridge.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	bridge.Stderr = os.Stderr
	if err := bridge.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if bridge.ProcessState == nil {
			bridge.Process.Kill()
			bridge.Wait()
		}
	})
	var endpoint struct{ Address string }
	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() {
		t.Fatalf("bridge did not report readiness: %v", scanner.Err())
	}
	if err := json.Unmarshal(scanner.Bytes(), &endpoint); err != nil || endpoint.Address == "" {
		t.Fatalf("bridge readiness: %v\n%s", err, scanner.Bytes())
	}

	var previousID string
	var pid int
	for count := int64(1); count <= 2; count++ {
		client := mcp.NewClient(&mcp.Implementation{Name: "bridge-probe", Version: "1"}, nil)
		session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint.Address}, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		if session.ID() == "" || session.ID() == previousID {
			t.Fatalf("expected distinct HTTP sessions, got %q after %q", session.ID(), previousID)
		}
		previousID = session.ID()
		tools, err := session.ListTools(ctx, nil)
		if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "step" {
			t.Fatalf("bridge tools: %v, %v", tools, err)
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "step"})
		if err != nil || result.IsError {
			t.Fatalf("bridge call: %v, %v", result, err)
		}
		data, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var step counterResult
		if err := json.Unmarshal(data, &step); err != nil {
			t.Fatal(err)
		}
		if step.Count != count || step.PID == 0 || (count == 2 && step.PID != pid) {
			t.Fatalf("session %d: expected shared pid %d and count %d, got %+v", count, pid, count, step)
		}
		pid = step.PID
		if err := session.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := bridge.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	bridge.Wait()
	address := endpoint.Address
	httpClient := &http.Client{Timeout: 250 * time.Millisecond}
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := httpClient.Get(address)
		if err != nil {
			break
		}
		resp.Body.Close()
		if time.Now().After(deadline) {
			t.Fatal("bridge listener survived launcher termination")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestHostedAttachment(t *testing.T) {
	ctx := isolatedToolbox(t)
	server := counterServer()
	host := httptest.NewServer(mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server }, nil))
	defer host.Close()
	out := toolbox(t, ctx, "add", host.URL, "--json")
	var record struct {
		Name, Address string
		Granted       bool
	}
	if err := json.Unmarshal(out, &record); err != nil || record.Name == "" || record.Address != host.URL || record.Granted {
		t.Fatalf("hosted registration: %v\n%s", err, out)
	}
	grantTool(t, ctx, record.Name)
	out = toolbox(t, ctx, "call", record.Name, "step", "--json")
	var call struct{ Result counterResult }
	if err := json.Unmarshal(out, &call); err != nil || call.Result.Count != 1 || call.Result.PID != os.Getpid() {
		t.Fatalf("HTTP call: %v\n%s", err, out)
	}
}
