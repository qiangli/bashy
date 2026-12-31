package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/bash/expand"
	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/syntax"
	"github.com/qiangli/bashy/internal/gatewaypolicy"
	"github.com/qiangli/coreutils/multicall"
	"github.com/qiangli/coreutils/tool"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/core/registered"
	"github.com/qiangli/yoke/pkg/dag"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/policy/advice"
)

type gatewayPlanKey struct{}
type gatewayPlan struct {
	admitted     []string // exact approve-group argv for this preview or settled approval
	preview      bool
	networkGated bool // single request, set by the typed handler after an offline cache miss
	audit        func(yokemcp.Record)
	table        *gatewaypolicy.Table
	commands     []yokemcp.RegisteredCommand
}

func loadGatewayPlan() (*gatewayPlan, error) {
	table, err := gatewaypolicy.Load()
	if err != nil {
		return nil, err
	}
	commands, err := mcpRegisteredCommands()
	return &gatewayPlan{table: table, commands: commands}, err
}

func gatewayArgv(in yokemcp.RunToolInput) []string {
	if in.Name == "bashy" && len(in.Args) > 0 {
		return in.Args
	}
	return append([]string{in.Name}, in.Args...)
}

func (p *gatewayPlan) registered(name string) *yokemcp.RegisteredCommand {
	if tool.Lookup(name) != nil {
		return nil
	}
	for i := range p.commands {
		if p.commands[i].Name == name {
			return &p.commands[i]
		}
	}
	return nil
}

func (p *gatewayPlan) classify(argv []string) (group string, effects []string) {
	name := argv[0]
	if name == "gateway" || name == "bashy" || strings.ContainsAny(name, `/\`) {
		return "", nil
	}
	if p.external(name) {
		effects = []string{atlas.EffExec}
	} else if cmd := p.registered(name); cmd != nil {
		if len(cmd.Effects) == 0 {
			return "undeclared", nil
		}
		effects = cmd.Effects
	} else {
		entry, ok := gatewayEntry(name)
		if !ok || tool.Lookup(name) == nil && !gatewayVerb(name) {
			// Explicit never names are refused even on builds without the command.
			if p.table.Override(name) == "never" {
				return "never", nil
			}
			return "", nil
		}
		// Match the process-start check, including any manager this argv launches.
		effects = atlas.ArgvEffects(argv, entry.Effects)
		return p.table.GroupArgv(name, atlas.NarrowEffects(argv, entry.Effects), effects), effects
	}
	return p.table.Group(name, effects), effects
}

func gatewayDenied(name, group string, effects []string) *mcpsdk.CallToolResult {
	if group == "approve" {
		if len(effects) == 0 {
			effects = []string{atlas.EffWrite}
		}
		return yokemcp.GatedResult(effects)
	}
	if group == "allow" || group == "audit" {
		return nil
	}
	out := yokemcp.RunToolOutput{ExitCode: 127, Stderr: gatewayUnknownCommand(name)}
	if group == "undeclared" {
		out.Stderr = fmt.Sprintf("run_tool: registered command %q has no declared effects. Call list_tools for commands with declared effects.\n", name)
	}
	if group == "never" {
		out.ExitCode = 126
		out.Stderr = fmt.Sprintf("run_tool: %q is in the never group; run it at the machine.\n", name)
	}
	res := mcpGatewayRefusal(out.Stderr)
	res.StructuredContent = out
	return res
}

func gatewayGroupGate(policy *yokemcp.Policy) mcpsdk.Middleware {
	return func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
		return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
			call, ok := req.(*mcpsdk.CallToolRequest)
			if method != "tools/call" || !ok || call.Params == nil || (call.Params.Name != "run_tool" && call.Params.Name != "ui") {
				return next(ctx, method, req)
			}
			var in yokemcp.RunToolInput
			if err := json.Unmarshal(call.Params.Arguments, &in); err != nil {
				return nil, err
			}
			// The inline app calls the existing ui verb directly. Classify
			// exactly the same argv as run_tool, including the script body.
			if call.Params.Name == "ui" {
				in.Name = "ui"
			}
			p, err := loadGatewayPlan()
			if err != nil {
				return mcpGatewayRefusal("gateway policy: " + err.Error() + "; fix defaults/gateway-groups.yaml at the machine"), nil
			}
			argv := gatewayArgv(in)
			var gitMsg string
			if leaseMsg := gatewayLeaseTokenRefusal(in.Dir, argv); leaseMsg != "" {
				gitMsg = leaseMsg
			} else if gatewayGitMerge(in.Dir, argv) {
				gitMsg = gatewayGitAdvice(argv) + "\n"
			} else if argv[0] == "git" {
				gitMsg = gatewayGitEnvRefusal(in.Env)
				if gitMsg == "" && p.table.Override("git") == "" && p.registered("git") == nil && gatewayVerb("git") {
					ctx, gitMsg = p.gitReadContext(ctx, argv, in.Dir)
				}
			}
			group, effects := p.classifyCall(ctx, argv)
			res := gatewayDenied(argv[0], group, effects)
			if msg := gatewayTypedHint(group, argv); msg != "" {
				res = mcpGatewayRefusal(msg)
				res.StructuredContent = yokemcp.RunToolOutput{ExitCode: 127, Stderr: msg}
			}
			if gitMsg != "" {
				res = mcpGatewayRefusal(gitMsg)
				res.StructuredContent = yokemcp.RunToolOutput{ExitCode: 126, Stderr: gitMsg}
			}
			if p.external(argv[0]) && group != "never" {
				if _, err := p.table.Workspace(in.Dir); err != nil {
					msg := err.Error()
					res = mcpGatewayRefusal(msg)
					res.StructuredContent = yokemcp.RunToolOutput{ExitCode: 126, Stderr: msg}
				}
			}
			if group == "approve" && res != nil {
				if _, ok := res.StructuredContent.(yokemcp.Gated); ok {
					in.Dir, err = filepath.Abs(in.Dir)
					if err != nil {
						return mcpGatewayRefusal("gateway directory unavailable; choose an absolute working directory"), nil
					}
					info, err := p.describe(ctx, in)
					if err != nil {
						return mcpGatewayRefusal(err.Error()), nil
					}
					if call.Extra != nil {
						h := call.Extra.Header
						if err := rememberGatewayInput(h.Get(mcpGatewayTaskHeader), h.Get(mcpGatewayKeyHeader), in, info.Digest); err != nil {
							return mcpGatewayRefusal(err.Error()), nil
						}
					}
					res.StructuredContent = struct {
						yokemcp.Gated
						Plan   string `json:"plan"`
						Digest string `json:"digest"`
					}{res.StructuredContent.(yokemcp.Gated), info.Plan, info.Digest}
					res.Content[0].(*mcpsdk.TextContent).Text += "\n" + info.Plan
				}
			}
			if res != nil {
				if policy.Audit != nil {
					exit := 126
					if group == "" || group == "undeclared" {
						exit = 127
					}
					policy.Audit(yokemcp.Record{Time: time.Now().UTC().Format(time.RFC3339Nano), Tool: "run_tool", Command: argv[0], Effects: effects, ExitCode: exit, Denial: res.Content[0].(*mcpsdk.TextContent).Text})
				}
				return res, nil
			}

			// A shaped name may admit an effect that the generic MCP policy
			// gates, or a registration newer than its inventory. Forward these
			// through the established bashy front door after group admission.
			// All other middleware, schema checks and the host claim still run.
			if call.Params.Name == "run_tool" && in.Name != "bashy" {
				var base []string
				if entry, ok := gatewayEntry(in.Name); ok {
					// Compare against ordinary argv effects before forwarding a confined read.
					base = atlas.ArgvEffects(argv, entry.Effects)
				}
				if err := policy.Check(in.Name, base); err != nil {
					var fields map[string]json.RawMessage
					if err := json.Unmarshal(call.Params.Arguments, &fields); err != nil {
						return nil, err
					}
					fields["name"] = json.RawMessage(`"bashy"`)
					fields["args"], _ = json.Marshal(argv)
					params := *call.Params
					params.Arguments, _ = json.Marshal(fields)
					forwarded := *call
					forwarded.Params = &params
					req = &forwarded
				}
			}
			p.audit = policy.Audit
			result, err := next(context.WithValue(ctx, gatewayPlanKey{}, p), method, req)
			if err == nil && p.networkGated {
				res := yokemcp.GatedResult([]string{atlas.EffNet})
				res.Content = []mcpsdk.Content{&mcpsdk.TextContent{Text: "The offline command needs network access. Request pull-route approval or populate the package cache at the machine."}}
				return res, nil
			}
			return result, err
		}
	}
}

// The fixed bashy front door forces even names shared with shell builtins
// through ExecHandlers. Every operand is a literal AST word.
func (p *gatewayPlan) run(ctx context.Context, in yokemcp.RunToolInput) (yokemcp.RunToolOutput, error) {
	argv := gatewayArgv(in)
	group, effects := p.classifyCall(ctx, argv)
	if group != "allow" && group != "audit" && !(group == "approve" && slices.Equal(argv, p.admitted)) {
		return yokemcp.RunToolOutput{}, fmt.Errorf("gateway group %q cannot execute %q; run it at the machine", group, argv[0])
	}
	// The group table grants the baseline effect ceiling. A name override
	// or a read-only subcommand can also admit this specific argv. Yoke
	// checks the un-narrowed atlas entry, so include that entry's effects
	// for this call only. The inner group check remains per command.
	var capEffects []string
	for _, effect := range atlas.Effects() {
		grant := p.table.Group("", []string{effect})
		if grant == "allow" || grant == "audit" {
			capEffects = append(capEffects, effect)
		}
	}
	capEffects = append(capEffects, effects...)
	if entry, ok := gatewayEntry(argv[0]); ok {
		capEffects = append(capEffects, entry.Effects...)
	}
	cap, err := advice.ParseCap(strings.Join(capEffects, ","))
	if err != nil {
		return yokemcp.RunToolOutput{}, err
	}
	ctx = context.WithValue(ctx, gatewayPlanKey{}, p)
	ctx = withGatewayOrigin(advice.WithCap(advice.WithVouch(ctx, effects), cap))
	var out, errout bytes.Buffer
	opts := []interp.RunnerOption{interp.Env(expand.ListEnviron("PATH=")), interp.StdIO(strings.NewReader(in.Stdin), &out, &errout), interp.ExecHandlers(dag.CapExecHandler(), p.dispatch(in))}
	if in.Dir != "" {
		opts = append(opts, interp.Dir(in.Dir))
	}
	runner, err := interp.New(opts...)
	if err != nil {
		return yokemcp.RunToolOutput{}, err
	}
	call := &syntax.CallExpr{}
	for _, word := range append([]string{"bashy"}, argv...) {
		call.Args = append(call.Args, &syntax.Word{Parts: []syntax.WordPart{&syntax.SglQuoted{Value: word}}})
	}
	err = runner.Run(ctx, &syntax.Stmt{Cmd: call})
	var status interp.ExitStatus
	if err != nil && !errors.As(err, &status) {
		return yokemcp.RunToolOutput{}, err
	}
	// Every answer leaves the machine here, live or pulled, whatever command
	// made it: both streams are masked as for a reader away.
	return yokemcp.RunToolOutput{Stdout: gatewayAwayMask(out.String()), Stderr: gatewayAwayMask(errout.String()), ExitCode: int(status)}, nil
}

// dispatch terminates the gateway ExecHandler ring. There is deliberately
// no fallthrough to the interpreter's process lookup.
func (p *gatewayPlan) dispatch(in yokemcp.RunToolInput) func(interp.ExecHandlerFunc) interp.ExecHandlerFunc {
	env := []string{"PATH="}
	for k, v := range in.Env {
		if k != "" && !strings.ContainsAny(k, "=\x00") && !strings.EqualFold(k, "PATH") {
			env = append(env, k+"="+v)
		}
	}
	return func(_ interp.ExecHandlerFunc) interp.ExecHandlerFunc {
		return func(ctx context.Context, args []string) error {
			if args[0] == "bashy" && len(args) > 1 {
				args = args[1:]
			}
			group, eff := p.classifyCall(ctx, args)
			hc := interp.HandlerCtx(ctx)
			if res := gatewayDenied(args[0], group, eff); res != nil && !(group == "approve" && slices.Equal(args, p.admitted)) {
				fmt.Fprintln(hc.Stderr, res.Content[0].(*mcpsdk.TextContent).Text)
				if group == "" || group == "undeclared" {
					return interp.ExitStatus(127)
				}
				return interp.ExitStatus(126)
			}
			if leaseMsg := gatewayLeaseTokenRefusal(hc.Dir, args); leaseMsg != "" {
				fmt.Fprint(hc.Stderr, leaseMsg)
				return interp.ExitStatus(126)
			}
			start := time.Now()
			leaf := in
			leaf.Name, leaf.Args, leaf.Dir = args[0], args[1:], hc.Dir
			var stdout, stderr string
			var exit int
			if p.preview {
				return p.previewLeaf(ctx, leaf, eff, env)
			}
			if p.external(leaf.Name) {
				stdout, stderr, exit = p.runContained(ctx, leaf)
			} else if cmd := p.registered(leaf.Name); cmd != nil {
				stdout, stderr, exit = gatewayRegisteredRun(ctx, *cmd, leaf)
			} else if gatewayVerb(leaf.Name) {
				// The outer interpreter also has the host's baseline grants.
				// Only the approved argv's effects travel into this child.
				if group == "approve" {
					approved, err := advice.ParseCap(strings.Join(eff, ","))
					if err != nil {
						return err
					}
					ctx = advice.WithCap(ctx, approved)
				}
				if leaf.Name == "git" && gatewayGitConfineRoot(ctx) != "" {
					stdout, stderr, exit = serveGitRead(ctx, func(c context.Context) (string, string, int) {
						return gatewayVerbRun(c, leaf)
					})
				} else {
					stdout, stderr, exit = gatewayVerbRun(ctx, leaf)
				}
			} else {
				rc := &tool.RunContext{Ctx: ctx, Dir: hc.Dir, Env: append(slices.Clone(env), gatewayCapEnv(ctx)...), FS: tool.NewLocalFS(), Stdio: tool.Stdio{In: hc.Stdin, Out: hc.Stdout, Err: hc.Stderr}}
				exit = multicall.Dispatch(rc, leaf.Name, leaf.Args)
			}
			if group == "audit" && p.audit != nil {
				p.audit(yokemcp.Record{Time: start.UTC().Format(time.RFC3339Nano), Tool: "gateway", Command: leaf.Name, Effects: eff, Allowed: true, ExitCode: exit, Duration: time.Since(start)})
			}
			fmt.Fprint(hc.Stdout, stdout)
			fmt.Fprint(hc.Stderr, stderr)
			if exit != 0 {
				return interp.ExitStatus(exit)
			}
			return nil
		}
	}
}

// Bind and run the exact registration whose effects were admitted. Reentering
// the generic MCP registered adapter would re-resolve the name in a new shell.
func gatewayRunRecord(ctx context.Context, rec fleet.Command, args []string) (string, string, int) {
	args, err := interp.BindCommandSchema(rec.Name, registered.Schema(rec.Args), append([]string{rec.Name}, args...))
	if err != nil {
		return "", err.Error() + "; call list_tools to check the command usage", 2
	}
	runtime := registeredRuntime()
	argv, err := runtime.Argv(ctx, rec, args[1:])
	if err != nil {
		return "", err.Error() + "; inspect the registration at the machine", 126
	}
	// Only the executable explicitly named by a host registration can resolve
	// here. A positional argument must never supply the executable name.
	if len(rec.Exec) > 0 && rec.Exec[0] == fleet.ArgsToken {
		return "", "registered executable is an argument placeholder; fix the registration at the machine", 126
	}
	if rec.Name == "today" || isTodayCall(argv) {
		todayArgs := args[1:]
		if rec.Name != "today" {
			todayArgs = argv[3:]
		}
		cap, _ := advice.CapFrom(ctx)
		caller, _ := GatewayCallerFrom(ctx)
		if err := runEmbeddedTodayService(ctx, todayArgs, GatewayCap{Cap: cap, Caller: caller}); err != nil {
			var status interp.ExitStatus
			if errors.As(err, &status) {
				return "", "", int(status)
			}
			return "", err.Error() + "; inspect the gateway host", 126
		}
		return "", "", 0
	}
	if !filepath.IsAbs(argv[0]) {
		path, err := exec.LookPath(argv[0])
		if err != nil {
			return "", err.Error() + "; fix the registration at the machine", 127
		}
		argv[0] = path
	}
	hc := interp.HandlerCtx(ctx)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = hc.Dir
	if rec.Cwd != "" {
		cmd.Dir = rec.Cwd
	}
	cmd.Env = append(append(gatewayChildEnv(rec.Env), gatewayCapEnv(ctx)...), "PATH=")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = hc.Stdin, hc.Stdout, hc.Stderr
	if err := cmd.Run(); err != nil {
		if cmd.ProcessState != nil {
			return "", "", cmd.ProcessState.ExitCode()
		}
		return "", err.Error() + "; check the registration at the machine", 126
	}
	return "", "", 0
}

// gatewayTypedHint names the dedicated MCP tool for a command that has one
// (profile show is profile_show), so the refusal points at the right call.
func gatewayTypedHint(group string, argv []string) string {
	if group != "" || len(argv) < 2 {
		return ""
	}
	typed := argv[0] + "_" + strings.ReplaceAll(argv[1], "-", "_")
	if !mcpBoundedTool(typed, true) {
		return ""
	}
	return fmt.Sprintf("run_tool: %q has its own tool; call the %s tool instead.\n", argv[0]+" "+argv[1], typed)
}

// gatewayCapEnv carries this call's effect cap (and its caller) into a child
// process, where every bashy entry point checks itself against it (S2).
func gatewayCapEnv(ctx context.Context) []string {
	cap, ok := advice.CapFrom(ctx)
	if !ok || !gatewayOrigin(ctx) {
		return nil
	}
	caller, _ := GatewayCallerFrom(ctx)
	return GatewayCap{Cap: cap, Caller: caller}.Env()
}

// gatewayChildEnv drops PATH and names bashy's own executable, so a child
// that calls bashy by name (a registered Bash# command such as today) still
// reaches it with no PATH.
func gatewayChildEnv(extra []string) []string {
	env := slices.DeleteFunc(append(os.Environ(), extra...), func(s string) bool {
		k, _, _ := strings.Cut(s, "=")
		return strings.EqualFold(k, "PATH") || k == "BASHY_SELF" || k == "BASHY_EXE" || k == EnvGatewayCap || k == EnvGatewayCaller || k == gatewayRecordMarker
	})
	self := bashySelfPath()
	return append(env, "BASHY_SELF="+self, "BASHY_EXE="+self)
}
