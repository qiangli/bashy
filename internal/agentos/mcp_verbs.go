// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/qiangli/coreutils/tool"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/bus"
)

var gatewayRecordOS = runtime.GOOS

// Tests replace this seam so front-door dispatch never re-runs the test binary.
var mcpVerbExec = func(ctx context.Context, argv []string, stdin, dir string) (stdout, stderr string, exit int) {
	return mcpVerbExecForOS(gatewayRecordOS, ctx, argv, stdin, dir)
}

func mcpVerbExecForOS(goos string, ctx context.Context, argv []string, stdin, dir string) (stdout, stderr string, exit int) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env, cmd.Stdin = dir, stripEnvKey(os.Environ(), gatewayRecordMarker), strings.NewReader(stdin)
	if _, gateway := ctx.Value(gatewayPlanKey{}).(*gatewayPlan); gateway {
		cmd.Env = append(append(gatewayChildEnv(nil), gatewayCapEnv(ctx)...), "PATH=", adapterInprocEnv+"=1")
	}
	var offer *bus.GatewayRecordOffer
	if record, ok := ctx.Value(gatewayRecordKey{}).(bus.GatewayRecord); ok && len(argv) > 1 && (argv[1] == "todo" || argv[1] == "sprint") {
		var err error
		if offer, err = attachGatewayRecord(goos, cmd, record); err != nil {
			return "", err.Error(), 126
		}
	}
	if seat, _ := ctx.Value(gatewaySeatKey{}).(string); seat != "" {
		cmd.Env = append(cmd.Env, "BASHY_PRINCIPAL=dhnt:agent/"+seat, "BASHY_INSTANCE=", "BASHY_INSTANCE_UUID=", "BASHY_AGENT="+seat)
	}
	// A lowered git read carries the vetted workspace root; the engine
	// confines every repository pointer to it (yoke/git read_confine.go).
	if root := gatewayGitConfineRoot(ctx); root != "" {
		cmd.Env = slices.DeleteFunc(cmd.Env, func(kv string) bool {
			key, _, _ := strings.Cut(kv, "=")
			return len(key) >= 4 && strings.EqualFold(key[:4], "GIT_")
		})
		cmd.Env = append(cmd.Env, "BASHY_GIT_CONFINED="+root)
	}
	var out, errout bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errout
	if gatewayGitConfineRoot(ctx) != "" {
		cmd.Stdout, cmd.Stderr = capWriter{&out}, capWriter{&errout}
	}
	if err := offer.Run(cmd); err != nil {
		if cmd.ProcessState == nil {
			return out.String(), errout.String() + err.Error(), 126
		}
		return out.String(), errout.String(), cmd.ProcessState.ExitCode()
	}
	return out.String(), errout.String(), 0
}

// capWriter keeps a little more than the git read limit and drains the rest.
type capWriter struct{ b *bytes.Buffer }

func (c capWriter) Write(p []byte) (int, error) {
	if room := gitReadOutputLimit + 4096 - c.b.Len(); room > 0 {
		c.b.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

var mcpMissingVerbAtlas sync.Map

func mcpVerbCommands() []yokemcp.RegisteredCommand {
	_, _, verbs := commandsCatalog()
	hidden := hiddenVerbsCatalog()
	ring := registeredNames()
	ring = append(ring, registeredHiddenNames()...)
	var out []yokemcp.RegisteredCommand
	for _, name := range slices.Compact(verbs) {
		if slices.Contains(hidden, name) || slices.Contains(ring, name) || tool.Lookup(name) != nil {
			continue
		}
		// The typed tool of the same name replaces the argv verb adapter.
		if _, typed := mcpTypedCalls[name]; typed || name == "profile" || name == "contacts" {
			continue
		}
		entry, ok := atlas.Lookup(name)
		if !ok && name == "ui" {
			entry, ok = gatewayEntry(name)
		}
		if !ok {
			if _, logged := mcpMissingVerbAtlas.LoadOrStore(name, true); !logged {
				slog.Debug("MCP verb skipped: no atlas entry", "name", name)
			}
			continue
		}
		if entry.AliasOf != "" || !slices.Contains(entry.OS, runtime.GOOS) {
			continue
		}
		out = append(out, mcpVerbCommand(name, entry))
	}
	return out
}

// mcpVerbCommand is the atlas adapter shared by server discovery and help.
func mcpVerbCommand(name string, entry atlas.Entry) yokemcp.RegisteredCommand {
	// Derived flag schemas are descriptive, not an ArgSchema binding: the
	// latter injects defaults and cannot represent arbitrary operands or all
	// pflag types. Keep the existing argv transport and classic behavior intact.
	return yokemcp.RegisteredCommand{
		Usage: cobraSchemaSummary(name, cobraSchemas(name)),
		Name:  name, Synopsis: synopsisOf(name), Effects: slices.Clone(entry.Effects), OS: slices.Clone(entry.OS), Static: true,
		Run: func(ctx context.Context, args []string, stdin, dir string) (string, string, int) {
			if plan, ok := ctx.Value(gatewayPlanKey{}).(*gatewayPlan); ok && name == "ui" {
				out, err := plan.run(ctx, yokemcp.RunToolInput{Name: name, Args: args, Stdin: stdin, Dir: dir})
				if err != nil {
					return "", err.Error(), 1
				}
				return out.Stdout, out.Stderr, out.ExitCode
			}
			if name == "peer" && len(args) > 0 && args[0] == "chat" {
				return "", "use the typed sphere_chat tools for direct messages\n", 2
			}
			return mcpExecVerb(ctx, append([]string{name}, args...), stdin, dir)
		},
	}
}

func mcpExecVerb(ctx context.Context, args []string, stdin, dir string) (string, string, int) {
	if call := mcpHostedFrom(ctx); call != nil {
		return call.exec(ctx, append([]string{call.runner.self}, args...), stdin, dir, nil, false)
	}
	return mcpVerbExec(ctx, append([]string{bashySelfPath()}, args...), stdin, dir)
}

// cobraSchemaSummary adds at most 2 KiB to each discovery description. Full
// schemas are disclosed only by explicit MCP help, never by tools/list.
const mcpVerbSummaryLimit = 2048

func cobraSchemaSummary(name string, schemas map[string]tool.ArgSchema) string {
	if schemas == nil {
		return ""
	}
	footer := "; Full per-path flag schemas: bashy help " + name + " --format=mcp (descriptive; invoke via args). " + MCPCommonOptionsNote(name, schemas[name])
	const truncated = "; ... (summary truncated)"
	var b strings.Builder
	appendPart := func(part string) bool {
		if b.Len()+len(part)+len(truncated)+len(footer) > mcpVerbSummaryLimit {
			b.WriteString(truncated)
			return false
		}
		b.WriteString(part)
		return true
	}
	for _, flag := range schemas[name].Flags {
		if !appendPart(fmt.Sprintf("; --%s (%s)", flag.Name, flag.Type)) {
			return b.String() + footer
		}
	}
	paths := make([]string, 0, len(schemas)-1)
	for path := range schemas {
		if path != name {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	for _, path := range paths {
		if !appendPart("; Command: " + path) {
			break
		}
	}
	return b.String() + footer
}
