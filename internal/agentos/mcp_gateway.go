package agentos

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/weave"
)

// The master's sync route names every call with the same task id and
// idempotency key the pull route would use; outpost forwards both headers.
const (
	mcpGatewayTaskHeader = "X-Gateway-Task-Id"
	mcpGatewayKeyHeader  = "X-Gateway-Idempotency-Key"
	// The master also names the calling client (the OAuth client name of a
	// vendor chat UI) on a typed shape call. Attribution only.
	mcpGatewayClientHeader = "X-Gateway-Client"
)

// mcpGatewayState answers a duplicate sync call whose first execution has
// not recorded a result yet; the result follows on the pull route.
type mcpGatewayState struct {
	State  string `json:"state"`
	TaskID string `json:"task_id"`
}

// An apps action may ask for approval before it performs any registration.
// Serialize these calls so a retry cannot pass the host-record check while
// the first call is still settling its script result.
var mcpGatewayAppsActionMu sync.Mutex

func mcpGatewayAppsAction(name string) bool {
	return name == gatewayAppsAdd || name == gatewayAppsBuild
}

func mcpGatewayAppsGated(res mcpsdk.Result) bool {
	call, ok := res.(*mcpsdk.CallToolResult)
	if !ok || call == nil || len(call.Content) != 1 {
		return false
	}
	content, ok := call.Content[0].(*mcpsdk.TextContent)
	if !ok {
		return false
	}
	var status struct {
		Status string `json:"status"`
	}
	if json.Unmarshal([]byte(content.Text), &status) != nil || status.Status != yokemcp.GatedState {
		return false
	}
	// Keep the script's JSON, including its digest and approval ID, intact.
	call.IsError = true
	call.StructuredContent = yokemcp.Gated{State: yokemcp.GatedState, Effects: []string{atlas.EffWrite}}
	return true
}

// mcpGatewayExecute is the --outpost Policy.Execute hook. It runs after the
// policy, so a gated call has already answered {state: "gated"} without a
// claim and the pull route keeps owning approvals. An executing call must
// carry both gateway headers (fail closed) and claims the host record the
// pull conductor shares, so a pull fallback with the same key never runs
// the command a second time.
func mcpGatewayExecute(ctx context.Context, call *mcpsdk.CallToolRequest, next func(context.Context) (mcpsdk.Result, error)) (mcpsdk.Result, error) {
	var header http.Header
	if call.Extra != nil {
		header = call.Extra.Header
	}
	// A typed shape tool settles its caller's tier and its gate before any
	// claim: a refused or gated call must leave the key free for the pull
	// route, exactly like a gated run_tool call.
	if tool, ok := atlas.LookupTypedTool(call.Params.Name); ok {
		if res := mcpGatewayShapeGate(ctx, call, tool); res != nil {
			return res, nil
		}
	}
	if _, room := gatewayRoomEffects[call.Params.Name]; room {
		member, _, valid := gatewayRoomIdentity(header)
		if !valid || !meet.GatewayRoomAdmitted(ctx, member) {
			return mcpGatewayRefusal("meet room access refused"), nil
		}
	}
	homeTool := call.Params.Name == assistantHomeSet || call.Params.Name == assistantHomeShow
	if homeTool {
		caller := (&siteMCP{outpost: true, stamp: mcpGatewayApp}).caller(header)
		if caller.Tier != siteTierOwner || !gatewayContactsOwner(header) {
			return mcpGatewayRefusal("assistant homes require the paired owner; reconnect as the owner and call assistant_home_show({})"), nil
		}
	}
	_, chatTool := gatewayChatEffects[call.Params.Name]
	if chatTool {
		seat, err := gatewayAssistantSeat(ctx, header)
		if err != nil {
			return mcpGatewayRefusal(err.Error()), nil
		}
		ctx = context.WithValue(ctx, gatewaySeatKey{}, seat)
	}
	contactTool := !chatTool && isSocialMCPTool(call.Params.Name)
	if contactTool {
		if res := mcpGatewayContactsGate(call, header); res != nil {
			return res, nil
		}
	}
	if res := mcpGatewayAppsGate(call); res != nil {
		return res, nil
	}
	taskID := strings.TrimSpace(header.Get(mcpGatewayTaskHeader))
	key := strings.TrimSpace(header.Get(mcpGatewayKeyHeader))
	if taskID == "" || key == "" {
		return mcpGatewayRefusal("refused: " + mcpGatewayTaskHeader + " and " + mcpGatewayKeyHeader + " are required"), nil
	}
	if mcpGatewayAppsAction(call.Params.Name) {
		mcpGatewayAppsActionMu.Lock()
		defer mcpGatewayAppsActionMu.Unlock()
		if _, err := weave.GatewayTaskOnHost(key); err == nil {
			return mcpGatewayReplay(key, taskID), nil
		}
		// The script's own approval request is digest-bound. A pending answer
		// must leave the key unclaimed so the approved retry can run it.
		res, err := next(ctx)
		if err == nil && mcpGatewayAppsGated(res) {
			return res, nil
		}
		existing, fresh, claimErr := weave.ClaimGatewayTaskOnHost(key, taskID)
		if claimErr != nil {
			return mcpGatewayRefusal("refused: gateway claim: " + claimErr.Error()), nil
		}
		if !fresh {
			return mcpGatewayReplay(key, existing), nil
		}
		text, exit, reply := mcpGatewayOutcome(res, err)
		if cerr := weave.CompleteGatewayTaskOnHost(key, taskID, text, exit, true, reply); cerr != nil {
			fmt.Fprintln(os.Stderr, "bashy mcp: record gateway result:", cerr)
		}
		return res, err
	}
	existing, fresh, err := weave.ClaimGatewayTaskOnHost(key, taskID)
	if err != nil {
		return mcpGatewayRefusal("refused: gateway claim: " + err.Error()), nil
	}
	if !fresh {
		if homeTool && existing != taskID {
			return mcpGatewayRefusal("gateway task belongs to another exchange; retry assistant_home_show({}) with a fresh task key"), nil
		}
		if chatTool && existing != taskID {
			return mcpGatewayRefusal("gateway task belongs to another exchange; retry the chat call with a fresh task key"), nil
		}
		if contactTool && existing != taskID {
			return mcpGatewayRefusal("contact book access refused"), nil
		}
		return mcpGatewayReplay(key, existing), nil
	}
	res, err := next(ctx)
	text, exit, reply := mcpGatewayOutcome(res, err)
	if cerr := weave.CompleteGatewayTaskOnHost(key, taskID, text, exit, true, reply); cerr != nil {
		fmt.Fprintln(os.Stderr, "bashy mcp: record gateway result:", cerr)
	}
	return res, err
}

func mcpGatewayRefusal(text string) *mcpsdk.CallToolResult {
	return &mcpsdk.CallToolResult{
		IsError: true,
		Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: text}},
	}
}

// mcpGatewayReplay answers a duplicate key from the host record without
// executing: the first sync reply verbatim, a pull-route result in run_tool
// shape, or the task's current state.
func mcpGatewayReplay(key, taskID string) *mcpsdk.CallToolResult {
	task, err := weave.GatewayTaskOnHost(key)
	if err != nil {
		return mcpGatewayRefusal("refused: gateway record: " + err.Error())
	}
	if task.HasResult {
		if len(task.SyncReply) > 0 {
			var res mcpsdk.CallToolResult
			if json.Unmarshal(task.SyncReply, &res) == nil {
				return &res
			}
		}
		return &mcpsdk.CallToolResult{
			IsError:           task.Exit != 0,
			Content:           []mcpsdk.Content{&mcpsdk.TextContent{Text: task.Text}},
			StructuredContent: map[string]any{"stdout": task.Text, "stderr": "", "exit_code": task.Exit},
		}
	}
	return &mcpsdk.CallToolResult{
		IsError:           true,
		Content:           []mcpsdk.Content{&mcpsdk.TextContent{Text: "task " + task.TaskID + " is " + task.State + "; not executed again"}},
		StructuredContent: mcpGatewayState{State: task.State, TaskID: task.TaskID},
	}
}

// mcpGatewayOutcome maps a sync reply to the host record's text and exit.
// run_tool and direct tools report stdout/stderr/exit_code; any other tool
// falls back to its text content and error flag.
func mcpGatewayOutcome(res mcpsdk.Result, err error) (text string, exit int, reply []byte) {
	if err != nil {
		return err.Error(), 1, nil
	}
	call, ok := res.(*mcpsdk.CallToolResult)
	if !ok || call == nil {
		return "", 0, nil
	}
	reply, _ = json.Marshal(call)
	if raw, merr := json.Marshal(call.StructuredContent); merr == nil {
		var out struct {
			Stdout   string `json:"stdout"`
			Stderr   string `json:"stderr"`
			ExitCode *int   `json:"exit_code"`
		}
		if json.Unmarshal(raw, &out) == nil && out.ExitCode != nil {
			return out.Stdout + out.Stderr, *out.ExitCode, reply
		}
	}
	var b strings.Builder
	for _, c := range call.Content {
		if tc, ok := c.(*mcpsdk.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	if call.IsError {
		exit = 1
	}
	return b.String(), exit, reply
}
