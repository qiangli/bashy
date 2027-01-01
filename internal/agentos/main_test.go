package agentos

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bashsharp/bashsharp/cli"
	"github.com/qiangli/bashy/internal/tmpl"
	_ "github.com/qiangli/coreutils/cmds/all"
	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/principal"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/testenv"
)

// TestMain isolates the registered-command ring and the compiled host's
// attest sink for the WHOLE package: the catalog, listing, atlas and dispatch
// tests read the ring through registeredLookup/registeredNames, and a
// decorated call run through the compiled (shellrt) path resolves its attest
// sink lazily on first use (compiledAttestSink, attest.go) — both read a
// developer's real ~/.config/bashy directory unless redirected here first.
// Tests that need a populated ring, or want to assert on receipts, point
// BASHY_COMMANDS_DIR / BASHY_SKILLS_DIR at their own temp dir.
// toolFenceEchoEnv switches the test binary into a portable echo (polyglot_tool_row_test.go).
const toolFenceEchoEnv = "BASHY_TOOLFENCE_TEST_ECHO"

// tmplTestChildEnv switches the test binary into `bashy tmpl` (polyglot_tmpl_test.go).
const tmplTestChildEnv = "BASHY_TMPL_TEST_CHILD"

// isolationSentinel is defined in agentos.go (shipped code) so bashySelfPath
// compiles outside `go test`.

// Isolation roots installed by the top-level TestMain and the real values they
// shadow, so the shim-isolation test can confirm a write never reaches the
// real ~/.bashy/shims (shim_isolation_test.go).
var (
	testIsolatedBase    string
	testIsolatedShimDir string
	testRealHome        string
	testRealHomeSet     bool
	testRealShimDir     string
	testRealShimSet     bool
)

// foreignReExec reports whether this test binary was launched as something
// other than `go test` — e.g. a bashy self-exec path that resolved
// os.Executable() back to this binary and handed it shell or subcommand
// arguments (`probeShell` runs `<shell> -c "echo ok"`, `hasDAGTarget` runs
// `<self> dag …`, the podman machine would run `<self> podman info`, a
// tool-row launch runs `<self> --model … <prompt>`). Running m.Run() in such
// a child re-executes the ENTIRE suite, which re-triggers the same self-exec
// and forks until the host dies (observed: `agentos.test -c echo ok` recursing
// 250+ levels deep). This is the generic backstop for the memory rule that
// tests must never reach code that execs the bashy self path.
//
// A genuine `go test` invocation always carries at least one of the testing
// framework's own -test.* flags: the `go test` runner adds -test.timeout /
// -test.paniconexit0, and this package's helper re-execs pass an explicit
// -test.run=^Foo$ (which may ALSO carry trailing `-- <arg>` positionals — so
// the signal is the PRESENCE of one -test.* flag, not the absence of any
// non-test arg). A bare `agentos.test` with no arguments is the legitimate
// run-everything case. So: foreign iff there are arguments and none is -test.*.
func foreignReExec() bool {
	args := os.Args[1:]
	if len(args) == 0 {
		return false
	}
	for _, a := range args {
		if strings.HasPrefix(a, "-test.") {
			return false
		}
	}
	return true
}

func TestMain(m *testing.M) {
	if os.Getenv("BASHY_TEST_DATE_CHILD") == "1" {
		gatewayDateChild()
	}
	// Carrier helpers re-exec this binary; intercept them before the generic
	// foreign-re-exec guard and before package test isolation.
	cli.MaybeRunJobCarrierHelper()
	if os.Getenv("BASHY_TEST_SHORT_BUILD") == "1" {
		adapterBuildLimit = 4 * time.Second
	}
	RunAdapterBuilder()
	if path := os.Getenv("BASHY_TEST_HOLD_LOCK"); path != "" { // until it is killed
		if _, err := lockfile.TryAcquire(path, lockfile.Holder{Name: "test"}); err == nil {
			fmt.Println("held")
			time.Sleep(time.Minute)
		}
		os.Exit(1)
	}
	if os.Getenv("BASHY_TEST_SHAPING_CLI") == "1" && len(os.Args) > 1 && (os.Args[1] == "shape" || os.Args[1] == "todo") {
		preferredShapingAgent = func() string { return "fixture:replay" }
		newShapingDelegate = todayReplay
		if len(os.Args) > 3 && strings.HasPrefix(os.Args[3], shapeSrcPrefix) {
			newShapingDelegate = func(agent string) shape.Delegator {
				return stubShapingDelegate{agent: agent, includeTask: true}
			}
		}
		Dispatch()
		os.Exit(127)
	}
	if name := os.Getenv("BASHY_TEST_DELEGATION_DOOR"); name != "" && len(os.Args) > 1 && os.Args[1] == name {
		Dispatch()
		os.Exit(127)
	}
	// The shipped-tool tests (shipped_test.go) start a register.sh that
	// itself re-enters bashy (`commands add`): every descendant of the test
	// is this binary acting as bashy, whatever trampoline markers the shell
	// clears on the way down.
	if os.Getenv(shippedTestChildEnv) == "1" && len(os.Args) > 1 {
		cli.AgentOSDispatch = Dispatch
		cli.AgentOSWireExec = WireExec
		cli.AgentOSBashPPDefault = true
		cli.Main()
		os.Exit(0)
	}
	if os.Getenv("BASHY_GATEWAY_CHAT_TEST_CHILD") == "1" && len(os.Args) > 1 && os.Args[1] == "chat" {
		os.Exit(gatewayChatFixtureCLI())
	}
	// The supervisord integration tests re-exec this binary as a scripted
	// stand-in for the dag root (supervisord_test.go). Gated by its own env
	// var and checked first so its `dag … svc` argv reaches the child, not the
	// foreignReExec backstop below.
	if os.Getenv("BASHY_SUPERVISORD_TEST_CHILD") != "" {
		os.Exit(supervisordTestChild())
	}
	// The tmpl fence tests re-exec this binary as `bashy tmpl` (selfVerb
	// answers with os.Executable, which is the test binary here).
	if os.Getenv(tmplTestChildEnv) != "" && len(os.Args) > 1 && os.Args[1] == "tmpl" {
		os.Exit(tmpl.Main(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	if os.Getenv("BASHY_TEST_APPS_DOORS") != "" && len(os.Args) > 1 {
		switch os.Args[1] {
		case "approve", "site", "inventory", "commands", "secret":
			os.Exit(appsDoorFixture(os.Args[1:]))
		}
	}
	if os.Getenv("BASHY_TEST_INBOX_HOOK_CHILD") == "1" && len(os.Args) > 1 && os.Args[1] == "inbox-hook" {
		os.Exit(dispatchInboxHook(os.Args[2:]))
	}
	// Front-door adapter trampolines (runCommandAdapter) re-exec bashySelfPath()
	// — which resolves to this .test binary during in-process dispatch tests —
	// with BASHY_ADAPTER_EXEC=1 and `--bashsharp <adapter.bsh> <args...>`.
	// Skill fences re-exec the same processor after the CLI consumes the
	// adapter marker. The fence environment identifies that child invocation.
	skillProcessor := os.Getenv("BASHPP_FENCE_TYPE") == "skill" && len(os.Args) > 1 && os.Args[1] == "skills"
	if os.Getenv(adapterExecEnv) == "1" || os.Getenv(adapterInprocEnv) == "1" || skillProcessor {
		if os.Getenv("BASHY_TEST_FIXTURE_SHELL") == "1" {
			bus.ParentProcess = func(int) (int, bool) { return 0, false }
		}
		if code, handled := CheckGatewayProcessStart(os.Args[0], os.Args[1:], os.Stderr); handled {
			os.Exit(code)
		}
		cli.AgentOSDispatch = Dispatch
		cli.AgentOSWireExec = WireExec
		cli.AgentOSBashPPDefault = true
		cli.Main()
		os.Exit(0)
	}
	// Any invocation that is not `go test` — the toolFenceEchoEnv echo mode and
	// the generic foreignReExec backstop — echoes its arguments and exits 0
	// WITHOUT running the suite. Echoing (rather than just exiting) keeps the
	// toolFenceEchoEnv contract and also satisfies a probeShell that greps
	// stdout for "ok" in `<self> -c "echo ok"`. Placed before any isolation
	// setup so a re-exec never creates a /tmp dir.
	if os.Getenv(toolFenceEchoEnv) != "" || foreignReExec() {
		fmt.Println(strings.Join(os.Args[1:], " "))
		os.Exit(0)
	}

	os.Exit(runAgentOSTests(m))
}

func runAgentOSTests(m *testing.M) int {
	// The suite plays the PERSON unless a test sets an agent itself: an agent
	// identity inherited from the harness running `go test` (an agent session's
	// BASHY_INSTANCE, a CLAUDECODE marker) would make every local approval
	// decision an agent's, which needs the person's delegation (Sprint 791), so
	// the same suite would pass in CI and fail under an agent.
	// Only in the top-level process: helper re-execs inherit the cleared
	// environment plus whatever a test set on purpose (AI_AGENT=1).
	if os.Getenv("BASHY_TEST_AGENT_ENV_CLEARED") == "" {
		// BASHY_PRINCIPAL too: an agent principal alone names an agent to the
		// caller resolver and to the contact scope, also with every name empty.
		for _, k := range append([]string{"BASHY_AGENT", "BASHY_AGENT_ID", "WEAVE_AGENT", "BASHY_PRINCIPAL", "BASHY_INSTANCE", "BASHY_INSTANCE_UUID"}, fleet.MarkerEnvs()...) {
			os.Unsetenv(k)
		}
		// The rest of a live agent session (story 2c0c0c11): its session,
		// claim and delegation variables, every vendor session marker, and
		// each catalogued tool's session-id variables (the SessionEnv list
		// Tool.CurrentSession reads), so the suite is hermetic under any
		// vendor's session, not only one.
		if tools, err := fleet.New().Tools(true); err == nil {
			for _, tool := range tools {
				for _, k := range tool.CLI.Launch.SessionEnv {
					os.Unsetenv(k)
				}
			}
		}
		for _, kv := range os.Environ() {
			k, _, _ := strings.Cut(kv, "=")
			if agentSessionEnv(k) {
				os.Unsetenv(k)
			}
		}
		os.Setenv("BASHY_TEST_AGENT_ENV_CLEARED", "1")
	}
	// The harness PROCESS above `go test` is identity too: the first test to
	// dispatch through the front door found it, recorded it process-wide
	// (principal.RecordHarness) and every later test ran as that agent. Walk
	// no further than this binary, as in a plain shell, and start unrecorded.
	bus.ParentProcess = func(int) (int, bool) { return 0, false }
	principal.RecordHarness("")

	// Isolate the top-level process once so re-execs and built bashy
	// children inherit the test home. A short /tmp path also leaves room
	// for Unix socket names.
	if os.Getenv(isolationSentinel) == "" {
		testRealShimDir, testRealShimSet = os.LookupEnv("BASHY_SHIM_DIR")
		if home, herr := os.UserHomeDir(); herr == nil {
			testRealHome, testRealHomeSet = home, true
		}
		b, berr := os.MkdirTemp("/tmp", "bashy-agentos-")
		if berr != nil {
			b, berr = os.MkdirTemp("", "bashy-agentos-")
		}
		if berr != nil {
			panic(berr)
		}
		defer func() {
			// A shim install or a helper that calls os.Exit may leave
			// read-only directories in the parent-owned fixture.
			_ = filepath.WalkDir(b, func(p string, entry os.DirEntry, err error) error {
				if err == nil && entry.IsDir() {
					_ = os.Chmod(p, 0700)
				}
				return nil
			})
			if err := os.RemoveAll(b); err != nil {
				panic(err)
			}
		}()
		if err := testenv.IsolateHome(b); err != nil {
			panic(err)
		}
		os.Setenv(isolationSentinel, "1")
		os.Setenv("BASHY_TEST_ISOLATION_ROOT", b)
		testIsolatedBase = b
		testIsolatedShimDir = filepath.Join(b, "shims")
		_ = os.MkdirAll(testIsolatedShimDir, 0o755)
		_ = os.Setenv("BASHY_SHIM_DIR", testIsolatedShimDir)
		// Override explicit store settings a caller may already have exported.
		for _, store := range []string{
			"MB", "ROOM", "MEET", "MAILBOX", "COORD",
			"SPRINT", "FOREMAN", "RESOURCES", "HANDOFF", "TODO",
		} {
			p := filepath.Join(b, strings.ToLower(store))
			_ = os.MkdirAll(p, 0o700)
			_ = os.Setenv("BASHY_"+store+"_DIR", p)
		}
		_ = os.Setenv("BASHY_SPRINT_ANNOUNCE", "0")
	}

	// Helpers that exit inside m.Run cannot run a defer. Their parent
	// owns the enclosing tree and removes their private directories.
	dir, err := os.MkdirTemp(os.Getenv("BASHY_TEST_ISOLATION_ROOT"), "bashy-agentos-commands-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	os.Setenv("BASHY_COMMANDS_DIR", filepath.Join(dir, "commands"))
	os.Setenv("BASHY_COMMANDS_PATH", "")
	os.Setenv("BASHY_SKILLS_DIR", filepath.Join(dir, "skills"))
	// Service units and the supervisord control socket: a test that reaches
	// the monitor must never see the host's units or a host monitor.
	os.Setenv("BASHY_SERVICES_DIR", filepath.Join(dir, "services"))
	os.Setenv("BASHY_SERVICES_PATH", "")
	os.Setenv("BASHY_SUPERVISORD_SOCKET", filepath.Join(dir, "supervisord.sock"))
	// The self path is this test binary: a real ensure would re-run the whole
	// suite as `<test> podman info`, and an unstubbed sprint-owner launch would
	// register a detached `<test> foreman start --detach` session.
	// bashySelfPath itself never returns the installed bashy in a test, so
	// BASHY_SELF stays unset: programs a test starts would follow it too.
	ensurePodmanMachineHook = func(string) error { return nil }
	runSprintOwnerCommand = func(_ context.Context, path string, args []string, _ string, _ []string) ([]byte, error) {
		return nil, fmt.Errorf("refusing unstubbed sprint-owner launch in test: %s %s", path, strings.Join(args, " "))
	}
	return m.Run()
}

// agentSessionEnv names the variables a live agent session adds that the
// suite must not inherit: the bashy session, claim, delegation and trace
// variables and the vendor CLIs' session markers (story 2c0c0c11).
func agentSessionEnv(k string) bool {
	switch k {
	case "BASHY_SESSION_CLAIM", "BASHY_MODEL_SESSION", "BASHY_INSTANCE_FAMILY", "BASHY_INSTANCE_LABEL",
		"BASHY_FLEET_TOKEN", "BASHY_OUTPUT_PARENT", "BASHY_STAGE_TRACEPARENT", "BASHY_AGENT_MANIFEST",
		"BASHY_PATH_DELEGATION_CHAIN", "BASHY_PATH_DELEGATION_DEPTH":
		return true
	}
	return strings.HasPrefix(k, "CLAUDE_CODE_") || k == "CLAUDE_PID"
}
