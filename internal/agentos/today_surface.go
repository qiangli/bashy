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

const todayUIExtension = "io.modelcontextprotocol/ui"

type todayClient struct {
	ID      string `json:"id,omitempty"`
	Surface string `json:"surface,omitempty"`
}

func todaySurface(init *mcp.InitializeParams, surface string) (string, todayClient) {
	mode := "text"
	var client todayClient
	if init == nil {
		return mode, client
	}
	if init.ClientInfo != nil {
		client, mode = todayCatalogSurface(init.ClientInfo.Name, surface)
	}
	// A declared MCP Apps UI extension is the strongest evidence and upgrades
	// to inline. Its absence proves nothing: nearly every client sends a
	// capabilities object, and hosts that render apps may not advertise the
	// extension yet, so absence keeps the catalog's answer.
	if init.Capabilities != nil {
		if _, ok := init.Capabilities.Extensions[todayUIExtension]; ok {
			mode = "inline"
		}
	}
	return mode, client
}

func todayCatalogSurface(name, surface string) (todayClient, string) {
	if name == "" {
		return todayClient{}, "text"
	}
	if surface == "" {
		surface = "desktop-chat"
	}
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		return todayClient{}, "text"
	}
	for id, recipe := range recipes {
		if !strings.EqualFold(name, id) && !strings.EqualFold(name, recipe.Title) {
			continue
		}
		for _, s := range recipe.Surfaces {
			if s.ID != surface {
				continue
			}
			client := todayClient{ID: id, Surface: s.ID}
			if s.Cards == "yes" && surface != "terminal" {
				return client, "inline"
			}
			return client, "text"
		}
		break
	}
	return todayClient{}, "text"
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

func registerTodayCard(srv *mcp.Server) {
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
		var init *mcp.InitializeParams
		if req.Session != nil {
			init = req.Session.InitializeParams()
		}
		mode, client := todaySurface(init, in.Surface)
		var data map[string]any
		_ = json.Unmarshal(raw, &data)
		data["surface"] = mode
		data["client"] = client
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
