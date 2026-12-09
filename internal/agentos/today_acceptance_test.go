package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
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
	"github.com/qiangli/yoke/pkg/social"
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
		runFor          func(*testing.T, ...string) []byte
	}
	newOwner := func(principal, agent string) owner {
		t.Helper()
		home := t.TempDir()
		bashyHome := filepath.Join(home, ".bashy")
		commands := filepath.Join(home, "commands")
		address := principal + "@example.invalid"
		token := hub.AddOwner(address)
		pairing := hub.PairHost(t, token, principal+"-desk")
		record, err := json.Marshal(map[string]any{"cloudbox": map[string]string{
			"portal_url": hub.URL(), "owner_email": address, "token": pairing,
		}})
		if err != nil {
			t.Fatalf("encode fake pairing: %v. Check cloudboxfake.PairHost", err)
		}
		write(filepath.Join(bashyHome, "outpost", "agent.json"), record)
		env := []string{
			"BASHY_FLEET_TOKEN=" + token, social.StorageTestOverride + "=1",
			"BASHY_CLOUDBOX_URL=" + hub.URL(), "HOME=" + home, "USERPROFILE=" + home,
			"BASHY_HOME=" + bashyHome, "BASHY_COMMANDS_DIR=" + commands,
			// Two looks are compared byte for byte: no read may fall back to
			// the cache under test load.
			"BASHY_TODAY_READ_BUDGET=2m",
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
		runFor := func(t *testing.T, args ...string) []byte {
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
		run := func(args ...string) []byte { return runFor(t, args...) }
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
		return owner{home, bashyHome, command, run, runFor}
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
	wantItem := []string{"Acceptance local approval", "Acceptance room message", "1 new todo", "Acceptance feed post", "Fixture CLI"}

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
	if !t.Run("two_owners_room", func(t *testing.T) {
		const (
			aEmail  = "owner-a@example.invalid"
			bEmail  = "owner-b@example.invalid"
			aID     = "p-owner-a"
			bID     = "p-owner-b"
			message = "Acceptance hello from Duet"
			reply   = "Acceptance reply from dots"
		)
		for _, profile := range []struct{ email, id, name string }{
			{aEmail, aID, "Owner A"}, {bEmail, bID, "Owner B"},
		} {
			hub.SeedProfile(profile.email, social.Profile{
				ID: profile.id, Visibility: social.VisibilityPublic,
				Cards: map[string]social.Card{
					"public": {DisplayName: profile.name, Emails: []string{profile.email}},
					"team":   {DisplayName: profile.name},
				},
			})
		}
		a.runFor(t, "contacts", "add", bID)
		invite := todayAcceptanceJSON[struct{ Invitation struct{ ID string } }](t,
			a.runFor(t, "member", "invite", bEmail, "--circle", "team", "--json"))
		if invite.Invitation.ID == "" {
			t.Fatal("the team invitation has no ID. Run bashy invitation list --json")
		}
		b.runFor(t, "member", "accept", invite.Invitation.ID)
		a.runFor(t, "contacts", "sync")

		repo := filepath.Join(a.home, "circle.git")
		git("init", "--bare", "--initial-branch=main", repo)
		a.runFor(t, "profile", "storage", "set", "team", "--address", repo)
		a.runFor(t, "profile", "storage", "verify", "team", "--write", "--json")
		b.runFor(t, "contacts", "sync")

		assertMessage := func(o owner, raw []byte, want string) string {
			t.Helper()
			p := todayAcceptanceJSON[page](t, raw)
			for _, section := range p.Sections {
				if section.ID != "people" {
					continue
				}
				for _, entry := range section.Items {
					if strings.HasPrefix(entry.ID, "chat:") && strings.Contains(entry.Summary, want) {
						return entry.ID
					}
					// today is a summary: with several conversations People is one
					// line (count + link). The message itself is in the linked view.
					if entry.ID == "people:summary" {
						var rooms []struct {
							ID     string
							Events []struct{ Text string }
						}
						data, err := o.command("chat", "read", "--json").Output()
						if err == nil && json.Unmarshal(data, &rooms) == nil {
							for _, room := range rooms {
								for _, e := range room.Events {
									if strings.Contains(e.Text, want) {
										return "chat:" + room.ID
									}
								}
							}
						}
					}
				}
			}
			snapshot, snapshotErr := o.command("chat", "read", "--json").CombinedOutput()
			inbox, inboxErr := o.command("inbox", "--json").CombinedOutput()
			synced, syncErr := o.command("chat", "read").CombinedOutput()
			t.Fatalf("People is missing %q: %s\nchat snapshot (%v): %s\ninbox (%v): %s\nchat read (%v): %s\nRun bashy chat read --json", want, raw, snapshotErr, snapshot, inboxErr, inbox, syncErr, synced)
			return ""
		}
		a.runFor(t, "chat", "send", bID, message)
		bRaw := b.runFor(t, "today", "--json")
		roomID := assertMessage(b, bRaw, message)
		bText, _ := call(t, connect(t, b, "dots"))
		if !strings.Contains(bText, message) && !strings.Contains(bText, "conversations with new posts") {
			t.Fatalf("dots Today text is missing %q: %s. Run bashy today", message, bText)
		}
		b.runFor(t, "chat", "send", aID, reply)
		aRaw := a.runFor(t, "today", "--json")
		if got := assertMessage(a, aRaw, reply); got != roomID {
			t.Fatalf("reply appears in %s, want %s. Run bashy chat read --json", got, roomID)
		}

		aBefore := todayAcceptanceJSON[page](t, aRaw)
		bBefore := todayAcceptanceJSON[page](t, bRaw)
		b.runFor(t, "today", "seen")
		bAfter := todayAcceptanceJSON[page](t, b.runFor(t, "today", "--json"))
		aAfter := todayAcceptanceJSON[page](t, a.runFor(t, "today", "--json"))
		if !bAfter.LastSeen.After(bBefore.LastSeen) || !aAfter.LastSeen.Equal(aBefore.LastSeen) {
			t.Fatalf("Today marks changed incorrectly: A %s → %s, B %s → %s. Run bashy today --json for both owners",
				aBefore.LastSeen, aAfter.LastSeen, bBefore.LastSeen, bAfter.LastSeen)
		}
	}) {
		return
	}

	if !t.Run("feedback_loop", func(t *testing.T) {
		const feedback = "Give my Today the heading My morning"
		b.runFor(t, "agent", "add", "dots", "--tool", "codex", "--model", "gpt5.6-sol")
		id := strings.TrimSpace(string(b.runFor(t, "feedback", "request", feedback,
			"--app", "today", "--source", "today", "--kind", "bug")))
		list := b.runFor(t, "todo", "--app", "today", "list")
		if id == "" || !bytes.Contains(list, []byte(feedback)) {
			t.Fatalf("B's Today feedback %q is missing from the app todo list: %s. Run bashy todo --app today list", id, list)
		}
		for _, name := range []string{"triage", "team-triage"} {
			b.runFor(t, "commands", "add", name, "--set", "exec.0="+bin,
				"--set", "exec.1=--bashsharp", "--set", "exec.2="+filepath.Join(root, "examples", name, name+".bsh"))
		}
		b.runFor(t, "approve", "rules", "init", "today")
		decision := b.runFor(t, "triage", "--from", "feedback:today", "--dry-run")
		if !bytes.Contains(decision, []byte("dry-run: would delegate "+id+" ")) {
			t.Fatalf("triage did not decide Today bug %s: %s. Run bashy approve list --json in B's home", id, decision)
		}
	}) {
		return
	}

	if !t.Run("shopping_order_and_wish", func(t *testing.T) {
		shopBin := filepath.Join(t.TempDir(), "storefront")
		if runtime.GOOS == "windows" {
			shopBin += ".exe"
		}
		buildShop := exec.CommandContext(ctx, goBin, "build", "-o", shopBin, "./cmd/server")
		buildShop.Dir = filepath.Join(root, "examples", "storefront")
		buildShop.Env = append(os.Environ(), "GOWORK=off", "GOMODCACHE="+strings.TrimSpace(modCache), "GOCACHE="+strings.TrimSpace(buildCache))
		if out, err := buildShop.CombinedOutput(); err != nil {
			t.Fatalf("build storefront starter: %v\n%s\nCheck GOWORK=off go -C examples/storefront build ./cmd/server", err, out)
		}
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("allocate loopback port for storefront: %v", err)
		}
		addr := ln.Addr().String()
		_ = ln.Close()
		shopURL := "http://" + addr
		sellerOrders := filepath.Join(b.bashyHome, "apps", "orders")
		shopCmd := exec.CommandContext(ctx, shopBin, "-addr", addr, "-data", t.TempDir(), "-orders", sellerOrders)
		shopCmd.Env = append(b.command().Env, "STOREFRONT_SELLER_AGENT=codex:gpt5.6-sol")
		if err := shopCmd.Start(); err != nil {
			t.Fatalf("start storefront starter: %v", err)
		}
		t.Cleanup(func() {
			_ = shopCmd.Process.Kill()
			_ = shopCmd.Wait()
		})
		ready := false
		for range 60 {
			resp, rerr := http.Get(shopURL + "/agents.txt")
			if rerr == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					ready = true
					break
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		if !ready {
			t.Fatalf("storefront at %s did not become ready. Check examples/storefront/cmd/server", shopURL)
		}

		// 1. Compare offers via the buyer skill-script (and generic apps command).
		compared := todayAcceptanceJSON[struct {
			Schema string
			Offers []struct {
				Shop       string
				ItemID     string `json:"item_id"`
				PriceCents int64  `json:"price_cents"`
			}
		}](t, a.runFor(t, "--bashsharp", filepath.Join(root, "examples", "apps", "buyer.bsh"),
			"compare", "woven basket", "--shop", shopURL, "--allow-private", "--json"))
		if compared.Schema != "dhnt.offers/v1" || len(compared.Offers) != 1 || compared.Offers[0].ItemID != "basket" || compared.Offers[0].PriceCents != 1500 {
			t.Fatalf("unexpected storefront offers: %+v. Run bashy apps compare basket --shop %s --allow-private --json", compared, shopURL)
		}

		// 2. First order attempt raises one budget decision approval (sentence P4).
		type orderAction struct {
			Status     string
			ApprovalID string `json:"approval_id"`
			Order      struct {
				Schema     string
				ID         string
				Status     string
				TotalCents int64 `json:"total_cents"`
			}
		}
		orderArgs := []string{"apps", "order", "--shop", shopURL, "--item", "basket", "--qty", "1",
			"--name", "Owner A", "--contact", "owner-a@example.invalid", "--max-cents", "2000", "--allow-private", "--json"}
		gated := todayAcceptanceJSON[orderAction](t, a.runFor(t, orderArgs...))
		if gated.Status != "gated" || gated.ApprovalID == "" {
			t.Fatalf("expected one budget approval gate, got %+v", gated)
		}
		// Budget decision appears in Needs you on buyer's Today and is answered directly from Today.
		answerCmd := a.command("today", "answer", gated.ApprovalID, "allow", "--json")
		answerCmd.Env = append(answerCmd.Env, "BASHY_AGENT=")
		if out, err := answerCmd.CombinedOutput(); err != nil {
			t.Fatalf("human owner could not answer budget approval from Today: %v\n%s\nRun bashy today --json", err, out)
		}

		// 3. Repeat places the pickup order; open order shows in Work on both buyer's and seller's Today.
		placed := todayAcceptanceJSON[orderAction](t, a.runFor(t, orderArgs...))
		if placed.Status != "ordered" || placed.Order.Schema != "dhnt.order/v1" || placed.Order.ID == "" || placed.Order.TotalCents != 1500 {
			t.Fatalf("expected placed dhnt.order/v1 order, got %+v", placed)
		}
		hasOpenOrder := func(p page) bool {
			for _, s := range p.Sections {
				if s.ID == "work" {
					for _, it := range s.Items {
						if it.ID == "order:open" && it.Title == "1 open order" && strings.Contains(it.Summary, "Storefront ($15.00)") {
							return true
						}
					}
				}
			}
			return false
		}
		if buyerPage := todayAcceptanceJSON[page](t, a.runFor(t, "today", "--json")); !hasOpenOrder(buyerPage) {
			t.Fatalf("buyer Today Work is missing the open order: %+v. Run bashy today --json", buyerPage)
		}
		if sellerPage := todayAcceptanceJSON[page](t, b.runFor(t, "today", "--json")); !hasOpenOrder(sellerPage) {
			t.Fatalf("seller Today Work is missing the received order: %+v. Run bashy today --json", sellerPage)
		}

		// 4. Standing wish matches followed feed post and surfaces in Following on Today.
		a.runFor(t, "apps", "wish", "add", "Acceptance feed", "--json")
		withWish := todayAcceptanceJSON[page](t, a.runFor(t, "today", "--json"))
		foundWish := false
		for _, s := range withWish.Sections {
			if s.ID == "following" {
				for _, it := range s.Items {
					if it.ID == "wish:matches" && it.Title == "1 standing wish match" {
						foundWish = true
					}
				}
			}
		}
		if !foundWish {
			t.Fatalf("buyer Today Following is missing the standing wish match: %+v. Run bashy apps wish match --json", withWish)
		}

		// 5. Pickup closes the order, records seller agent reputation, and removes it from buyer Today.
		closed := todayAcceptanceJSON[orderAction](t, a.runFor(t, "apps", "order", "close", placed.Order.ID, "--outcome", "pass", "--json"))
		if closed.Status != "closed" || closed.Order.Status != "closed" {
			t.Fatalf("close order: %+v", closed)
		}
		if afterClose := todayAcceptanceJSON[page](t, a.runFor(t, "today", "--json")); hasOpenOrder(afterClose) {
			t.Fatalf("closed order remained in Work on buyer Today: %+v", afterClose)
		}
		capOut := a.runFor(t, "capability", "show", "codex:gpt5.6-sol")
		if !bytes.Contains(capOut, []byte("tool-use")) || !bytes.Contains(capOut, []byte("host")) {
			t.Fatalf("seller agent capability matrix did not record host tool-use outcome: %s", capOut)
		}
	}) {
		return
	}

	before := todayAcceptanceJSON[page](t, a.run("today", "--json"))
	a.run("today", "seen")
	if after := todayAcceptanceJSON[page](t, a.run("today", "--json")); !after.LastSeen.After(before.LastSeen) {
		t.Fatalf("today seen did not advance the mark: %s -> %s. Run bashy today seen", before.LastSeen, after.LastSeen)
	}
}
