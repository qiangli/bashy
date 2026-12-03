package agentos

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/policy/audit"
)

func mcpSessionClientWithDefault(t *testing.T, limit int, defaultTimeout time.Duration) (context.Context, *mcpsdk.ClientSession, *mcpShells, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	srv := yokemcp.NewServerWithOptions("test", "1", yokemcp.Options{Policy: &yokemcp.Policy{Audit: func(yokemcp.Record) {}}})
	shells := registerMCPShells(ctx, srv, limit, defaultTimeout)
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		cancel()
		ss.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close(); ss.Close(); cancel() })
	return ctx, cs, shells, cancel
}

func mcpSessionExecIn(t *testing.T, ctx context.Context, cs *mcpsdk.ClientSession, in shellExecInput) (shellExecOutput, time.Duration) {
	t.Helper()
	start := time.Now()
	out := mcpSessionDecode[shellExecOutput](t, mcpSessionCall(t, ctx, cs, "shell_exec", in))
	return out, time.Since(start)
}

// Portable on Unix and Windows: the shell's sleep is an in-process /
// process-group child either way, and the deadline must cut it.
func TestMCPSessionExecTimeoutMs(t *testing.T) {
	ctx, cs, _, _ := mcpSessionClientWithDefault(t, defaultMCPMaxOutput, 0)
	id := mcpSessionOpen(t, ctx, cs, shellOpenInput{})
	out, elapsed := mcpSessionExecIn(t, ctx, cs, shellExecInput{SessionID: id, Script: "echo before; sleep 30", TimeoutMs: 200})
	if out.ExitCode != mcpExecTimeoutExit {
		t.Fatalf("exit = %d, want %d: %+v", out.ExitCode, mcpExecTimeoutExit, out)
	}
	if out.Stdout != "before\n" {
		t.Fatalf("partial stdout lost: %+v", out)
	}
	if stderr, _ := out.Stderr.(string); !strings.Contains(stderr, "timed out") {
		t.Fatalf("stderr lacks timeout note: %+v", out)
	}
	if elapsed > 10*time.Second {
		t.Fatalf("call blocked %s past its 200ms timeout", elapsed)
	}
	// The session survives a timed-out call.
	if out := mcpSessionExec(t, ctx, cs, id, "echo ok"); out.Stdout != "ok\n" || out.ExitCode != 0 {
		t.Fatalf("session broken after timeout: %+v", out)
	}
}

func TestMCPSessionExecServeDefaultTimeout(t *testing.T) {
	ctx, cs, _, _ := mcpSessionClientWithDefault(t, defaultMCPMaxOutput, 200*time.Millisecond)
	id := mcpSessionOpen(t, ctx, cs, shellOpenInput{})
	// No timeout_ms: the serve-level default applies.
	out, elapsed := mcpSessionExecIn(t, ctx, cs, shellExecInput{SessionID: id, Script: "sleep 30"})
	if out.ExitCode != mcpExecTimeoutExit || elapsed > 10*time.Second {
		t.Fatalf("default timeout: %+v after %s", out, elapsed)
	}
	// timeout_ms overrides the default: a fast call succeeds.
	out, _ = mcpSessionExecIn(t, ctx, cs, shellExecInput{SessionID: id, Script: "echo ok", TimeoutMs: 5000})
	if out.ExitCode != 0 || out.Stdout != "ok\n" {
		t.Fatalf("per-call override: %+v", out)
	}
}

func TestMCPSessionExecNegativeTimeoutMs(t *testing.T) {
	ctx, cs, _, _ := mcpSessionClientWithDefault(t, defaultMCPMaxOutput, 0)
	id := mcpSessionOpen(t, ctx, cs, shellOpenInput{})
	out, _ := mcpSessionExecIn(t, ctx, cs, shellExecInput{SessionID: id, Script: "echo nope", TimeoutMs: -1})
	if out.ExitCode != 2 {
		t.Fatalf("negative timeout_ms exit = %d, want 2: %+v", out.ExitCode, out)
	}
}

// The deadline kills the whole process tree, not only the direct sleep:
// a background grandchild that would create a marker after the timeout
// must never run. Unix asserts the process-group kill; on Windows the
// same guarantee comes from the interpreter's Job Object and is covered
// by TestMCPSessionExecTimeoutMs returning at all.
func TestMCPSessionExecTimeoutKillsProcessTree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("marker probe uses Unix process-group semantics; Windows Job Object path covered by the portable timeout test")
	}
	ctx, cs, _, _ := mcpSessionClientWithDefault(t, defaultMCPMaxOutput, 0)
	id := mcpSessionOpen(t, ctx, cs, shellOpenInput{})
	marker := filepath.Join(t.TempDir(), "grandchild-ran")
	script := "(sleep 2; touch " + shellQuote(marker) + ") & echo started; sleep 30"
	out, _ := mcpSessionExecIn(t, ctx, cs, shellExecInput{SessionID: id, Script: script, TimeoutMs: 200})
	if out.ExitCode != mcpExecTimeoutExit {
		t.Fatalf("exit = %d, want %d: %+v", out.ExitCode, mcpExecTimeoutExit, out)
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(marker); err == nil {
			t.Fatal("grandchild survived the timeout and created its marker")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func decodeAllowError[T any](t *testing.T, r *mcpsdk.CallToolResult) T {
	t.Helper()
	b, err := json.Marshal(r.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var out T
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// Every exec tool on the front door honours timeout_ms: the bashy script
// tool and run_tool share the 124 + partial-output contract.
func TestMCPFrontDoorExecTimeouts(t *testing.T) {
	ringDir(t)
	ctx, cs, srv := mcpFrontClient(t, mcpTestOptions(t))
	registerMCPShells(ctx, srv, defaultMCPMaxOutput, 0)

	start := time.Now()
	out := decodeAllowError[yokemcp.RunToolOutput](t, mcpSessionCall(t, ctx, cs, "bashy", map[string]any{
		"script": "echo before; sleep 30", "timeout_ms": 200,
	}))
	if out.ExitCode != yokemcp.TimeoutExitCode || !strings.Contains(out.Stdout, "before") || !strings.Contains(out.Stderr, "timed out") {
		t.Fatalf("bashy script timeout: %+v", out)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("bashy script blocked %s", elapsed)
	}

	start = time.Now()
	out = decodeAllowError[yokemcp.RunToolOutput](t, mcpSessionCall(t, ctx, cs, "run_tool", map[string]any{
		"name": "sleep", "args": []string{"30"}, "timeout_ms": 200,
	}))
	if out.ExitCode != yokemcp.TimeoutExitCode {
		t.Fatalf("run_tool timeout: %+v", out)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("run_tool blocked %s", elapsed)
	}
}

// A timed-out shell_exec writes an audit record with exit 124 into the
// same hash-chained log as every other MCP call.
func TestMCPSessionExecTimeoutAuditRecord(t *testing.T) {
	ringDir(t)
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	t.Setenv("BASHY_AUDIT", path)
	opts, err := mcpOptions("", "default")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cs, srv := mcpFrontClient(t, opts)
	registerMCPShells(ctx, srv, defaultMCPMaxOutput, 0)
	id := mcpSessionOpen(t, ctx, cs, shellOpenInput{})
	out, _ := mcpSessionExecIn(t, ctx, cs, shellExecInput{SessionID: id, Script: "sleep 30", TimeoutMs: 200})
	if out.ExitCode != mcpExecTimeoutExit {
		t.Fatalf("exit = %d, want %d", out.ExitCode, mcpExecTimeoutExit)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var rec audit.Record
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatal(err)
		}
		if rec.Action == "mcp:shell_exec" && rec.Exit == mcpExecTimeoutExit && rec.Decision == "allow" {
			return
		}
	}
	t.Fatalf("no audit record with exit %d for shell_exec:\n%s", mcpExecTimeoutExit, data)
}

func TestMCPExecTimeoutFlagValidation(t *testing.T) {
	for _, args := range [][]string{
		{"serve", "--exec-timeout", "soon"},
		{"serve", "--exec-timeout", "-5s"},
		{"serve", "--exec-timeout=0s"},
	} {
		if code := dispatchMCP(args); code != 2 {
			t.Errorf("bashy mcp %s = %d, want 2", strings.Join(args, " "), code)
		}
	}
}
