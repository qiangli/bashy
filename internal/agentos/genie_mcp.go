package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/src"
	"github.com/spf13/cobra"
)

// Local stdio only. Preserve stdout and structured data for command callers.
// Discovery and failed or denied commands do not consume the notice.
func genieCommandNotice(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
	return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
		result, err := next(ctx, method, req)
		call, ok := req.(*mcpsdk.CallToolRequest)
		if err != nil || !ok || call.Params == nil || method != "tools/call" {
			return result, err
		}
		answer, ok := result.(*mcpsdk.CallToolResult)
		if !ok || answer == nil || answer.IsError {
			return result, err
		}
		if out, ok := answer.StructuredContent.(yokemcp.RunToolOutput); ok && out.ExitCode != 0 {
			return result, err
		}
		var in yokemcp.RunToolInput
		if json.Unmarshal(call.Params.Arguments, &in) != nil {
			return result, err
		}
		if call.Params.Name != "run_tool" {
			in.Name = call.Params.Name
		}
		app := ""
		switch in.Name {
		case "today":
			if len(in.Args) == 0 || len(in.Args) == 1 && (in.Args[0] == "--json" || in.Args[0] == "--html") {
				app = "today"
			}
		case "shape":
			if len(in.Args) >= 2 && in.Args[0] == "reading" && readingName.MatchString(in.Args[1]) {
				app = in.Args[1]
			}
		}
		if app != "" {
			if n, _ := state.GenieAccess(src.Home(), app, siteHostOwnerLine(), "open", ""); n != nil {
				answer.Content = append(answer.Content, &mcpsdk.TextContent{Text: n.Message + " — Keep or Put it back (shape_undo)."})
			}
		}
		return result, err
	}
}

// The reading app exposes its one read operation through run_tool as well
// as its page. The result contains only an aggregate, never a visit.
func readingCommand(o *shapeCLIOptions) *cobra.Command {
	return &cobra.Command{Use: "reading APP", Short: "Read a local reading tracker's initial count", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		name := args[0]
		if o.Remote != "" || !readingName.MatchString(name) {
			return errors.New("choose a local reading tracker from bashy app list")
		}
		a, ok := fleet.New(fleet.WithoutCloudOverlay()).App(name)
		if !ok || !a.IsShaped() {
			return errors.New("reading tracker unavailable; check bashy app list")
		}
		root, e := os.OpenRoot(a.Source)
		if e != nil {
			return e
		}
		defer root.Close()
		b, e := root.ReadFile(filepath.Join("public", "reading.json"))
		if e != nil {
			return e
		}
		var stats struct {
			Reads int `json:"reads"`
		}
		if e = json.Unmarshal(b, &stats); e != nil {
			return e
		}
		return json.NewEncoder(c.OutOrStdout()).Encode(stats)
	}}
}
