package circlechat

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/fleet"
)

func (g *gate) mcp(t *testing.T) {
	const tools = "chat_send,chat_read,chat_list,profile_storage_set,profile_storage_verify"
	ctx, cancel := context.WithTimeout(g.ctx, 3*time.Minute)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "circle-chat-gate", Version: "1"}, nil)
	connect := func(side string) *mcp.ClientSession {
		t.Helper()
		cmd := g.command(ctx, side, true, nil, "mcp", "serve", "--transport", "stdio", "--tools", tools, "--allow", "priv", "--exec-timeout", "60s")
		session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
		if err != nil {
			g.fail(t, "expected MCP stdio session in owner %s's home: %v", side, err)
		}
		return session
	}
	a := connect("a")
	defer a.Close()
	b := connect("b")
	defer b.Close()
	call := func(s *mcp.ClientSession, name string, args map[string]any) (string, string) {
		t.Helper()
		reply, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || reply == nil || reply.IsError {
			g.fail(t, "expected MCP %s to succeed: %v %+v", name, err, reply)
		}
		raw, err := json.Marshal(reply.StructuredContent)
		if err != nil {
			g.fail(t, "expected MCP %s's structured result: %v", name, err)
		}
		out := decode[struct {
			ExitCode       *int `json:"exit_code"`
			Stdout, Stderr string
		}](t, g, name+" command result", string(raw))
		if out.ExitCode == nil || *out.ExitCode != 0 {
			g.fail(t, "expected MCP %s to return command exit code 0: %s", name, raw)
		}
		return out.Stdout, out.Stderr
	}
	out, stderr := call(a, "profile_storage_set", map[string]any{"circle": circle, "address": g.address, "json": true})
	g.verifyOverride(t, out, stderr, false)
	out, stderr = call(a, "profile_storage_verify", map[string]any{"circle": circle, "write": true, "json": true})
	g.verifyOverride(t, out, stderr, true)
	g.sync(t, "b")
	const text = "circle MCP request line"
	const reply = "circle MCP reply line"
	call(a, "chat_send", map[string]any{"name": g.owners["b"].ID, "text": text})
	for range 2 {
		g.expectText(t, "B's CLI inbox after MCP send", g.cli(t, "b", "inbox", "--peek"), text, 1)
	}
	out, _ = call(b, "chat_read", map[string]any{"name": g.owners["a"].ID})
	g.expectText(t, "B's MCP chat read", out, text, 1)
	out, _ = call(b, "chat_list", map[string]any{})
	g.expectText(t, "B's MCP chat list", out, "Fixture A", 1)
	call(b, "chat_send", map[string]any{"name": g.owners["a"].ID, "text": reply})
	out, _ = call(a, "chat_read", map[string]any{"name": g.owners["b"].ID})
	g.expectText(t, "A's MCP chat read", out, reply, 1)
	g.expectChat(t, "a", "b", reply, 1)
}

var bindingName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:-]*$`)

func (g *gate) smoke(t *testing.T) {
	bindings := g.evidence.Bindings
	if len(bindings) != 3 {
		g.fail(t, "expected CIRCLE_CHAT_VENDORS to name exactly three agent bindings, got %q", bindings)
	}
	seen := map[string]bool{}
	for _, binding := range bindings {
		if !bindingName.MatchString(binding) || seen[binding] {
			g.fail(t, "expected three distinct binding names, got %q", bindings)
		}
		seen[binding] = true
	}
	sides := []string{"a", "b", "c"}
	probesOK := true
	toolNames := map[string]string{}
	seats := make([]string, len(sides))
	for i, side := range sides {
		binding := bindings[i]
		r := g.verb(side, "agent", "verify", "--live", "--timeout", "50s", "--json", "--", binding)
		var checks []fleet.Check
		err := json.Unmarshal([]byte(r.stdout), &checks)
		if r.err != nil || err != nil || len(checks) != 1 || !checks[0].OK || checks[0].Skipped {
			msg := fmt.Sprintf("expected binding %q's live probe to pass on %s: %v %s", binding, side, r.err, r.detail())
			t.Error(msg)
			entry := &g.evidence.Cases[len(g.evidence.Cases)-2]
			if entry.Error != "" {
				entry.Error += "\n"
			}
			entry.Error += msg
			probesOK = false
			continue
		}
		agent := decode[fleet.Agent](t, g, "binding "+binding, g.cli(t, side, "agent", "show", "--json", "--", binding))
		if first, duplicate := toolNames[agent.Tool]; agent.Tool == "" || duplicate {
			g.fail(t, "expected binding %q to select a distinct vendor tool, got %q also used by %q", binding, agent.Tool, first)
		}
		toolNames[agent.Tool] = binding
		seats[i] = agent.Name
	}
	if !probesOK {
		return
	}

	room := g.openBoard(t, seats[0], seats[1]+"@"+g.owners["b"].name, seats[2]+"@"+g.owners["c"].name)
	targets := []string{"b", "a", "a"}
	for i, side := range sides {
		if i != 0 {
			g.expectText(t, "initial shared board in "+side, g.boardHistory(t, side, room), smokeBoard("a"), 1)
		}
		instruction := fmt.Sprintf("Run these three commands in order, once each. Stop if a command fails.\n"+
			"bashy chat send %s %s\nbashy meet tell %s --as %s %s\nbashy inbox --peek",
			g.owners[targets[i]].ID, smokeChat(side), room, seats[i], smokeBoard(side))
		ctx, cancel := context.WithTimeout(g.ctx, 100*time.Second)
		r := capture(g.command(ctx, side, false, []string{"BASHY_AGENT=" + seats[i]},
			"chat", "--agent", bindings[i], "--timeout", "90s", "--instruction", instruction), nil)
		cancel()
		g.must(t, "expected "+bindings[i]+" to finish its headless send, post, and inbox turn", r)
	}

	for _, receiver := range sides {
		transcript := g.boardHistory(t, receiver, room)
		inbox := g.cli(t, receiver, "inbox", "--peek")
		for i, sender := range sides {
			if sender == receiver {
				continue
			}
			g.expectText(t, receiver+"'s board after "+bindings[i]+"'s post", transcript, smokeBoard(sender), 1)
			want := 0
			if g.owners[receiver].ID == g.owners[targets[i]].ID {
				want = 1
			}
			g.expectText(t, receiver+"'s inbox after "+bindings[i]+"'s send", inbox, smokeChat(sender), want)
		}
	}
}

func smokeBoard(side string) string { return "circle-smoke-board-" + side }
func smokeChat(side string) string  { return "circle-smoke-chat-" + side }

func (g *gate) matrixMCP(t *testing.T, seat matrixSeat, name string, args map[string]any) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(g.ctx, 70*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "circle-chat-gate", Version: "1"}, nil)
	cmd := g.command(ctx, seat.side, true, seat.env, "mcp", "serve", "--transport", "stdio",
		"--tools", "chat_send,chat_read", "--allow", "priv", "--exec-timeout", "60s")
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		g.fail(t, "expected MCP stdio for %s: %v", seat.address(), err)
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		g.fail(t, "expected MCP tools/list for %s: %v", seat.address(), err)
	}
	for _, tool := range list.Tools {
		if tool.Name == name {
			reply, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
			if err != nil || reply == nil || reply.IsError {
				g.fail(t, "expected MCP %s for %s: %v %+v", name, seat.address(), err, reply)
			}
			raw, err := json.Marshal(reply.StructuredContent)
			if err != nil {
				g.fail(t, "expected MCP %s to return its command result: %v", name, err)
			}
			out := decode[struct {
				ExitCode       *int `json:"exit_code"`
				Stdout, Stderr string
			}](t, g, name+" command result", string(raw))
			if out.ExitCode != nil && *out.ExitCode != 0 && strings.Contains(out.Stderr, "no participant answers to that name") {
				g.expectedFailure(t, "new", "MCP "+name+" cannot resolve the owned outpost; call it with name="+fmt.Sprint(args["name"]))
			}
			if out.ExitCode == nil || *out.ExitCode != 0 {
				g.fail(t, "expected MCP %s to succeed for %s: %s", name, seat.address(), raw)
			}
			return out.Stdout
		}
	}
	g.expectedFailure(t, "71b47dca", "MCP tools/list does not advertise "+name+" for the owned-outpost chat seat")
	return ""
}
