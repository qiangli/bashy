package agentos

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/bus"
)

func TestGatewayRecordCaller(t *testing.T) {
	mcpFixtureConfig(t)
	for _, tier := range []string{siteTierOwner, siteTierMember, ""} {
		r := &http.Request{Header: make(http.Header)}
		(gatewayShapeCaller{tier: tier, user: "user@example.test", circle: "test", client: "Duet"}).stamp(r)
		c := (&siteMCP{outpost: true, stamp: mcpGatewayApp}).caller(r.Header)
		if tier == siteTierMember && (c.Principal != "user@example.test" || c.Circle != "test" || c.Tier != tier) {
			t.Fatal(c)
		}
		got := gatewayRunRecordFor(r.Header)
		var want bus.GatewayRecord
		if tier == siteTierOwner {
			want = bus.GatewayRecord{Owner: c.Principal, Client: "Duet"}
		}
		if got != want {
			t.Fatalf("%s: %+v want %+v", tier, got, want)
		}
		r.Header.Set("Remote-User", "different@example.test")
		if got := gatewayRunRecordFor(r.Header); got.Owner != "" {
			t.Fatal(got)
		}
	}
}

func TestGatewayRecordLabel(t *testing.T) {
	mcpFixtureConfig(t)
	r := &http.Request{Header: make(http.Header)}
	(gatewayShapeCaller{tier: siteTierOwner, user: "owner@example.test"}).stamp(r)
	for raw, want := range map[string]string{"Duet": "Duet", " dots ": "dots", "client-1.a_b": "client-1.a_b", "bad\nname": "", "<markup>": "", "-flag": "", strings.Repeat("x", 41): ""} {
		r.Header.Set(mcpGatewayClientHeader, raw)
		if got := gatewayRunRecordFor(r.Header); got.Owner != "owner@example.test" || got.Client != want {
			t.Fatalf("%q: %+v", raw, got)
		}
	}
}

func TestGatewayRecordCannotComeFromCallerFlag(t *testing.T) {
	t.Setenv(EnvGatewayCaller, "owner@example.test")
	t.Setenv("BASHY_GATEWAY_CLIENT", "Duet")
	if os.Getenv("TEST_RECORD_READER") == "" {
		r, err := gatewayRecordPipe(bus.GatewayRecord{Owner: "fixture@example.test"})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestGatewayRecordCannotComeFromCallerFlag$")
		cmd.Env = append(os.Environ(), "TEST_RECORD_READER=1", gatewayRecordMarker+"=3")
		cmd.ExtraFiles = []*os.File{r}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return
	}
	if err := readGatewayRecord(); err != nil {
		t.Fatal(err)
	}
	if _, ok := os.LookupEnv(gatewayRecordMarker); ok {
		t.Error("record marker retained")
	}
	if err := os.NewFile(3, "record").Close(); err == nil {
		t.Error("record descriptor retained")
	}
	ctx := WithGatewayCaller(context.Background(), "owner@example.test")
	if _, ok := ctx.Value(gatewayRecordKey{}).(bus.GatewayRecord); ok {
		t.Fatal("caller flag supplied a record")
	}
	if bus.DirectMCPParent() || bus.CurrentGatewayRecord().Owner != "" {
		t.Fatal("local command became an owner")
	}
}

func TestGatewayRecordOnlyOnSignedRunTool(t *testing.T) {
	ctx, connect := gatewayTypedServer(t)
	old := mcpVerbExec
	t.Cleanup(func() { mcpVerbExec = old })
	mcpVerbExec = func(ctx context.Context, argv []string, stdin, dir string) (string, string, int) {
		record, _ := ctx.Value(gatewayRecordKey{}).(bus.GatewayRecord)
		return record.String(), "", 0
	}
	for _, tier := range []string{siteTierMember, siteTierOwner} {
		caller := gatewayShapeCaller{tier: tier, user: "user@example.test", client: "Duet", task: "task-" + tier, key: "key-" + tier}
		res := mcpSessionCall(t, ctx, connect(caller), "run_tool", map[string]any{"name": "sprint", "args": []string{"board"}})
		if tier == siteTierMember {
			if !res.IsError {
				t.Fatal("member admitted")
			}
		} else if got := mcpVerbDecode(t, res); got.Stdout != "user@example.test via Duet" {
			t.Fatalf("owner: %+v", got)
		}
	}
}

func TestLocalMCPRecordIsolation(t *testing.T) {
	const role = "TEST_LOCAL_MCP_RECORD_ROLE"
	switch os.Getenv(role) {
	case "server":
		os.Unsetenv(EnvGatewayCap)
		if code := dispatchMCP([]string{"serve"}); code != 0 {
			t.Fatalf("local stdio server exited %d", code)
		}
		if bus.CurrentGatewayRecord().Owner != "" {
			t.Fatal("server recorded an owner")
		}
		if _, ok := os.LookupEnv(gatewayRecordMarker); ok {
			t.Error("server retained the marker")
		}
		// Exercise local dispatch independently of startup cleanup.
		t.Setenv(gatewayRecordMarker, "3")
		t.Setenv(role, "verb")
		out, stderr, code := mcpVerbExec(context.Background(), []string{os.Args[0], "-test.run=^TestLocalMCPRecordIsolation$"}, "", "")
		if code != 0 {
			t.Fatalf("local verb: %s%s", out, stderr)
		}
	case "verb":
		if _, denied := CheckGatewayProcessStart("bashy", []string{"todo", "list"}, os.Stderr); denied || bus.CurrentGatewayRecord().Owner != "" {
			t.Fatal("local verb did not run as a local caller")
		}
		if _, ok := os.LookupEnv(gatewayRecordMarker); ok {
			t.Fatal("local verb inherited the marker")
		}
	default:
		r, err := gatewayRecordPipe(bus.GatewayRecord{Owner: "fixture@example.test"})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestLocalMCPRecordIsolation$")
		cmd.Env = append(os.Environ(), role+"=server", gatewayRecordMarker+"=3", "BASHY_HOME="+t.TempDir())
		cmd.ExtraFiles = []*os.File{r}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
}

func TestGatewayRecordWindowsBranch(t *testing.T) {
	rec := bus.GatewayRecord{Owner: "owner@example.test", Client: "Duet"}
	winCmd := &exec.Cmd{Env: []string{"BASHY_GATEWAY_CAP=net,pure,read,write"}}
	cleanup, err := attachGatewayRecord("windows", winCmd, rec)
	if err != nil {
		t.Fatal(err)
	}
	cleanup()
	if len(winCmd.ExtraFiles) != 0 {
		t.Fatalf("windows attached ExtraFiles: %d", len(winCmd.ExtraFiles))
	}
	for _, kv := range winCmd.Env {
		if strings.HasPrefix(kv, gatewayRecordMarker+"=") || strings.Contains(kv, rec.Owner) {
			t.Fatalf("windows leaked marker or owner in env: %q", kv)
		}
	}

	oldOS := gatewayRecordOS
	gatewayRecordOS = "windows"
	t.Cleanup(func() { gatewayRecordOS = oldOS })
	t.Setenv("BASHY_TEST_FIXTURE_SHELL", "1")

	ctx, connect := gatewayTypedServer(t)
	owner := gatewayShapeCaller{tier: siteTierOwner, user: "owner@example.test", client: "Duet"}
	call := func(key, verb string, args ...string) string {
		t.Helper()
		c := owner
		c.task, c.key = "win-task-"+key, "win-key-"+key
		res := mcpSessionCall(t, ctx, connect(c), "run_tool", map[string]any{"name": verb, "args": args})
		out := mcpVerbDecode(t, res)
		if res.IsError || out.ExitCode != 0 {
			t.Fatalf("%s %v: err=%v exit=%d stdout=%q stderr=%q", verb, args, res.IsError, out.ExitCode, out.Stdout, out.Stderr)
		}
		return out.Stdout
	}
	call("tadd", "todo", "add", "windows item", "--user", "--id", "abcd1234abcd", "--reporter", "owner@example.test")
	prepOut := call("tprep", "todo", "prepare", "--user", "abcd1234")
	if !strings.Contains(prepOut, "prepared by assistant via gateway") || strings.Contains(prepOut, "owner@example.test") {
		t.Fatalf("todo prepare output: %q", prepOut)
	}
	todoShow := call("tshow", "todo", "show", "--user", "abcd1234")
	for _, want := range []string{"by assistant via gateway", "reporter  assistant via gateway"} {
		if !strings.Contains(todoShow, want) {
			t.Fatalf("todo show missing %q:\n%s", want, todoShow)
		}
	}
	if strings.Contains(todoShow, "owner@example.test") {
		t.Fatalf("todo show leaked owner:\n%s", todoShow)
	}

	call("sadd", "sprint", "add", "windows sprint")
	call("scom", "sprint", "comment", "1", "--author", "owner@example.test", "-m", "windows assistant note")
	sprintOut := call("sshow", "sprint", "show", "1")
	if !strings.Contains(sprintOut, "assistant via gateway (note) [gateway:unknown]: windows assistant note") {
		t.Fatalf("sprint show missing assistant attribution:\n%s", sprintOut)
	}
	if strings.Contains(sprintOut, "owner@example.test") || strings.Contains(sprintOut, "owner:") {
		t.Fatalf("sprint show leaked owner or local account:\n%s", sprintOut)
	}
}
