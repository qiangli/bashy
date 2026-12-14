package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bashsharp/bashsharp/cli"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/bash/syntax"
	"github.com/qiangli/bashy/internal/mcpcard"
	"github.com/qiangli/coreutils/tool"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/fleet"
)

// Use the same request-local interpreter and exec ladder as the shell front
// door. In particular, never execute bashySelfPath to evaluate script bytes.
func mcpRunScript(ctx context.Context, script, stdin, dir string) (string, string, int, error) {
	if call := mcpHostedFrom(ctx); call != nil {
		// A hosted call never evaluates in the server process: the script
		// runs in a child with the call's scratch home, deadline and cap.
		stdout, stderr, exit := call.exec(ctx, []string{call.runner.self, "-c", script}, stdin, dir, nil, false)
		return stdout, stderr, exit, nil
	}
	var stdout, stderr bytes.Buffer
	exit := cli.RunSessionCommandWithConfig(ctx, cli.SessionIO{
		Command: script, Dir: dir, Env: os.Environ(), Stdin: strings.NewReader(stdin),
		Stdout: &stdout, Stderr: &stderr,
	}, cli.SessionConfig{WireExec: WireSessionExec(false), Preamble: func() string { return PreambleFor(false) }, ExecProcessGroups: true})
	return stdout.String(), stderr.String(), exit, nil
}

func mcpRegisteredSchema(args *fleet.CommandSchema) *tool.ArgSchema {
	if args == nil {
		return nil
	}
	schema := &tool.ArgSchema{}
	for _, p := range args.Positionals {
		schema.Positionals = append(schema.Positionals, tool.ArgParameter{
			Name: p.Name, Type: p.Type, Required: p.Required, Default: p.Default, Enum: slices.Clone(p.Enum),
		})
	}
	for _, f := range args.Flags {
		schema.Flags = append(schema.Flags, tool.ArgFlag{
			Name: f.Name, Shorthand: f.Shorthand, Type: f.Type, Required: f.Required, Default: f.Default, Enum: slices.Clone(f.Enum),
		})
	}
	return schema
}

func mcpRegisteredCommands() ([]yokemcp.RegisteredCommand, error) {
	// The shell's directory fingerprint detects adds/removals. Force a reload
	// here as well so an in-place YAML edit updates the schema and dispatch rung.
	registeredMu.Lock()
	registeredIdx = nil
	registeredMu.Unlock()
	var out []yokemcp.RegisteredCommand
	for _, rec := range registeredCommands() {
		name := rec.Name
		html, err := rec.ReadUI()
		if err != nil {
			return nil, err
		}
		var view *yokemcp.CommandUI
		if rec.UI != "" {
			view = &yokemcp.CommandUI{HTML: html}
		}
		out = append(out, yokemcp.RegisteredCommand{
			Name: name, Synopsis: rec.Synopsis, Usage: rec.Long, UI: view,
			Effects: slices.Clone(rec.Effects), OS: slices.Clone(rec.OS), Schema: mcpRegisteredSchema(rec.Args),
			Run: func(ctx context.Context, argv []string, stdin, dir string) (string, string, int) {
				if _, gateway := ctx.Value(gatewayPlanKey{}).(*gatewayPlan); gateway {
					return gatewayRunRecord(ctx, rec, argv)
				}
				// Quote every word; shell metacharacters in structured arguments are data.
				// Entering the normal interpreter reuses registeredResolver's binder and
				// registeredHandler's download/exec/script/env/cwd dispatch unchanged.
				words := make([]string, 0, len(argv)+1)
				for _, word := range append([]string{name}, argv...) {
					quoted, err := syntax.Quote(word, syntax.LangBash)
					if err != nil {
						return "", err.Error(), 2
					}
					words = append(words, quoted)
				}
				script := strings.Join(words, " ")
				if call := mcpHostedFrom(ctx); call != nil && name == "trove" {
					// Trove reads its layout via the vault client.
					return call.exec(ctx, []string{call.runner.self, "-c", script}, stdin, dir, nil, true)
				}
				stdout, stderr, exit, _ := mcpRunScript(ctx, script, stdin, dir)
				return stdout, stderr, exit
			},
		})
	}
	return out, nil
}

// os.ReadDir sorts names. Include each file's mtime, since editing a record
// in place need not change the containing directory's mtime.
func mcpRingFingerprint() string {
	var out strings.Builder
	for _, dir := range registeredCatalog().CommandDirs() {
		fmt.Fprintf(&out, "%q:", dir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			fmt.Fprintf(&out, "%v;", err)
			continue
		}
		for _, entry := range entries {
			info, err := os.Stat(filepath.Join(dir, entry.Name()))
			if err != nil {
				fmt.Fprintf(&out, "%q:%v;", entry.Name(), err)
				continue
			}
			fmt.Fprintf(&out, "%q:%d:%d;", entry.Name(), info.ModTime().UnixNano(), info.Size())
		}
	}
	return out.String()
}

func watchMCPRegistered(ctx context.Context, srv *mcpsdk.Server, opts yokemcp.Options, interval time.Duration) <-chan struct{} {
	done := make(chan struct{})
	// Refresh on the first tick too, closing the build-to-watch startup gap.
	previous := ""
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				current := mcpRingFingerprint()
				if current == previous {
					continue
				}
				if err := yokemcp.NotifyToolsChanged(srv, opts); err != nil {
					fmt.Fprintln(os.Stderr, "bashy mcp: refresh registered commands:", err)
					continue
				}
				previous = current
			}
		}
	}()
	return done
}

// mcpCommandViewMeta adds presentation data without rewriting command output.
func mcpCommandViewMeta(name string, argv []string, stdout string) map[string]any {
	if name == "ui" {
		var view mcpcard.View
		if json.Unmarshal([]byte(stdout), &view) == nil && view.Schema == mcpcard.ViewSchema {
			return map[string]any{mcpcard.ViewSchema: view}
		}
		// Do not use script source as a title for other ui envelopes.
		argv = nil
	}
	view, err := mcpcard.FromJSON(strings.Join(append([]string{name}, argv...), " "), []byte(stdout))
	if err != nil {
		return nil
	}
	return map[string]any{mcpcard.ViewSchema: view}
}

func configureMCPCommandView() {
	yokemcp.SetDefaultCommandUI(&yokemcp.CommandUI{HTML: mcpcard.AppHTML()})
	yokemcp.SetCommandResultMeta(mcpCommandViewMeta)
}

// mcpInlineView only changes successful responses after the normal policy,
// approval and command handler have all run. The generic MCP app sees the
// document and original invocation in _meta. The model gets a receipt.
func mcpInlineView(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
	return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
		result, err := next(ctx, method, req)
		call, ok := req.(*mcpsdk.CallToolRequest)
		if err != nil || !ok || call.Params == nil || call.Params.Name != "ui" {
			return result, err
		}
		answer, ok := result.(*mcpsdk.CallToolResult)
		if !ok || answer == nil || answer.IsError {
			return result, err
		}
		view, ok := answer.Meta[mcpcard.ViewSchema].(mcpcard.View)
		if !ok {
			return result, err
		}
		var in struct {
			Args []string `json:"args"`
		}
		if json.Unmarshal(call.Params.Arguments, &in) != nil {
			return result, err
		}
		request, parseErr := parseUI(in.Args)
		if parseErr != nil || !request.json || request.output != "" || resolveSavedUI(request, registeredLookup).script == nil {
			return result, err
		}
		receipt := uiReceipt("Inline view", view)
		answer.Meta["bashy/ui-refresh"] = call.Params.Arguments
		answer.Content = []mcpsdk.Content{&mcpsdk.TextContent{Text: receipt}}
		answer.StructuredContent = yokemcp.RunToolOutput{Stdout: receipt}
		return answer, nil
	}
}
