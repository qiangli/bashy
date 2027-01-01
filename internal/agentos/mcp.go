// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/bashsharp/bashsharp/cli"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/coreutils/tool"
	dbcmd "github.com/qiangli/yoke/cmds/db"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/broker"
	"github.com/qiangli/yoke/pkg/chat"
	"github.com/qiangli/yoke/pkg/kb"
	"github.com/qiangli/yoke/pkg/kbmemory"
	"github.com/qiangli/yoke/pkg/offer"
	"github.com/qiangli/yoke/pkg/policy/audit"
)

// mcpUsage is the `bashy mcp` front-door usage, printed to stderr with
// exit 2 when no subcommand (or --help) is given.
const mcpUsage = `usage: bashy mcp serve [--transport stdio|http] [--listen ADDR] [--allow EFFECTS]
                       [--tools default|lean|all|site|NAME,...] [--max-output BYTES] [--outpost]
                       [--hosted] [--timeout DURATION] [--exec-timeout DURATION]
                       [--site-dir DIR] [--site-app APP] [--app-approval-user USER]
                       [--site-outpost-app NAME]
       bashy mcp tools [--tools default|lean|all|site|NAME,...] [--json]
       bashy mcp serve --profile NAME --root DIR
       bashy mcp tools --profile NAME
       bashy mcp connect URL [--account REF] [--json]

Serve bashy commands to agents over the Model Context Protocol, or connect a
local MCP client over stdio to a remote site MCP on a satellite.

  serve --transport stdio   run the MCP server over stdio (default)
  serve --transport http    loopback HTTP at /mcp (default 127.0.0.1:0)
  --outpost                 require the bashy-mcp outpost app identity signature (HTTP only)
                            and add the gateway's typed shape tools (shape_list, shape_show,
                            shape_diff, shape_wish, shape_preview, shape_verify,
                            shape_approve, shape_undo), each taking the app by name
  --hosted                  serve callers who have no host (HTTP only): every request carries
                            a master-signed per-call identity; each call runs in a scratch
                            home removed after it, under --timeout (default 1m) and
                            --max-output; no shell sessions
  tools                     print the tools a profile would serve, without serving
                            (--json: the bashy-mcp-tools-v1 envelope)
  connect URL               bridge local stdio to https://SATELLITE/matrix/h/HOST/app/NAME/mcp
                            with a satellite-exchanged host:proxy token refreshed before expiry
                            (--account REF selects a saved account; --json probes and prints
                            the bashy-mcp-connect-v1 envelope without tokens)
  --profile NAME            exclusive stdio commands from $BASHY_HOME/profiles/NAME.json
                            (array of ls, cd, pwd, cat, write_file). No general shell.
  --root DIR                absolute workspace for that session, chosen by the launcher
  --tools default           registered tools, core commands, and typed profile,
                            contacts, and sphere chat tools
  --tools lean              the core tools (list_tools, run_tool, shell_*, server_info) plus
                            the registered commands that declare a view (ui:); list_tools
                            and run_tool still reach every command
  --tools all               all canonical registry commands and visible verbs for this OS
  --tools site              the site profile: list_pages, read_page, cite and the
                            owner-only shape_wish/verify/preview/approve/undo
  --site-dir DIR            site module the site profile reads (its own renderer)
  --site-app APP            shaped app the shape tools act on; its outpost upstream
                            (or source) is read and its signed stamp decides the tier
  --site-outpost-app NAME   with --tools site --outpost, use this outpost registration
                            for identity and upstream when it differs from --site-app
  --allow EFFECTS           grant destroy,spend,cred,priv (comma-separated)
  --app-approval-user USER  allow a trusted stdio client to present this user's
                            Bashy app approval prompts
  --exec-timeout DURATION   default per-call timeout for the exec tools
                            (shell_exec, run_tool, direct tools, bashy);
                            a call's own timeout_ms overrides it. On
                            expiry the process tree is killed, the call
                            returns exit_code 124 with partial output,
                            and the audit log records exit 124
`

// mcpToolsSchemaVersion is the envelope `bashy mcp tools --json` emits: the
// resolved tool profile an MCP client would see from `bashy mcp serve`,
// computed without starting a server.
const mcpToolsSchemaVersion = "bashy-mcp-tools-v1"

type mcpToolsEnvelope struct {
	SchemaVersion string         `json:"schema_version"`
	Profile       string         `json:"profile"`
	Transports    []string       `json:"transports"`
	AllTools      bool           `json:"all_tools"`
	Tools         []string       `json:"tools"`
	Registered    []string       `json:"registered"`
	Definitions   []*mcpsdk.Tool `json:"definitions"`
}

// dispatchMCP is the `bashy mcp` front door: it runs the yoke MCP server
// over stdio or loopback HTTP, lists profile tools, or bridges a local MCP
// client to a remote site MCP. A clean shutdown returns 0.
func dispatchMCP(args []string) int {
	if len(args) > 0 && args[0] == "serve" {
		if f := takeGatewayRecordPipe(); f != nil {
			f.Close()
		}
	}
	if len(args) > 0 && args[0] == "profile" {
		if err := manageProfile(args[1:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "bashy mcp profile:", err)
			return 2
		}
		return 0
	}
	if len(args) == 2 && args[0] == "serve" && args[1] == "--grant-relay" {
		if err := runProfileGrantRelay(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "bashy mcp:", err)
			return 2
		}
		return 0
	}
	if len(args) > 1 && (args[0] == "serve" || args[0] == "tools") {
		for _, a := range args[1:] {
			if profileFlag(a) {
				if err := runNamedProfile(args[0], args[1:]); err != nil {
					fmt.Fprintln(os.Stderr, "bashy mcp:", err)
					return 2
				}
				return 0
			}
		}
	}
	if len(args) > 0 && args[0] == "connect" {
		return dispatchMCPConnect(args[1:])
	}
	args, maxOutput, err := mcpOutputArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bashy mcp:", err)
		return 2
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Fprint(os.Stderr, mcpUsage)
		return 2
	}
	if args[0] == "tools" {
		return dispatchMCPTools(args[1:])
	}
	if args[0] != "serve" {
		fmt.Fprint(os.Stderr, mcpUsage)
		return 2
	}
	transport := "stdio"
	outpost, hosted := false, false
	timeout, timeoutSet := defaultMCPHostedTimout, false
	var execTimeout time.Duration
	allow := ""
	profile, listen := "default", ""
	siteDir, siteApp, siteOutpostApp, appApprovalUser := "", "", "", ""
	rest := args[1:]
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		name, value, hasValue := strings.Cut(a, "=")
		if !hasValue {
			switch a {
			case "--transport", "--allow", "--tools", "--listen", "--site-dir", "--site-app", "--site-outpost-app", "--timeout", "--exec-timeout", "--app-approval-user":
				name, value, hasValue = a, "", false
				if i+1 < len(rest) {
					i++
					value, hasValue = rest[i], true
				}
			}
		}
		switch name {
		case "--outpost":
			if hasValue {
				return 2
			}
			outpost = true
		case "--hosted":
			if hasValue {
				return 2
			}
			hosted = true
		case "--timeout":
			d, err := time.ParseDuration(value)
			if !hasValue || err != nil || d <= 0 {
				fmt.Fprintln(os.Stderr, "bashy mcp: --timeout requires a positive duration such as 30s")
				return 2
			}
			timeout, timeoutSet = d, true
		case "--exec-timeout":
			d, err := time.ParseDuration(value)
			if !hasValue || err != nil || d <= 0 {
				fmt.Fprintln(os.Stderr, "bashy mcp: --exec-timeout requires a positive duration such as 30s")
				return 2
			}
			execTimeout = d
		case "--transport":
			if !hasValue || value == "" {
				fmt.Fprint(os.Stderr, mcpUsage)
				return 2
			}
			transport = value
		case "--allow":
			if !hasValue {
				fmt.Fprint(os.Stderr, mcpUsage)
				return 2
			}
			allow = value
		case "--app-approval-user":
			appApprovalUser = strings.TrimSpace(value)
			if !hasValue || appApprovalUser == "" {
				fmt.Fprintln(os.Stderr, "bashy mcp: --app-approval-user requires a user")
				return 2
			}
		case "--tools", "--listen", "--site-dir", "--site-app", "--site-outpost-app":
			if !hasValue || value == "" {
				fmt.Fprint(os.Stderr, mcpUsage)
				return 2
			}
			switch name {
			case "--tools":
				profile = value
			case "--listen":
				listen = value
			case "--site-dir":
				siteDir = value
			case "--site-app":
				siteApp = value
			case "--site-outpost-app":
				siteOutpostApp = value
			}
		case "--help", "-h":
			fmt.Fprint(os.Stderr, mcpUsage)
			return 2
		default:
			fmt.Fprint(os.Stderr, mcpUsage)
			return 2
		}
	}
	if transport != "stdio" && transport != "http" {
		fmt.Fprint(os.Stderr, mcpUsage)
		return 2
	}
	if outpost && transport != "http" {
		fmt.Fprintln(os.Stderr, "bashy mcp: --outpost requires --transport http")
		return 2
	}
	if appApprovalUser != "" && (transport != "stdio" || profile == "site") {
		fmt.Fprintln(os.Stderr, "bashy mcp: --app-approval-user requires local stdio and excludes --tools site")
		return 2
	}
	if hosted && (transport != "http" || outpost || profile == "site") {
		fmt.Fprintln(os.Stderr, "bashy mcp: --hosted requires --transport http and excludes --outpost and --tools site")
		return 2
	}
	if timeoutSet && !hosted {
		fmt.Fprintln(os.Stderr, "bashy mcp: --timeout applies to --hosted")
		return 2
	}
	// cli.BashyVersion is the exported source of what `bashy --version`
	// prints (internal/cli/version.go); "dev" when unstamped.
	version := cli.BashyVersion()
	if version == "" {
		version = "dev"
	}
	if (siteDir != "" || siteApp != "") != (profile == "site") {
		fmt.Fprintln(os.Stderr, "bashy mcp: --tools site needs --site-dir DIR or --site-app APP, and they need --tools site")
		return 2
	}
	if siteOutpostApp != "" && (profile != "site" || !outpost || siteApp == "") {
		fmt.Fprintln(os.Stderr, "bashy mcp: --site-outpost-app names a site identity; retry with --tools site --transport http --outpost --site-app APP")
		return 2
	}
	// Agents register the server by absolute path (mcpServerCommand), so the
	// server can run in a session whose PATH never contained the install dir.
	// Children inherit this process's environment, so make bashy resolvable by
	// name here, once, for every exec surface the server offers.
	mcpEnsureSelfOnPath()
	if profile == "site" {
		if outpost && siteApp == "" {
			fmt.Fprintln(os.Stderr, "bashy mcp: --outpost with --tools site needs --site-app APP (the app whose stamp is verified)")
			return 2
		}
		if allow != "" {
			fmt.Fprintln(os.Stderr, "bashy mcp: --allow does not apply to --tools site")
			return 2
		}
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		site := newSiteMCP(ctx, siteApp, siteDir, outpost)
		site.outpostApp = siteOutpostApp
		if err := runSiteMCP(site, transport, listen, version); err != nil {
			fmt.Fprintln(os.Stderr, "bashy mcp:", err)
			return 2
		}
		return 0
	}
	if hosted {
		// A gated call answers {state: "gated"} here too, before it spends
		// its identity: the caller settles it on the master.
		runner, err := newMCPHosted(allow, profile, version, timeout, maxOutput)
		if err == nil {
			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			err = runMCPHosted(ctx, runner, listen)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "bashy mcp:", err)
			return 2
		}
		return 0
	}
	registry := mcpRegisteredCommands
	if outpost {
		registry = mcpIdentityRegistry(true)
	}
	opts, err := mcpOptionsWithRegistry(allow, profile, registry)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bashy mcp:", err)
		return 2
	}
	opts.DefaultTimeout = execTimeout
	if appApprovalUser != "" {
		reserveMCPAppReview(&opts)
	}
	if outpost {
		configureMCPOutpost(&opts)
	}
	// A gated destroy/spend/cred/priv call answers {state: "gated"} here
	// and never raises an approval: the master's router re-dispatches it
	// over the pull route with the same idempotency key, where the pull
	// conductor raises the task-bound digest approval and executes after
	// approve. One approval path, always on the pull route.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if transport == "http" {
		srv, err := yokemcp.BuildServer("bashy", version, opts)
		if err != nil {
			fmt.Fprintln(os.Stderr, "bashy mcp:", err)
			return 2
		}
		registerMCPCatalog(srv, opts, mcpRing(registry))
		if outpost {
			registerGatewayCommandTools(srv, opts.Policy)
			registerGatewayShapeTools(ctx, srv)
			registerGatewayRoomTools(srv)
			registerGatewayChatTools(srv)
			registerGatewayContactTools(srv)
			registerGatewayAppsTools(srv)
		}
		if err := runMCPHTTP(ctx, srv, opts, maxOutput, execTimeout, listen, outpost); err != nil {
			fmt.Fprintln(os.Stderr, "bashy mcp:", err)
			return 2
		}
		return 0
	}
	srv, err := yokemcp.BuildServer("bashy", version, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bashy mcp:", err)
		return 2
	}
	registerMCPCatalog(srv, opts, mcpRing(registry))
	srv.AddReceivingMiddleware(genieCommandNotice)
	if appApprovalUser != "" {
		registerMCPAppReview(srv, appApprovalUser)
	}
	if err := runMCPStdio(ctx, srv, opts, maxOutput, execTimeout); err != nil {
		fmt.Fprintln(os.Stderr, "bashy mcp:", err)
		return 1
	}
	return 0
}

// mcpSelfBinDir is the directory of the running binary when it holds a bashy
// executable, else "". The path is NOT resolved through symlinks: the dir as
// invoked is what the agent registered, and when bashy lives there under a
// link name (or as the siglaunch `bashy` launcher next to `bashy.real`) that
// dir is exactly what makes `bashy` resolvable. An embedder that linked this
// package into another program has no bashy beside it and gets "".
func mcpSelfBinDir() string {
	exe, err := mcpSelfExecutable()
	if err != nil || exe == "" {
		return ""
	}
	dir := filepath.Dir(exe)
	if dir == "" || dir == "." {
		return ""
	}
	for _, name := range []string{"bashy", "bashy.exe"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.Mode().IsRegular() {
			return dir
		}
	}
	return ""
}

// mcpEnsureSelfOnPath makes the running bashy resolvable by name to every
// child `bashy mcp serve` starts — a shell_open session (which copies
// os.Environ()), run_tool, a direct tool, the bashy script tool — so a script
// that runs `bashy inspect context --json` does not exit 127 when the server
// was registered by absolute path (the normal registration: mcpServerCommand)
// and bashy is absent from the client's PATH. The install dir is prepended
// only when PATH cannot already resolve bashy, so a PATH that works keeps its
// exact search order.
func mcpEnsureSelfOnPath() {
	if _, err := exec.LookPath("bashy"); err == nil {
		return
	}
	dir := mcpSelfBinDir()
	if dir == "" {
		return
	}
	if path := os.Getenv("PATH"); path != "" {
		dir += string(os.PathListSeparator) + path
	}
	_ = os.Setenv("PATH", dir)
}

// dispatchMCPTools answers `bashy mcp tools [--tools PROFILE] [--json]`:
// the same option resolution `serve` performs, reported instead of served.
func dispatchMCPTools(args []string) int {
	profile, asJSON := "default", false
	for i := 0; i < len(args); i++ {
		name, value, hasValue := strings.Cut(args[i], "=")
		switch name {
		case "--json":
			asJSON = true
		case "--tools":
			if !hasValue && i+1 < len(args) {
				i++
				value, hasValue = args[i], true
			}
			if !hasValue || value == "" {
				fmt.Fprint(os.Stderr, mcpUsage)
				return 2
			}
			profile = value
		default:
			fmt.Fprint(os.Stderr, mcpUsage)
			return 2
		}
	}
	if profile == "site" {
		return dispatchSiteMCPTools(asJSON)
	}
	opts, err := mcpOptions("", profile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bashy mcp:", err)
		return 2
	}
	env := mcpToolsEnvelope{SchemaVersion: mcpToolsSchemaVersion, Profile: profile, Transports: []string{"stdio", "http"},
		AllTools: opts.AllTools, Tools: append([]string{}, opts.Tools...), Registered: []string{}}
	env.Tools = append(env.Tools, mcpShellToolNames[:]...)
	slices.Sort(env.Tools)
	if opts.Registered != nil {
		for _, command := range opts.Registered() {
			env.Registered = append(env.Registered, command.Name)
		}
		slices.Sort(env.Registered)
	}
	if asJSON {
		env.Definitions, err = mcpToolDefinitions(opts)
		if err != nil {
			fmt.Fprintln(os.Stderr, "bashy mcp:", err)
			return 1
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(env); err != nil {
			fmt.Fprintln(os.Stderr, "bashy mcp:", err)
			return 1
		}
		return 0
	}
	if env.AllTools {
		fmt.Println("tools: all canonical registry commands and visible verbs for this OS")
	}
	for _, name := range env.Tools {
		fmt.Println(name)
	}
	for _, name := range env.Registered {
		fmt.Println(name + "\t(registered)")
	}
	return 0
}

func configureMCPOutpost(opts *yokemcp.Options) {
	// The sync door hands risky command calls to the pull conductor, which
	// binds approval to the exact request. A server-wide effect grant
	// cannot stand in for that approval.
	for effect := range opts.Policy.Allow {
		if inboundApprovalRisk(effect) != "" {
			delete(opts.Policy.Allow, effect)
		}
	}
	// Every executing call claims the shared host gateway record so the
	// pull fallback with the same idempotency key never runs it twice.
	opts.Policy.Execute = mcpGatewayExecute
	registered := opts.Registered
	opts.Registered = func() []yokemcp.RegisteredCommand {
		// The gateway retains its established response envelopes for
		// these three calls, backed by the same Cobra commands.
		return slices.DeleteFunc(registered(), func(command yokemcp.RegisteredCommand) bool {
			_, legacy := gatewayContactEffects[command.Name]
			_, chat := gatewayChatEffects[command.Name]
			return legacy || chat
		})
	}
	opts.Policy.Typed = mcpGatewayShapeEffects()
	for name, effects := range gatewayChatEffects {
		opts.Policy.Typed[name] = effects
	}
	for name, effects := range gatewayRoomEffects {
		opts.Policy.Typed[name] = effects
	}
	for name, effects := range gatewayContactEffects {
		opts.Policy.Typed[name] = effects
	}
	for name, effects := range gatewayAppsEffects {
		opts.Policy.Typed[name] = effects
	}
}

func mcpOptions(allow, profile string) (yokemcp.Options, error) {
	return mcpOptionsWithRegistry(allow, profile, mcpRegisteredCommands)
}

func mcpOptionsWithRegistry(allow, profile string, loadRegistry func() ([]yokemcp.RegisteredCommand, error)) (yokemcp.Options, error) {
	configureMCPCommandView()
	grants, err := yokemcp.ParseAllow(allow)
	if err != nil {
		return yokemcp.Options{}, err
	}
	last, err := loadRegistry()
	if err != nil {
		return yokemcp.Options{}, err
	}
	var registryMu sync.Mutex
	registry := func() []yokemcp.RegisteredCommand {
		registryMu.Lock()
		defer registryMu.Unlock()
		commands, err := loadRegistry()
		if err != nil {
			fmt.Fprintln(os.Stderr, "bashy mcp: refresh registered commands:", err)
		} else {
			last = commands
		}
		return slices.Clone(last)
	}
	opts := yokemcp.Options{Policy: &yokemcp.Policy{Allow: grants, Audit: mcpAudit()},
		Registered: registry, RunScript: mcpRunScript}
	switch profile {
	case "default":
		_, commands, verbs := commandsCatalog()
		for _, name := range append(commands, verbs...) {
			if !isFeaturedCommand(name) || tool.Lookup(name) == nil {
				continue
			}
			if entry, ok := atlas.Lookup(name); ok && entry.AliasOf != "" {
				continue
			}
			opts.Tools = append(opts.Tools, name)
		}
	case "lean":
		// Core tools only; the registered commands that carry a view stay
		// listed (an MCP Apps view is bound to its tool definition).
		opts.Registered = func() []yokemcp.RegisteredCommand {
			return slices.DeleteFunc(registry(), func(c yokemcp.RegisteredCommand) bool { return c.UI == nil })
		}
		return opts, nil
	case "all":
		opts.AllTools = true
	default:
		opts.Tools = strings.Split(profile, ",")
		for i, name := range opts.Tools {
			opts.Tools[i] = strings.TrimSpace(name)
			if opts.Tools[i] == "" {
				return opts, fmt.Errorf("empty tool name in --tools")
			}
		}
	}
	if profile != "default" {
		selectedNames := slices.Clone(opts.Tools)
		exposeDB := profile == "all" || slices.Contains(selectedNames, "db_lifecycle") || slices.Contains(selectedNames, "db")
		exposeMemory := profile == "all" || slices.Contains(selectedNames, "kb_memory")
		exposeSearch := profile == "all" || slices.Contains(selectedNames, "kb_search")
		exposeSession := profile == "all" || slices.Contains(selectedNames, "kb_session_context")
		// Retrieval rides the kb_memory family selector (both verbs live in
		// the `kb memory` tree) and is also selectable by its own tool name.
		exposeRetrieve := exposeMemory || slices.Contains(selectedNames, "kb_memory_retrieve")
		exposeSync := exposeMemory || slices.Contains(selectedNames, "kb_memory_index_sync")
		exposeMaintain := exposeMemory || slices.Contains(selectedNames, "kb_memory_maintain")
		// Direct registered tools are selected through Registered, not the
		// core command list passed to Yoke's registry lookup.
		opts.Tools = slices.DeleteFunc(opts.Tools, func(name string) bool {
			return name == "db_lifecycle" || name == "kb_search" || name == "kb_session_context" || name == "kb_memory" || name == "kb_memory_retrieve" || name == "kb_memory_index_sync" || name == "kb_memory_maintain"
		})
		for _, command := range last {
			if slices.Contains(selectedNames, command.Name) {
				opts.Tools = slices.DeleteFunc(opts.Tools, func(name string) bool { return name == command.Name })
			}
		}
		verbs := append(mcpVerbCommands(), socialMCPCommands()...)
		var selected []yokemcp.RegisteredCommand
		for _, verb := range verbs {
			if profile == "all" || slices.Contains(selectedNames, verb.Name) {
				selected = append(selected, verb)
				opts.Tools = slices.DeleteFunc(opts.Tools, func(name string) bool { return name == verb.Name })
			}
		}
		opts.Registered = func() []yokemcp.RegisteredCommand {
			ring := registry()
			out := make([]yokemcp.RegisteredCommand, 0, len(ring)+len(selected))
			for _, command := range ring {
				if profile == "all" || slices.Contains(selectedNames, command.Name) {
					out = append(out, command)
				}
			}
			for _, verb := range selected {
				if !slices.ContainsFunc(ring, func(command yokemcp.RegisteredCommand) bool { return command.Name == verb.Name }) {
					out = append(out, verb)
				}
			}
			return out
		}
		var direct []func() yokemcp.RegisteredCommand
		for _, name := range []string{"agent", "llm", "offer_ledger", "offer_usage_totals"} {
			if profile == "all" || slices.Contains(selectedNames, name) {
				direct = append(direct, mcpTypedCalls[name])
				opts.Tools = slices.DeleteFunc(opts.Tools, func(tool string) bool { return tool == name })
			}
		}
		if exposeDB {
			direct = append(direct, dbcmd.MCPCommand)
		}
		if exposeSearch {
			direct = append(direct, kb.MCPSearchCommand)
		}
		if exposeSession {
			direct = append(direct, mcpKBSessionContext)
		}
		if exposeMemory {
			direct = append(direct, kbmemory.MCPCommand)
		}
		if exposeRetrieve {
			direct = append(direct, kbmemory.MCPRetrieveCommand)
		}
		if exposeSync {
			direct = append(direct, kbmemory.MCPSyncIndexCommand)
		}
		if exposeMaintain {
			direct = append(direct, kbmemory.MCPMaintainCommand)
		}
		registered := opts.Registered
		opts.Registered = func() []yokemcp.RegisteredCommand {
			out := registered()
			for _, command := range direct {
				out = append(out, command())
			}
			return out
		}
		return opts, nil
	}
	registered := opts.Registered
	opts.Registered = func() []yokemcp.RegisteredCommand {
		// kb_memory runs the same cobra command as `bashy kb memory`, so
		// both surfaces share one parser, one Run and one exit code. The
		// retrieval tools run the same `kb memory retrieve` / `kb memory
		// index-sync` commands the CLI dispatches.
		out := append(registered(), dbcmd.MCPCommand(), kb.MCPSearchCommand(), mcpKBSessionContext(), kbmemory.MCPCommand(),
			kbmemory.MCPRetrieveCommand(), kbmemory.MCPSyncIndexCommand(), kbmemory.MCPMaintainCommand(),
			mcpTypedCalls["agent"](), mcpTypedCalls["llm"](), mcpTypedCalls["offer_ledger"](), mcpTypedCalls["offer_usage_totals"]())
		return append(out, socialMCPCommands()...)
	}
	return opts, nil
}

// mcpTypedCalls are the one-shot typed tools: llm (bashy llm call), agent
// (a read-only bashy delegate), offer_ledger (the cloudbox usage ledger
// query) and offer_usage_totals (the account usage totals read). Each
// replaces the argv verb of its name where one exists.
var mcpTypedCalls = map[string]func() yokemcp.RegisteredCommand{
	"agent":              chat.MCPAgentCommand,
	"llm":                broker.MCPCommand,
	"offer_ledger":       offer.MCPLedgerCommand,
	"offer_usage_totals": offer.MCPTotalsCommand,
}

// Keep the transport's single call record in the same hash-chained audit as
// shell dispatch. Action identifies the MCP tool; Binary identifies its command.
func mcpAudit() func(yokemcp.Record) {
	return mcpAuditFor(auditActor())
}

func mcpAuditFor(actor audit.Actor) func(yokemcp.Record) {
	writer := newAuditWriter()
	host := auditHost()
	return func(r yokemcp.Record) {
		if writer == nil {
			data, _ := json.Marshal(r)
			_, _ = os.Stderr.Write(append(data, '\n'))
			return
		}
		decision := "deny"
		if r.Allowed {
			decision = "allow"
		}
		_, _ = writer.Append(audit.Record{Time: r.Time, Actor: actor, Host: host,
			Action: "mcp:" + r.Tool, Binary: r.Command, Argv: []string{r.Command},
			Effects: r.Effects, Decision: decision, Exit: r.ExitCode, DurationMs: r.Duration.Milliseconds()})
	}
}

func runMCPStdio(ctx context.Context, srv *mcpsdk.Server, opts yokemcp.Options, maxOutput int, defaultTimeout time.Duration) error {
	registerRoomCard(srv, roomCardForMode(false, false))
	ctx, cancel := context.WithCancel(ctx)
	sessions := registerMCPShells(ctx, srv, maxOutput, defaultTimeout)
	watcher := watchMCPRegistered(ctx, srv, opts, 2*time.Second)
	defer func() { cancel(); <-sessions.done; <-watcher }()
	err := srv.Run(ctx, &mcpsdk.StdioTransport{})
	if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) || (err != nil && strings.Contains(err.Error(), "server is closing")) {
		return nil
	}
	return err
}

// runMCPHTTP serves the SAME prebuilt server as stdio — shell sessions and
// the registered-ring watcher attach to the server actually being served —
// over loopback-only stateless Streamable HTTP, until ctx is cancelled.
func runMCPHTTP(ctx context.Context, srv *mcpsdk.Server, opts yokemcp.Options, maxOutput int, defaultTimeout time.Duration, listen string, outpost bool) error {
	registerRoomCard(srv, roomCardForMode(outpost, false))
	ctx, cancel := context.WithCancel(ctx)
	sessions := registerMCPShells(ctx, srv, maxOutput, defaultTimeout)
	watcher := watchMCPRegistered(ctx, srv, opts, 2*time.Second)
	defer func() { cancel(); <-sessions.done; <-watcher }()
	var authenticate func(*http.Request) bool
	if outpost {
		authenticate = mcpOutpostAuthenticate
		srv.AddReceivingMiddleware(mcpOutpostCallerGate())
	}
	addr, shutdown, err := yokemcp.ServeHTTPServerWithAuth(ctx, srv, listen, authenticate)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "listening on http://%s/mcp\n", addr)
	<-ctx.Done()
	return shutdown()
}
