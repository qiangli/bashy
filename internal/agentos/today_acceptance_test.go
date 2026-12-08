package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
)

func todayAcceptanceJSON[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("decode Today acceptance JSON: %v\n%s\nRerun go test -run '^TestTodayAcceptance$' ./internal/agentos", err, raw)
	}
	return value
}

func TestTodayAcceptance(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve the Bashy checkout: %v. Rerun TestTodayAcceptance from the checkout", err)
	}
	app := filepath.Join(root, "examples", "today")
	bin := filepath.Join(t.TempDir(), "bashy")
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if runtime.GOOS == "windows" {
		bin += ".exe"
		goBin += ".exe"
	}
	build := exec.CommandContext(ctx, goBin, "build", "-o", bin, "./cmd/bashy")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build the local Bashy server: %v\n%s\nCheck go build ./cmd/bashy", err, out)
	}
	goEnv, err := exec.CommandContext(ctx, goBin, "env", "GOMODCACHE", "GOCACHE").Output()
	if err != nil {
		t.Fatalf("resolve the Go caches: %v. Check go env GOMODCACHE GOCACHE", err)
	}
	modCache, buildCache, _ := strings.Cut(strings.TrimSpace(string(goEnv)), "\n")

	hub := cloudboxfake.New(t)
	card, err := os.ReadFile(filepath.Join(app, "card.html"))
	if err != nil {
		t.Fatalf("read the Today view: %v. Check examples/today/card.html", err)
	}
	write := func(path string, content []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatalf("create the fixture directory: %v. Check the test temp directory", err)
		}
		if err := os.WriteFile(path, content, 0600); err != nil {
			t.Fatalf("write the fixture: %v. Check the test temp directory", err)
		}
	}
	type owner struct {
		home, bashyHome string
		command         func(...string) *exec.Cmd
		run             func(...string) []byte
	}
	newOwner := func(principal, agent string) owner {
		t.Helper()
		home := t.TempDir()
		bashyHome := filepath.Join(home, ".bashy")
		commands := filepath.Join(home, "commands")
		address := principal + "@example.invalid"
		pairing := hub.PairHost(t, hub.AddOwner(address), principal+"-desk")
		record, err := json.Marshal(map[string]any{"cloudbox": map[string]string{
			"portal_url": hub.URL(), "owner_email": address, "token": pairing,
		}})
		if err != nil {
			t.Fatalf("encode fake pairing: %v. Check cloudboxfake.PairHost", err)
		}
		write(filepath.Join(bashyHome, "outpost", "agent.json"), record)
		env := []string{
			"BASHY_CLOUDBOX_URL=" + hub.URL(), "HOME=" + home, "USERPROFILE=" + home,
			"BASHY_HOME=" + bashyHome, "BASHY_COMMANDS_DIR=" + commands,
			"BASHY_FLEET_DIR=" + filepath.Join(home, "fleet"),
			"XDG_CONFIG_HOME=" + filepath.Join(home, "config"), "XDG_DATA_HOME=" + filepath.Join(home, "data"),
			"BASHY_PRINCIPAL=" + principal, "BASHY_AGENT=" + agent,
			"PATH=" + strings.Join([]string{filepath.Dir(bin), filepath.Dir(goBin), os.Getenv("PATH")}, string(os.PathListSeparator)),
			"GIT_AUTHOR_NAME=Today fixture", "GIT_COMMITTER_NAME=Today fixture",
			"GIT_AUTHOR_EMAIL=fixture@example.invalid", "GIT_COMMITTER_EMAIL=fixture@example.invalid",
			"BASHY_OFFLINE=1", "BASHY_SELF=" + bin, "BASHY_EXE=" + bin,
			"BASHPP_GO=" + goBin, "GOPROXY=off", "GOTOOLCHAIN=local",
			"GOMODCACHE=" + strings.TrimSpace(modCache), "GOCACHE=" + strings.TrimSpace(buildCache),
		}
		for _, key := range []string{"TMPDIR", "TMP", "TEMP", "SYSTEMROOT", "WINDIR"} {
			if value, ok := os.LookupEnv(key); ok {
				env = append(env, key+"="+value)
			}
		}
		command := func(args ...string) *exec.Cmd {
			cmd := exec.CommandContext(ctx, bin, args...)
			cmd.Dir, cmd.Env = home, env
			return cmd
		}
		run := func(args ...string) []byte {
			t.Helper()
			cmd := command(args...)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("bashy %s failed: %v\n%s%s\nRerun go test -run '^TestTodayAcceptance$' ./internal/agentos", strings.Join(args, " "), err, out, &stderr)
			}
			return out
		}
		write(filepath.Join(commands, "card.html"), card)
		for _, file := range []string{"sources.yaml", "starters.yaml"} {
			data, err := os.ReadFile(filepath.Join(root, "examples", "apps", file))
			if err != nil {
				t.Fatalf("read Apps defaults: %v. Check examples/apps/%s", err, file)
			}
			write(filepath.Join(bashyHome, "src", "bashy", "examples", "apps", file), data)
		}
		run("commands", "add", "today",
			"--set", "exec.0="+bin, "--set", "exec.1=--bashsharp",
			"--set", "exec.2="+filepath.Join(app, "today.bsh"),
			"--set", "effects.0=read", "--set", "effects.1=write",
			"--set", "effects.2=exec", "--set", "effects.3=net",
			"--set", "ui=card.html",
		)
		run("commands", "add", "apps",
			"--set", "exec.0="+bin, "--set", "exec.1=--bashsharp",
			"--set", "exec.2="+filepath.Join(root, "examples", "apps", "apps.bsh"),
		)
		return owner{home, bashyHome, command, run}
	}
	connect := func(t *testing.T, o owner, name string) *mcp.ClientSession {
		t.Helper()
		var stderr bytes.Buffer
		cmd := o.command("mcp", "serve", "--tools", "today")
		cmd.Stderr = &stderr
		client := mcp.NewClient(&mcp.Implementation{Name: name, Version: "1"}, nil)
		session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
		if err != nil {
			t.Fatalf("connect local MCP: %v\n%s\nCheck bashy mcp serve --tools today", err, &stderr)
		}
		t.Cleanup(func() { _ = session.Close() })
		return session
	}
	call := func(t *testing.T, session *mcp.ClientSession, args ...string) (string, []byte) {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "today", Arguments: map[string]any{"args": append([]string{}, args...)}})
		if err != nil || result.IsError || len(result.Content) != 1 {
			t.Fatalf("Today MCP call %v failed: %v, result %+v. Run bashy today --json", args, err, result)
		}
		content, ok := result.Content[0].(*mcp.TextContent)
		if !ok {
			t.Fatalf("Today MCP call %v returned %T. Run bashy today for the expected text", args, result.Content[0])
		}
		structured, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatalf("encode Today structured content: %v. Inspect bashy today --json", err)
		}
		return content.Text, structured
	}

	type item struct{ ID, Title, Summary string }
	type section struct {
		ID, Title string
		Items     []item
	}
	type page struct {
		Schema, Owner string
		LastSeen      time.Time `json:"last_seen"`
		Sections      []section
		Limited       bool
		LimitedReason string `json:"limited_reason"`
	}
	sectionOrder := func(p page) []string {
		var ids []string
		for _, s := range p.Sections {
			ids = append(ids, s.ID)
		}
		return ids
	}
	a := newOwner("owner-a", "duet")
	b := newOwner("owner-b", "dots")

	a.run("agent", "add", "duet", "--tool", "codex", "--model", "gpt5.6-sol")
	a.run("agent", "add", "dots", "--tool", "codex", "--model", "gpt5.6-sol")
	a.run("meet", "open", "--topic", "Acceptance room", "--board", "--participant", "duet", "--participant", "dots")
	type roomRow struct {
		Type  string
		Attrs struct{ ID string }
	}
	var room string
	for line := range strings.Lines(string(a.run("meet", "list", "--json"))) {
		row := todayAcceptanceJSON[roomRow](t, []byte(line))
		if row.Type == "meet/room" {
			room = row.Attrs.ID
			break
		}
	}
	if room == "" {
		t.Fatal("the acceptance board is missing. Run bashy meet list --json")
	}
	postMessage := a.command("meet", "tell", room, "--as", "dots", "Acceptance room message")
	postMessage.Env = append(postMessage.Env, "BASHY_AGENT=dots")
	if out, err := postMessage.CombinedOutput(); err != nil {
		t.Fatalf("the dots seat could not post to the fixture room: %v\n%s\nRun bashy meet show %s", err, out, room)
	}
	a.run("todo", "add", "Acceptance work item", "--no-sprint")
	sink := filepath.Join(a.home, "feed-remote")
	copy := filepath.Join(a.home, "feed-copy")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir, cmd.Env = a.home, a.command().Env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("prepare the local feed repository: %v\n%s\nCheck git %s", err, out, strings.Join(args, " "))
		}
	}
	git("init", "--bare", "--initial-branch=main", sink)
	post := filepath.Join(a.home, "post.md")
	write(post, []byte("Acceptance post body\n"))
	a.run("feed", "sink", "add", "github", "fixture", sink)
	a.run("feed", "post", post, "--headline", "Acceptance feed post", "--dek", "Acceptance feed summary", "--no-index")
	git("clone", sink, copy)
	a.run("feed", "follow", copy)
	a.run("feed", "fetch", "--json")

	today := time.Now().UTC()
	catalog := fmt.Sprintf(`{"schema":"bashy-app-records-v1","records":[{
		"name":"Fixture CLI","url":"https://fixture.example.invalid/","publisher":"fixture.example.invalid",
		"verified":%[1]q,"expires":%[2]q,"evidence":[
			{"field":"publisher","value":"fixture.example.invalid","source":"https://fixture.example.invalid/","date":%[1]q},
			{"field":"route","value":{"kind":"cli","address":"https://fixture.example.invalid/cli","requires":"bashy","access":"open"},"source":"https://fixture.example.invalid/","date":%[1]q}
		]}]}`, today.Format(time.DateOnly), today.AddDate(0, 0, 30).Format(time.DateOnly))
	write(filepath.Join(a.bashyHome, "apps", "catalog", "fixture.json"), []byte(catalog))
	type appAdd struct {
		Status     string
		ApprovalID string `json:"approval_id"`
	}
	add := todayAcceptanceJSON[appAdd](t, a.run("apps", "add", "--json", "--", "Fixture CLI"))
	if add.Status == "gated" && add.ApprovalID != "" {
		approve := a.command("approve", "allow", add.ApprovalID)
		approve.Env = append(approve.Env, "BASHY_AGENT=")
		if out, err := approve.CombinedOutput(); err != nil {
			t.Fatalf("the fixture owner could not approve the Apps connection: %v\n%s\nRun bashy approve show %s", err, out, add.ApprovalID)
		}
		add = todayAcceptanceJSON[appAdd](t, a.run("apps", "add", "--json", "--", "Fixture CLI"))
	}
	if add.Status != "connected" {
		t.Fatalf("fixture app did not connect: %+v. Run bashy apps list --json", add)
	}
	a.run("approve", "request", "--kind", "approval", "--title", "Acceptance local approval", "--json")
	wantItem := []string{"Acceptance local approval", "Acceptance room message", "Acceptance work item", "Acceptance feed post", "Fixture CLI"}

	for _, name := range []string{"duet", "dots", "claude", "chatgpt"} {
		t.Run(name, func(t *testing.T) {
			session := connect(t, a, name)
			list, err := session.ListTools(ctx, nil)
			if err != nil {
				t.Fatalf("list Today tools: %v. Run bashy mcp tools --tools today", err)
			}
			i := slices.IndexFunc(list.Tools, func(tool *mcp.Tool) bool { return tool.Name == "today" })
			if i == -1 {
				t.Fatal("the registered Today tool is absent. Run bashy mcp tools --tools today")
			}
			ui, _ := list.Tools[i].Meta["ui"].(map[string]any)
			uri, _ := ui["resourceUri"].(string)
			if uri == "" {
				t.Fatal("the Today tool has no _meta.ui.resourceUri. Check bashy commands show today")
			}
			view, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
			if err != nil || len(view.Contents) != 1 || view.Contents[0].Text != string(card) {
				t.Fatalf("Today did not serve its declared view: %v. Check bashy commands show today", err)
			}
			if got, _ := call(t, session); got != string(a.run("today")) {
				t.Errorf("Today MCP text differs from bashy today: %q. Run bashy today", got)
			}
			raw, structured := call(t, session, "--json")
			p := todayAcceptanceJSON[page](t, structured)
			if p.Schema != "dhnt.today/v1" || p.Limited || !slices.Equal(sectionOrder(p), []string{"needs_you", "people", "work", "following", "apps"}) {
				t.Fatalf("Today MCP structured content did not contain the five populated sections in order: %s. Run bashy today --json", structured)
			}
			for i, section := range p.Sections {
				if !slices.ContainsFunc(section.Items, func(entry item) bool {
					return entry.Title == wantItem[i] || entry.Summary == wantItem[i]
				}) {
					t.Fatalf("Today section %s is missing %q: %+v. Run bashy today --json", section.ID, wantItem[i], section.Items)
				}
			}
			if fromText := todayAcceptanceJSON[page](t, []byte(raw)); !reflect.DeepEqual(fromText, p) {
				t.Fatalf("Today text and structured pages differ: %s versus %s. Run bashy today --json", raw, structured)
			}
		})
	}
	if t.Failed() {
		return
	}
	t.Run("two_owners_approval", func(t *testing.T) {
		const title = "Approve the Today acceptance request"
		request := todayAcceptanceJSON[struct{ ID string }](t, a.run("approve", "request", "--kind", "approval", "--title", title, "--json"))
		if request.ID == "" {
			t.Fatal("approval request has no ID. Run bashy approve list --json")
		}
		assertPending := func(o owner, label string, want bool) {
			t.Helper()
			raw := o.run("today", "--json")
			p := todayAcceptanceJSON[page](t, raw)
			for _, section := range p.Sections {
				if section.ID == "needs_you" && slices.ContainsFunc(section.Items, func(i item) bool {
					return i.ID == "approve:"+request.ID && i.Title == title
				}) {
					if !want {
						t.Fatalf("answered approval still appears in Needs you: %s. Run bashy approve list --json", raw)
					}
					return
				}
			}
			if want {
				t.Fatalf("approval %s is missing from %s's Needs you: %s. Run bashy approve list --json in that owner's home", request.ID, label, raw)
			}
		}
		assertPending(a, "A", true)
		assertPending(b, "B", true)
		_, data := call(t, connect(t, b, "dots"), "answer", request.ID, "allow", "--json")
		answer := todayAcceptanceJSON[struct{ ID, Decision string }](t, data)
		if answer.ID != request.ID || answer.Decision != "allow" {
			t.Fatalf("Today returned the wrong answer: %s. Run bashy approve show %s", data, request.ID)
		}
		assertPending(a, "A", false)
		assertPending(b, "B", false)
	})

	before := todayAcceptanceJSON[page](t, a.run("today", "--json"))
	a.run("today", "seen")
	if after := todayAcceptanceJSON[page](t, a.run("today", "--json")); !after.LastSeen.After(before.LastSeen) {
		t.Fatalf("today seen did not advance the mark: %s -> %s. Run bashy today seen", before.LastSeen, after.LastSeen)
	}
}
