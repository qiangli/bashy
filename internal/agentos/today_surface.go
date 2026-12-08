package agentos

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

const todayCardURI = "ui://bashy/today"

//go:embed today_card.html
var todayCardHTML string

// todaySurface uses the catalog, never a vendor-specific UI guess. An empty
// client is a direct terminal invocation, even when Bashy is installed.
func todaySurface(client, surface string, machine, outpost bool) string {
	if client == "" || surface == "terminal" {
		return "text"
	}
	recipes, err := readConnectRecipes(connectRecipes)
	if err == nil {
		for id, recipe := range recipes {
			if !strings.EqualFold(client, id) && !strings.EqualFold(client, recipe.Title) {
				continue
			}
			if surface == "" {
				surface = "desktop-chat"
			}
			for _, s := range recipe.Surfaces {
				if s.ID == surface && s.Cards == "yes" {
					return "inline"
				}
			}
			break
		}
	}
	// Release scope (owner, 2026-12-08): today is supported only where the
	// assistant renders web apps inline. Every other surface gets the same
	// sections as plain text with a note that the inline view is not supported
	// there yet; window and link alternatives are planned later.
	return "text"
}

type todayDocument struct {
	Schema   string `json:"schema"`
	Sections []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Items []struct {
			ID      string `json:"id"`
			Title   string `json:"title"`
			Summary string `json:"summary"`
			Next    string `json:"next"`
			Answers []struct {
				Label   string `json:"label"`
				Command string `json:"command"`
			} `json:"answers,omitempty"`
		} `json:"items"`
	} `json:"sections"`
	CaughtUp string `json:"caught_up"`
}

var todayRead = func(ctx context.Context) ([]byte, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, exe, "today", "--json").Output()
}

func todayText(d todayDocument) string {
	var b strings.Builder
	for _, section := range d.Sections {
		fmt.Fprintln(&b, section.Title)
		for _, item := range section.Items {
			fmt.Fprintf(&b, "- %s [%s]: %s\n  %s\n", item.Title, item.ID, item.Summary, item.Next)
		}
	}
	if d.CaughtUp != "" {
		fmt.Fprintln(&b, d.CaughtUp)
	}
	return b.String()
}

func registerTodayCard(srv *mcp.Server, machine, outpost bool) {
	srv.AddResource(&mcp.Resource{URI: todayCardURI, Name: "Today", MIMEType: roomCardMIME}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: todayCardURI, MIMEType: roomCardMIME, Text: todayCardHTML, Meta: mcp.Meta{"ui": map[string]any{"prefersBorder": true, "csp": map[string]any{"connectDomains": []string{}, "resourceDomains": []string{}}}}}}}, nil
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "today", Description: "Show the person's complete today page. Preserve its sections and item order; present the returned surface without rewriting it.", Meta: mcp.Meta{"ui": map[string]any{"resourceUri": todayCardURI, "visibility": []string{"model", "app"}}}, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		Surface string `json:"surface,omitempty"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := todayRead(ctx)
		if err != nil {
			return mcpGatewayRefusal(err.Error()), nil, nil
		}
		var doc todayDocument
		if err = json.Unmarshal(raw, &doc); err != nil || doc.Schema != "dhnt.today/v1" {
			return mcpGatewayRefusal("today returned an invalid dhnt.today/v1 page"), nil, nil
		}
		client := ""
		if req.Session != nil {
			if init := req.Session.InitializeParams(); init != nil && init.ClientInfo != nil {
				client = init.ClientInfo.Name
			}
		}
		mode := todaySurface(client, in.Surface, machine, outpost)
		var data map[string]any
		_ = json.Unmarshal(raw, &data)
		data["surface"] = mode
		body := todayText(doc)
		if mode == "text" {
			body += "The inline today view is not supported on this surface yet.\n"
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: body}}, StructuredContent: data}, nil, nil
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "today_answer", Description: "Apply an answer button from today's page. App-only.", Meta: mcp.Meta{"ui": map[string]any{"visibility": []string{"app"}}}}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		Command string `json:"command"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := todayRead(ctx)
		if err != nil {
			return mcpGatewayRefusal(err.Error()), nil, nil
		}
		var doc todayDocument
		if json.Unmarshal(raw, &doc) != nil {
			return mcpGatewayRefusal("invalid today page"), nil, nil
		}
		allowed := false
		for _, section := range doc.Sections {
			for _, item := range section.Items {
				for _, answer := range item.Answers {
					if answer.Command == in.Command {
						allowed = true
					}
				}
			}
		}
		parts := strings.Fields(in.Command)
		if !allowed || len(parts) != 4 || parts[0] != "bashy" || parts[1] != "approve" || (parts[2] != "allow" && parts[2] != "deny") {
			return mcpGatewayRefusal("answer command is not an available approval"), nil, nil
		}
		exe, err := os.Executable()
		if err != nil {
			return mcpGatewayRefusal(err.Error()), nil, nil
		}
		output, err := exec.CommandContext(ctx, exe, parts[1:]...).CombinedOutput()
		if err != nil {
			return mcpGatewayRefusal(string(output)), nil, nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(output)}}}, nil, nil
	})
}
