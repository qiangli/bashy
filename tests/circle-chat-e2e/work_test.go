package circlechat

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	taas "github.com/qiangli/bashy/tests/taas-e2e"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/issue"
	"github.com/qiangli/yoke/pkg/todo"
)

// The existing circle fixture binary doubles as a stand-in CLI vendor and
// app registrar. Only the disposable receiving home has these on PATH.
func init() {
	switch strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") {
	case "outpost":
		if os.Getenv("CIRCLE_WORK_APPS") != "fixture" || len(os.Args) < 3 || os.Args[1] != "apps" {
			return
		}
		switch os.Args[2] {
		case "list":
			fmt.Println(`{"apps":[]}`)
		case "secret":
			fmt.Println("circle-app-fixture")
		case "add", "share", "rm":
		default:
			os.Exit(2)
		}
		os.Exit(0)
	case "circle-worker":
		if strings.Contains(strings.Join(os.Args, " "), "PROBE_OK") {
			fmt.Println("PROBE_OK")
			os.Exit(0)
		}
		fmt.Println("fixture worker ready")
		go func() { time.Sleep(3 * time.Minute); os.Exit(1) }()
		scan := bufio.NewScanner(os.Stdin)
		for scan.Scan() {
			if strings.TrimSpace(scan.Text()) == "/exit" {
				os.Exit(0)
			}
		}
		select {}
	}
}

func (g *gate) remoteWork(t *testing.T) {
	receiver := g.owners["b"]
	repo := filepath.Join(receiver.home, "checkout")
	sprintDir := filepath.Join(receiver.home, "work-sprints")
	bin := filepath.Join(receiver.home, "work-bin")
	for _, dir := range []string{repo, bin, sprintDir} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"circle-worker", "outpost"} {
		if err := os.Link(filepath.Join(g.bin, executable("circle-fixture")), filepath.Join(bin, executable(name))); err != nil {
			t.Fatal(err)
		}
	}
	g.git(t, "init", "--initial-branch=main", repo)
	const uuid = "0d29fdfb-1d74-4129-97bc-5e640229630c"
	raw, _ := json.Marshal(map[string]any{"next_story_id": 3, "stories": []any{
		map[string]any{"id": 1, "uuid": uuid, "column": "doing", "title": "Remote work", "owner": "fixture-manager", "lease": map[string]any{"holder": "fixture-manager", "at": time.Now().UTC()}, "story_roots": []string{repo}},
		map[string]any{"id": 2, "uuid": "54bf683f-f11a-4c94-b976-9700fab7d58b", "column": "doing", "title": "Private board"},
	}})
	if err := os.WriteFile(filepath.Join(sprintDir, "queue.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	store := todo.RepoStore(repo)
	seed := func(title string, id int64) *issue.Issue {
		it, err := todo.AddWith(store, title, "Only fixture data", "p1", nil, "", "", func(it *issue.Issue) {
			it.Kind = "story"
			it.Sprint = id
			if id == 1 {
				it.SprintID = uuid
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		return it
	}
	solo := seed("Solo fixture", 1)
	other := seed("Private board", 2)
	g.git(t, "-C", repo, "add", "docs")
	g.git(t, "-C", repo, "commit", "-m", "fixture")
	commit := strings.TrimSpace(g.git(t, "-C", repo, "rev-parse", "HEAD"))
	upstream := filepath.Join(receiver.home, "origin.git")
	g.git(t, "clone", "--bare", repo, upstream)
	g.git(t, "-C", repo, "remote", "add", "origin", upstream)
	g.git(t, "-C", repo, "fetch", "origin")
	g.git(t, "-C", repo, "branch", "--set-upstream-to=origin/main", "main")
	supervisor := g.prepareSeat(t, matrixSeat{side: "c", name: "claude", binding: "claude:opus5.5"})
	contractor := g.prepareSeat(t, matrixSeat{side: "a", name: "agy", binding: "agy:gemini3.5-flash"})
	admin := g.prepareSeat(t, matrixSeat{side: "b", name: "claude", binding: "claude:opus5.5"})
	worker := matrixSeat{side: "b", name: "fixture-worker", binding: "circle-worker:stand-in", env: []string{"BASHY_PRINCIPAL=dhnt:agent/fixture-worker", "BASHY_AGENT=fixture-worker"}}
	cat := fleet.New(fleet.WithRoot(filepath.Join(receiver.home, "fleet")))
	for _, err := range []error{
		cat.SaveTool(fleet.Tool{Name: "circle-worker", Kind: fleet.ToolKindCLI, CLI: fleet.ToolCLI{Binary: "circle-worker", Launch: fleet.ToolLaunch{Exec: "circle-worker --model {model} {prompt}"}}}),
		cat.SaveModel(fleet.Model{Name: "stand-in", Kind: fleet.ModelKindSubscription, UpstreamID: "stand-in", Band: 3}),
		cat.SaveAgent(fleet.Agent{Name: worker.name, Tool: "circle-worker", Model: "stand-in", Band: 3}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	ln.Close()
	env := []string{"BASHY_SPRINT_DIR=" + sprintDir, "CIRCLE_WORK_APPS=fixture", "BASHY_LLM_PORT=" + port, "PATH=" + strings.Join([]string{bin, g.bin, os.Getenv("PATH")}, string(os.PathListSeparator)), "BASHY_SELF=" + filepath.Join(g.bin, executable("bashy"))}
	ctx, cancel := context.WithCancel(g.ctx)
	defer cancel()
	door := g.command(ctx, "b", false, env, "llm", "serve", "--no-engine", "--port", port)
	door.Dir = repo
	if err := door.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = door.Wait() }()
	for deadline := time.Now().Add(25 * time.Second); ; {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("receiver did not become ready")
		}
		time.Sleep(100 * time.Millisecond)
	}
	endpoint, _ := url.Parse("http://" + addr)
	front := httptest.NewServer(taas.WorkFront(endpoint, map[string]taas.Account{
		receiver.Token: {User: receiver.Email, Relation: "owner"}, g.owners["a"].Token: {User: g.owners["a"].Email, Relation: "member"},
	}, "circle-app-fixture"))
	defer front.Close()
	pair := func(s matrixSeat) matrixSeat {
		cfg := filepath.Join(g.owners[s.side].home, "work-config")
		data, _ := json.Marshal(map[string]any{"attachments": []any{map[string]string{"endpoint": front.URL, "token": g.owners[s.side].Token}}})
		for _, sub := range []string{"outpost", "matrix"} {
			dir := filepath.Join(cfg, sub)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "agent.json"), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		s.env = append(s.env, "BASHY_FLEET_TOKEN=", "BASHY_CLOUDBOX_URL=", "XDG_CONFIG_HOME="+cfg)
		return s
	}
	local := func(actor string, args ...string) string {
		seatEnv := append(env, "BASHY_AGENT="+actor)
		if actor == "fixture-manager" {
			seatEnv = append(seatEnv, "WEAVE_CONDUCTOR=fixture-manager")
		}
		cmd := g.command(g.ctx, "b", false, seatEnv, args...)
		cmd.Dir = repo
		return g.must(t, "local "+args[0], capture(cmd, nil))
	}
	owner := func(args ...string) string { return local("fixture-manager", args...) }
	remote := func(s matrixSeat, name string, args ...string) result {
		return g.asSeat(pair(s), append([]string{"remote", "call", "receiver", "work-" + name}, args...)...)
	}
	call := func(s matrixSeat, name string, args ...string) map[string]any {
		text := g.must(t, name, remote(s, name, args...))
		var reply struct {
			Result map[string]any `json:"result"`
		}
		if err := json.Unmarshal([]byte(text), &reply); err != nil || reply.Result["user"] != g.owners[s.side].Email {
			g.fail(t, "missing verified caller for %s: %s", name, text)
		}
		return reply.Result
	}
	refuse := func(name string, args ...string) {
		r := remote(contractor, name, args...)
		if r.err == nil || strings.Contains(r.detail(), "Private board") || (strings.HasPrefix(name, "worker-") && !strings.Contains(r.detail(), "403")) {
			g.fail(t, "expected a private refusal for %s, got %s", name, r.detail())
		}
	}
	owner("remote", "work", "offer", "worker", "1", "--repo", repo, "--owner")
	owner("remote", "work", "approve", "worker", "1")
	owner("weave", "fleet", "--fleet", worker.name, "--probe")
	start := []string{"--agent", worker.name, "--story", solo.ID, "--request-id", "solo-start"}
	handle, _ := call(supervisor, "worker-start", start...)["worker"].(string)
	if handle == "" || call(supervisor, "worker-start", start...)["worker"] != handle {
		t.Fatal("start replay")
	}
	usage, err := os.ReadFile(filepath.Join(g.owners[supervisor.side].home, "bashy", "remote-usage.jsonl"))
	if err != nil || strings.Count(string(usage), `"tool":"work-worker-start"`) != 1 {
		t.Fatal("expected one caller usage row for the two start replies", err)
	}
	stopped := false
	defer func() {
		if !stopped {
			remote(supervisor, "worker-stop", "--worker", handle)
		}
	}()
	if call(supervisor, "worker-status", "--worker", handle)["state"] != "working" {
		t.Fatal("no worker")
	}
	call(supervisor, "worker-output", "--worker", handle)
	refuse("worker-steer", "--worker", handle, "--text", "continue")
	refuse("worker-start", start...)
	steer := call(supervisor, "worker-steer", "--worker", handle, "--text", "check the fixture")
	if steer["delivery"] != "held" && steer["delivery"] != "delivered" {
		t.Fatal("steer", steer)
	}
	g.cli(t, "b", "profile", "storage", "set", "owner", "--address", g.ownerAddress)
	g.sync(t, "b", "c")
	board := g.roomFromOpen(t, g.cli(t, "b", "meet", "open", "--board", "--shared", "--circle", "owner", "--participant", worker.name, "--participant", supervisor.address(), "--topic", "Solo work"))
	post := func(s matrixSeat, id, text string) {
		g.must(t, "post to work board", g.asSeat(s, "meet", "tell", id, "--as", s.name, text))
	}
	post(worker, board, "Use the fixture revision?")
	g.expectText(t, "question", g.boardHistory(t, "c", board), "Use the fixture revision?", 1)
	post(supervisor, board, "Yes, submit it")
	g.expectText(t, "answer", g.boardHistory(t, "b", board), "Yes, submit it", 1)
	local(worker.name, "sprint", "submit", "1", solo.ID, "--repo", repo, "--as", worker.name, "--commit", commit, "-m", "fixture checks")
	accept := func(id string) {
		owner("sprint", "accept", "1", id, "--repo", repo, "-m", "verified fixture", "--no-rating")
	}
	if call(supervisor, "worker-stop", "--worker", handle)["state"] != "stopped" {
		t.Fatal("not stopped")
	}
	stopped = true
	accept(solo.ID)

	owner("remote", "work", "offer", "sprint", "1", "--repo", repo, "--email", g.owners["a"].Email)
	mounted := pair(contractor)
	g.must(t, "mount contractor tool", g.asSeat(mounted, "remote", "add", "receiver", "work-sprint-see", "--json"))
	tools := g.must(t, "list mounted tool", g.asSeat(mounted, "mcp", "tools", "--json"))
	if !strings.Contains(tools, "work-sprint-see") {
		t.Fatal("missing MCP tool")
	}
	seen := call(contractor, "sprint-see")
	if strings.Contains(fmt.Sprint(seen), "Private board") {
		t.Fatal("other board visible")
	}
	room := g.openBoard(t, contractor.name, admin.address())
	post(contractor, room, "Ready for review?")
	g.expectText(t, "admin observes", g.boardHistory(t, "b", room), "Ready for review?", 1)
	filed := call(contractor, "sprint-file", "--title", "Fixture patch", "--body", "--as owner")
	id := filed["story"].(map[string]any)["id"].(string)
	call(contractor, "sprint-claim", "--story", id)
	submit := func(message string) {
		call(contractor, "sprint-submit", "--story", id, "--commit", commit, "--message", message)
	}
	verdict := func(want string) {
		report := call(contractor, "sprint-verdict", "--story", id)
		it, err := store.Resolve(id)
		if err != nil || it.Status != want || report["verdict"] != want || it.SubmittedBy != filed["actor"] {
			t.Fatal("mismatched actor or state", want, err)
		}
	}
	submit("first")
	verdict("submitted")
	owner("sprint", "reject", "1", id, "--repo", repo, "-m", "repeat the check")
	if call(contractor, "sprint-verdict", "--story", id)["verdict"] != "doing" {
		t.Fatal("missing return")
	}
	submit("rechecked")
	accept(id)
	verdict("done")
	refuse("sprint-verdict", "--story", other.ID)
	refuse("sprint-accept", "--story", id)
	owner("remote", "work", "stop", "sprint", "1")
	owner("remote", "work", "stop", "worker", "1")
	for _, name := range []string{"sprint-see", "sprint-file", "sprint-claim", "sprint-submit", "sprint-verdict", "worker-start", "worker-status", "worker-output", "worker-steer", "worker-stop"} {
		if remote(supervisor, name, "--definition").err == nil || remote(contractor, name, "--definition").err == nil {
			t.Fatal("definition survived revocation", name)
		}
	}
	if g.asSeat(mounted, "work-sprint-see").err == nil {
		t.Fatal("mount survived revocation")
	}
}
