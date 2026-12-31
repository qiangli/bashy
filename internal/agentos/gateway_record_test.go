package agentos

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/bus"
)

// gatewayRecordPipe is what a local program can hand a child: a record on a
// pipe, with no proof from the parent.
func gatewayRecordPipe(record bus.GatewayRecord) (*os.File, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	err = json.NewEncoder(w).Encode(record)
	w.Close()
	if err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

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
		if runtime.GOOS != "windows" {
			cmd.ExtraFiles = []*os.File{r}
		}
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
	if runtime.GOOS != "windows" {
		if err := os.NewFile(3, "record").Close(); err == nil {
			t.Error("record descriptor retained")
		}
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
		if runtime.GOOS != "windows" {
			cmd.ExtraFiles = []*os.File{r}
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
}

func TestGatewayRecordWindowsBranch(t *testing.T) {
	rec := bus.GatewayRecord{Owner: "owner@example.test", Client: "Duet"}
	winCmd := &exec.Cmd{Env: []string{"BASHY_GATEWAY_CAP=net,pure,read,write"}}
	offer, err := attachGatewayRecord("windows", winCmd, rec)
	if err != nil || offer != nil {
		t.Fatal(offer, err)
	}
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

func TestGatewayRecordRealOutpostServer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ExtraFiles owner pipe applies to Unix hosts; Windows uses TestGatewayRecordWindowsBranch")
	}
	root, ok := findBashySourceRoot(".")
	if !ok {
		t.Fatal("cannot locate bashy source root")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bashy")
	build := exec.CommandContext(t.Context(), "go", "build", "-buildvcs=false", "-o", bin, "./cmd/bashy")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/bashy: %v\n%s", err, out)
	}

	home := filepath.Join(dir, "home")
	matrixDir := filepath.Join(home, ".config", "matrix")
	if err := os.MkdirAll(matrixDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(matrixDir, "agent.json"),
		[]byte(`{"cloudbox":{"owner_email":"owner@example.test"},"service_sso":{"`+mcpGatewayApp+`":"`+mcpFixtureKey+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{
		"HOME=" + home,
		"USERPROFILE=" + home,
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"),
		"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
		"XDG_STATE_HOME=" + filepath.Join(home, ".local", "state"),
		"BASHY_HOME=" + filepath.Join(home, ".bashy"),
		"BASHY_HINTS=off",
		"BASHY_SPRINT_ANNOUNCE=0",
		"BASHY_ADAPTER_INPROC=1",
		"TMPDIR=" + dir,
		"PATH=/usr/bin:/bin",
		"USER=tester",
		"LOGNAME=tester",
	}

	startUnit := func(unitName string, serverArgs []string, extraEnv []string) string {
		t.Helper()
		var execYAML strings.Builder
		fmt.Fprintf(&execYAML, "name: %s\nkind: service\nexec:\n  - %q\n", unitName, bin)
		for _, a := range serverArgs {
			fmt.Fprintf(&execYAML, "  - %q\n", a)
		}
		if len(extraEnv) > 0 {
			execYAML.WriteString("env:\n")
			for _, kv := range extraEnv {
				k, v, _ := strings.Cut(kv, "=")
				fmt.Fprintf(&execYAML, "  %s: %q\n", k, v)
			}
		}
		execYAML.WriteString("restart:\n  policy: \"no\"\n")
		unitFile := filepath.Join(dir, unitName+".yaml")
		if err := os.WriteFile(unitFile, []byte(execYAML.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		addCmd := exec.CommandContext(t.Context(), bin, "service", "add", "-f", unitFile)
		addCmd.Dir, addCmd.Env = home, env
		if out, err := addCmd.CombinedOutput(); err != nil {
			t.Fatalf("service add %s: %v\n%s", unitName, err, out)
		}

		srv := exec.CommandContext(t.Context(), bin, "service", "run", unitName)
		srv.Dir, srv.Env = home, env
		stderr, err := srv.StderrPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := srv.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = srv.Process.Signal(os.Interrupt)
			done := make(chan struct{})
			go func() {
				_ = srv.Wait()
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				_ = srv.Process.Kill()
				<-done
			}
		})

		urlCh := make(chan string, 1)
		errCh := make(chan string, 1)
		go func() {
			var lines []string
			sc := bufio.NewScanner(stderr)
			for sc.Scan() {
				line := sc.Text()
				lines = append(lines, line)
				if _, addr, ok := strings.Cut(line, "listening on "); ok {
					select {
					case urlCh <- strings.TrimSpace(addr):
					default:
					}
				}
			}
			select {
			case errCh <- strings.Join(lines, "\n"):
			default:
			}
		}()

		select {
		case endpoint := <-urlCh:
			return endpoint
		case logs := <-errCh:
			t.Fatalf("%s exited before listening:\n%s", unitName, logs)
		case <-time.After(20 * time.Second):
			t.Fatalf("timed out waiting for %s to listen", unitName)
		}
		return ""
	}

	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	connectAt := func(endpoint string, rt http.RoundTripper) *mcpsdk.ClientSession {
		t.Helper()
		httpClient := &http.Client{Transport: rt}
		cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "real-outpost-test", Version: "1"}, nil).Connect(ctx,
			&mcpsdk.StreamableClientTransport{Endpoint: endpoint, HTTPClient: httpClient}, nil)
		if err != nil {
			t.Fatalf("connect %s: %v", endpoint, err)
		}
		t.Cleanup(func() { _ = cs.Close() })
		return cs
	}

	// Real outpost server: signed owner records "owner via client" on todo and
	// sprint cards; signed member is refused ("no" case 1).
	outpostURL := startUnit("mcp-outpost", []string{"mcp", "serve", "--outpost", "--transport", "http", "--listen", "127.0.0.1:0"}, nil)
	ownerCall := func(key, verb string, args ...string) string {
		t.Helper()
		cs := connectAt(outpostURL, gatewayShapeCaller{
			tier: siteTierOwner, user: "owner@example.test", client: "Duet",
			task: "real-task-" + key, key: "real-key-" + key,
		})
		res := mcpSessionCall(t, ctx, cs, "run_tool", map[string]any{"name": verb, "args": args})
		out := mcpVerbDecode(t, res)
		if res.IsError || out.ExitCode != 0 {
			t.Fatalf("%s %v: isErr=%v exit=%d stdout=%q stderr=%q", verb, args, res.IsError, out.ExitCode, out.Stdout, out.Stderr)
		}
		return out.Stdout
	}

	ownerCall("tadd", "todo", "add", "real item", "--user", "--id", "112233445566", "--reporter", "someone-else")
	memberCS := connectAt(outpostURL, gatewayShapeCaller{
		tier: siteTierMember, user: "member@example.test", circle: "team", client: "Duet",
		task: "real-task-member", key: "real-key-member",
	})
	if res := mcpSessionCall(t, ctx, memberCS, "run_tool", map[string]any{"name": "todo", "args": []string{"prepare", "--user", "11223344"}}); !res.IsError {
		t.Fatalf("member call unexpectedly succeeded: %+v", res)
	}

	if prepOut := ownerCall("tprep", "todo", "prepare", "--user", "11223344"); !strings.Contains(prepOut, "prepared by owner@example.test via Duet") {
		t.Fatalf("todo prepare output missing owner via client:\n%s", prepOut)
	}
	todoCard := ownerCall("tshow", "todo", "show", "--user", "11223344")
	for _, want := range []string{"by owner@example.test via Duet", "reporter  owner@example.test via Duet"} {
		if !strings.Contains(todoCard, want) {
			t.Fatalf("todo card missing %q:\n%s", want, todoCard)
		}
	}
	if strings.Contains(todoCard, "member@example.test") || strings.Contains(todoCard, "someone-else") {
		t.Fatalf("todo card recorded unverified name:\n%s", todoCard)
	}

	ownerCall("sadd", "sprint", "add", "real sprint")
	ownerCall("scom", "sprint", "comment", "1", "--author", "someone-else", "-m", "signed owner note")
	sprintCard := ownerCall("sshow", "sprint", "show", "1")
	if !strings.Contains(sprintCard, "owner@example.test (note) [gateway:Duet, started by person:owner@example.test]: signed owner note") {
		t.Fatalf("sprint card missing owner via client:\n%s", sprintCard)
	}

	// Real local server ("no" case 2): even with planted gateway caller/client
	// variables, a non-outpost server records no owner on todo or sprint cards.
	localURL := startUnit("mcp-local", []string{"mcp", "serve", "--transport", "http", "--listen", "127.0.0.1:0", "--tools", "all"}, []string{
		EnvGatewayCaller + "=forged@example.test",
		"BASHY_GATEWAY_CLIENT=Duet",
		gatewayRecordMarker + "=3",
	})
	localCS := connectAt(localURL, http.DefaultTransport)
	localCall := func(verb string, args ...string) string {
		t.Helper()
		res := mcpSessionCall(t, ctx, localCS, "run_tool", map[string]any{"name": verb, "args": args})
		out := mcpVerbDecode(t, res)
		if res.IsError || out.ExitCode != 0 {
			t.Fatalf("local %s %v: isErr=%v exit=%d stdout=%q stderr=%q", verb, args, res.IsError, out.ExitCode, out.Stdout, out.Stderr)
		}
		return out.Stdout
	}
	localCall("todo", "add", "local item", "--user", "--id", "998877665544")
	localCall("todo", "prepare", "--user", "99887766")
	localTodo := localCall("todo", "show", "--user", "99887766")
	if strings.Contains(localTodo, "forged@example.test") || strings.Contains(localTodo, "via Duet") {
		t.Fatalf("local todo card recorded gateway owner:\n%s", localTodo)
	}
	localCall("sprint", "comment", "1", "-m", "local sprint note")
	localSprint := localCall("sprint", "show", "1")
	for _, line := range strings.Split(localSprint, "\n") {
		if strings.Contains(line, "local sprint note") && (strings.Contains(line, "forged@example.test") || strings.Contains(line, "gateway:Duet")) {
			t.Fatalf("local sprint comment recorded gateway owner:\n%s", line)
		}
	}
}
