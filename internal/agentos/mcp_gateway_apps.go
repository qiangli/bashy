package agentos

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/telemetry"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

const (
	gatewayAppsDiscover = "apps_discover"
	gatewayAppsHostList = "apps_host_list"
	gatewayAppsAdd      = "apps_add"
	gatewayAppsBuild    = "apps_build"
)

var gatewayAppsEffects = map[string][]string{
	gatewayAppsDiscover: {atlas.EffRead, atlas.EffNet},
	gatewayAppsHostList: {atlas.EffRead},
	gatewayAppsAdd:      {atlas.EffRead, atlas.EffWrite, atlas.EffNet},
	gatewayAppsBuild:    {atlas.EffRead, atlas.EffWrite, atlas.EffExec, atlas.EffNet},
}

type gatewayAppsDiscoverInput struct {
	Host   string `json:"host,omitempty" jsonschema:"own host selected by the gateway"`
	Need   string `json:"need,omitempty" jsonschema:"what app or capability to find"`
	Max    int    `json:"max,omitempty" jsonschema:"maximum candidates, 1 through 100"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"preview without inventory, network or writes"`
}

type gatewayAppsHostInput struct {
	Host string `json:"host,omitempty" jsonschema:"own host selected by the gateway"`
}

type gatewayAppsActionInput struct {
	Host   string `json:"host,omitempty" jsonschema:"own host selected by the gateway"`
	Name   string `json:"name" jsonschema:"candidate name from apps_discover"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"preview without registration"`
}

// Tests replace this seam with a fake; production invokes the release's
// Bash# skill-script through the same Bashy command runner as other verbs.
var gatewayAppsRun = func(ctx context.Context, args []string) (string, string, int) {
	if mcpHostedFrom(ctx) == nil {
		return gatewayAppsRunProgress(ctx, args, nil)
	}
	script := resolveAdapterScript("examples", "apps")
	if script == "" {
		return "", "apps skill-script unavailable", 126
	}
	// Apps reads its packaged sources and starter records from this directory.
	script, err := filepath.Abs(script)
	if err != nil {
		return "", err.Error(), 126
	}
	return mcpVerbExec(ctx, append([]string{bashySelfPath(), "--bashsharp", scriptArg(script)}, args...), "", filepath.Dir(script))
}

type gatewayAppsProgress struct {
	Step           string `json:"step"`
	Door           string `json:"door"`
	StepsCompleted int    `json:"steps_completed"`
	ElapsedMS      int64  `json:"elapsed_ms"`
	Estimate       struct {
		Status   string `json:"status"`
		MedianMS int64  `json:"median_ms"`
		P90MS    int64  `json:"p90_ms"`
	} `json:"estimate"`
}

// The skill emits bounded numeric progress on stderr; the tool's existing MCP
// progress token carries it live without putting a progress frame in a reply.
var gatewayAppsRunProgress = func(ctx context.Context, args []string, report func(gatewayAppsProgress)) (string, string, int) {
	script := resolveAdapterScript("examples", "apps")
	if script == "" {
		return "", "apps skill-script unavailable", 126
	}
	script, err := filepath.Abs(script)
	if err != nil {
		return "", err.Error(), 126
	}
	cmd := exec.CommandContext(ctx, bashySelfPath(), append([]string{"--bashsharp", scriptArg(script)}, args...)...)
	cmd.Dir = filepath.Dir(script)
	cmd.Env = os.Environ()
	if report != nil {
		cmd.Env = append(cmd.Env, "BASHY_APPS_PROGRESS=1")
	}
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	if parent := carrier.Get("traceparent"); parent != "" {
		cmd.Env = append(cmd.Env, "BASHY_STAGE_TRACEPARENT="+parent)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	pipe, err := cmd.StderrPipe()
	if err != nil {
		return "", err.Error(), 126
	}
	if err = cmd.Start(); err != nil {
		return "", err.Error(), 126
	}
	scan := bufio.NewScanner(pipe)
	scan.Buffer(make([]byte, 4096), 64<<10)
	for scan.Scan() {
		line := scan.Text()
		if strings.HasPrefix(line, "BASHY_APPS_PROGRESS ") {
			var p gatewayAppsProgress
			if report != nil && json.Unmarshal([]byte(strings.TrimPrefix(line, "BASHY_APPS_PROGRESS ")), &p) == nil && p.StepsCompleted > 0 && p.StepsCompleted <= 256 && len(p.Step) <= 48 && len(p.Door) <= 48 {
				report(p)
			}
			continue
		}
		if stderr.Len() < 4096 {
			fmt.Fprintln(&stderr, line)
		}
	}
	if scan.Err() != nil {
		_, _ = io.Copy(io.Discard, pipe)
	}
	err = cmd.Wait()
	if err != nil {
		if cmd.ProcessState != nil {
			return stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()
		}
		return stdout.String(), stderr.String() + err.Error(), 126
	}
	return stdout.String(), stderr.String(), 0
}

func mcpGatewayAppsGate(call *mcpsdk.CallToolRequest) *mcpsdk.CallToolResult {
	switch call.Params.Name {
	case gatewayAppsDiscover:
		var in gatewayAppsDiscoverInput
		if err := json.Unmarshal(call.Params.Arguments, &in); err != nil || in.Max < 0 || in.Max > 100 || strings.HasPrefix(in.Need, "-") {
			return mcpGatewayRefusal("invalid apps_discover arguments")
		}
	case gatewayAppsAdd, gatewayAppsBuild:
		var in gatewayAppsActionInput
		if err := json.Unmarshal(call.Params.Arguments, &in); err != nil || strings.TrimSpace(in.Name) == "" || strings.HasPrefix(in.Name, "-") {
			return mcpGatewayRefusal("app name is required")
		}
	}
	return nil
}

func gatewayAppsReply(ctx context.Context, req *mcpsdk.CallToolRequest, args []string) (*mcpsdk.CallToolResult, any, error) {
	if i := slices.Index(args, "--"); i >= 0 {
		args = slices.Insert(args, i, "--json")
	} else {
		args = append(args, "--json")
	}
	verb := ""
	if len(args) > 0 {
		verb = args[0]
	}
	ctx, finish := telemetry.BeginInvocation(ctx, "apps", verb)
	var stdout, stderr string
	var exit int
	if req != nil && req.Params.GetProgressToken() != nil && req.Session != nil {
		token := req.Params.GetProgressToken()
		stdout, stderr, exit = gatewayAppsRunProgress(ctx, args, func(p gatewayAppsProgress) {
			message := fmt.Sprintf("%s: %d ms elapsed", p.Step, p.ElapsedMS)
			if p.Estimate.Status == "estimated" {
				message += fmt.Sprintf("; expected %d–%d ms", p.Estimate.MedianMS, p.Estimate.P90MS)
			}
			_ = req.Session.NotifyProgress(ctx, &mcpsdk.ProgressNotificationParams{ProgressToken: token, Progress: float64(p.StepsCompleted), Message: message})
		})
	} else {
		stdout, stderr, exit = gatewayAppsRun(ctx, args)
	}
	finish(exit)
	if !json.Valid([]byte(stdout)) {
		return mcpGatewayRefusal(fmt.Sprintf("apps skill-script returned invalid JSON (exit %d): %s", exit, stderr)), nil, nil
	}
	return &mcpsdk.CallToolResult{IsError: exit != 0,
		Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: stdout}}}, nil, nil
}

func registerGatewayAppsTools(srv *mcpsdk.Server) {
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: gatewayAppsDiscover, Description: "Discover apps on your own host from public evidence and local inventory."},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, in gatewayAppsDiscoverInput) (*mcpsdk.CallToolResult, any, error) {
			args := []string{"discover"}
			if in.Max != 0 {
				args = append(args, "--max", fmt.Sprint(in.Max))
			}
			if in.DryRun {
				args = append(args, "--dry-run")
			}
			if in.Need != "" {
				args = append(args, "--", in.Need)
			}
			return gatewayAppsReply(ctx, req, args)
		})
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: gatewayAppsHostList, Description: "List connected apps and inventory on your own host."},
		func(ctx context.Context, req *mcpsdk.CallToolRequest, _ gatewayAppsHostInput) (*mcpsdk.CallToolResult, any, error) {
			return gatewayAppsReply(ctx, req, []string{"list"})
		})
	for _, tool := range []struct{ name, verb string }{{gatewayAppsAdd, "add"}, {gatewayAppsBuild, "build"}} {
		mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: tool.name, Description: "Run an app action on your own host; the apps skill-script asks for digest-bound approval before registration."},
			func(ctx context.Context, req *mcpsdk.CallToolRequest, in gatewayAppsActionInput) (*mcpsdk.CallToolResult, any, error) {
				args := []string{tool.verb}
				if in.DryRun {
					args = append(args, "--dry-run")
				}
				args = append(args, "--", in.Name)
				return gatewayAppsReply(ctx, req, args)
			})
	}
}
