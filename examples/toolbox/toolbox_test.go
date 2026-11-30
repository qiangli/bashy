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

func isolatedToolbox(t *testing.T) context.Context {
	t.Helper()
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
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GOPROXY", "off")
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
	toolbox(t, ctx, "grant", "counter-bridge")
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
	toolbox(t, ctx, "grant", record.Name)
	out = toolbox(t, ctx, "call", record.Name, "step", "--json")
	var call struct{ Result counterResult }
	if err := json.Unmarshal(out, &call); err != nil || call.Result.Count != 1 || call.Result.PID != os.Getpid() {
		t.Fatalf("HTTP call: %v\n%s", err, out)
	}
}
