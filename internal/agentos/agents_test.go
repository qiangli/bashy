package agentos

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/room"
	"github.com/qiangli/yoke/pkg/weave"
)

func TestAgentRosterEmptyIncludesCatalogFooter(t *testing.T) {
	useAgentsHome(t, t.TempDir())
	var out bytes.Buffer
	if err := renderAgentRoster(&out, false); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.Contains(got, "LIVE 0") {
		t.Fatalf("empty roster did not report zero live assignments: %q", got)
	}
	if !strings.HasSuffix(got, "Track: bashy watch -n 2 bashy agent | JSON: bashy agent --json | Catalog: bashy agent list\n") {
		t.Fatalf("missing exact footer: %q", got)
	}
	if strings.Contains(got, "working task") {
		t.Fatalf("empty roster contained work: %q", got)
	}
}

func TestAgentRosterFiltersToWorkingAssignments(t *testing.T) {
	home := t.TempDir()
	useAgentsHome(t, home)
	writeAgentsQueue(t, home, "demo-a1", agentsQueue{Root: "/work/demo", Items: []agentsQueueItem{
		{ID: 1, Title: "working task", State: "working", Tool: "codex", Owner: "codex-worker", WrapperPID: os.Getpid(), StartedAt: time.Now().Add(-2 * time.Minute)},
		{ID: 2, Title: "paused task", State: "paused", Tool: "claude", Owner: "claude-worker"},
		{ID: 3, Title: "done task", State: "done", Tool: "agy", Owner: "agy-worker"},
	}, Stories: []agentsQueueStory{{ID: 9, Runs: []agentsSprintRun{{Repo: "demo", ID: 1}}}}})
	var out bytes.Buffer
	if err := renderAgentRoster(&out, false); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"codex-worker", "demo", "#1", "#9", "working", "working task"} {
		if !strings.Contains(got, want) {
			t.Errorf("roster missing %q:\n%s", want, got)
		}
	}
	for _, absent := range []string{"paused task", "done task"} {
		if strings.Contains(got, absent) {
			t.Errorf("roster included inactive %q:\n%s", absent, got)
		}
	}
}

func TestAgentRosterJSON(t *testing.T) {
	home := t.TempDir()
	useAgentsHome(t, home)
	writeAgentsQueue(t, home, "demo-a1", agentsQueue{Root: "/work/demo", Items: []agentsQueueItem{{ID: 7, Title: "ship", State: "working", Tool: "codex", WrapperPID: os.Getpid()}}})
	var out bytes.Buffer
	if err := renderAgentRoster(&out, true); err != nil {
		t.Fatal(err)
	}
	var got agentsRoster
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != agentsRosterSchema || got.Summary.Live != 1 || len(got.Assignments) != 1 || got.Assignments[0].Run != 7 {
		t.Fatalf("unexpected JSON: %#v", got)
	}
	if strings.Contains(out.String(), "To list all registered") {
		t.Fatal("JSON included plain footer")
	}
}

func TestAgentRosterIncludesStandaloneRoomAssignments(t *testing.T) {
	home, sprintDir, roomDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_SPRINT_DIR", sprintDir)
	t.Setenv("BASHY_ROOM_DIR", roomDir)
	useAgentsHome(t, home)
	joined := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	cards := []room.Card{
		{
			ID: "Beatrix-invoke", Principal: "conductor", Tool: "claude", Model: "opus4.8",
			Binding: "claude:opus4.8", Nick: "Beatrix", Band: 4, Mode: "oneshot",
			Role: "reviewer", Task: "review assignment visibility", PID: os.Getpid(), Cwd: filepath.Join(t.TempDir(), "bashy"), Joined: joined.Format(time.RFC3339),
		},
		{
			ID: "codex-gpt-5-5", Principal: "operator", Tool: "codex", Model: "gpt-5.5",
			Binding: "codex:gpt-5.5", Mode: "interactive", PID: os.Getpid(), Cwd: filepath.Join(t.TempDir(), "coreutils"),
		},
	}
	for _, card := range cards {
		if err := room.Join(card); err != nil {
			t.Fatal(err)
		}
		card := card
		t.Cleanup(func() { room.Leave(card.ID) })
	}

	assignments, err := reconciledAgentRoster()
	if err != nil {
		t.Fatal(err)
	}
	if len(assignments) != 2 {
		t.Fatalf("assignments = %#v, want both named and ad-hoc room work", assignments)
	}
	byBinding := make(map[string]agentAssignment)
	for _, assignment := range assignments {
		byBinding[assignment.Binding] = assignment
	}
	named := byBinding["claude:opus4.8"]
	if named.Agent != "Beatrix" || named.Mode != "oneshot" || named.InvocationRole != "reviewer" || named.Source != "room" || named.Title != "review assignment visibility" {
		t.Fatalf("named invocation = %#v", named)
	}
	if named.Owner != "conductor" || named.PID != os.Getpid() || named.Repo != "bashy" || !named.LastProgress.IsZero() || named.Output != outputNotProducing {
		t.Fatalf("named invocation evidence = %#v", named)
	}
	adhoc := byBinding["codex:gpt-5.5"]
	if adhoc.Agent != "codex:gpt-5.5" || adhoc.Mode != "interactive" || adhoc.Source != "room" || adhoc.Repo != "coreutils" {
		t.Fatalf("ad-hoc invocation = %#v", adhoc)
	}
	if !strings.Contains(adhoc.Title, "unlabeled live interactive") {
		t.Fatalf("ad-hoc work label = %q", adhoc.Title)
	}

	var out bytes.Buffer
	if err := renderAgentRoster(&out, false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Beatrix", "review assignment visibility", "oneshot", "reviewer", "claude:opus4.8", "room"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("human roster missing %q:\n%s", want, out.String())
		}
	}
}

func TestAgentRosterTreatsRawShellPresenceAsIdleNotAssignedWork(t *testing.T) {
	home := t.TempDir()
	useAgentsHome(t, home)
	id := fmt.Sprintf("shell:codex:%d", os.Getpid())
	if err := room.Join(room.Card{ID: id, Tool: "codex", Binding: "codex", Mode: shellSessionMode, PID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { room.Leave(id) })

	var live bytes.Buffer
	if err := renderAgentRoster(&live, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(live.String(), "LIVE 0") || strings.Contains(live.String(), "unlabeled live shell") {
		t.Fatalf("raw shell presence was reported as assigned work: %s", live.String())
	}

	var all bytes.Buffer
	if err := renderAgentRosterView(&all, false, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(all.String(), "raw shell presence has no published assignment") {
		t.Fatalf("--all did not retain auditable shell presence: %s", all.String())
	}
}

func TestAgentsTrackPublishesHeartbeatsExpiresAndStopsExternalWork(t *testing.T) {
	home := t.TempDir()
	useAgentsHome(t, home)
	run := func(args ...string) string {
		t.Helper()
		cmd := newAgentsRosterCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("agents %v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}

	start := run("track", "start", "pair-stage", "--agent", "Parfit", "--binding", "codex:gpt-5.6-sol",
		"--role", "worker", "--task", "repair durable DO launcher", "--owner-pid", fmt.Sprint(os.Getpid()), "--ttl", "1h")
	if !strings.Contains(start, "TRACKING pair-stage") {
		t.Fatalf("start output = %q", start)
	}
	assignments, err := reconciledAgentRoster()
	if err != nil {
		t.Fatal(err)
	}
	if len(assignments) != 1 || assignments[0].Agent != "Parfit" || assignments[0].Source != externalAssignmentMode || assignments[0].Health != "healthy" {
		t.Fatalf("tracked assignment = %#v", assignments)
	}
	// The assignment start is the persisted room Joined timestamp, which a
	// heartbeat must never rewrite. The rendered Age is elapsed wall time and
	// legitimately ticks forward between two reads (0s -> 1s; coarser on
	// Windows), so comparing it is a flaky identity probe. Compare the stable
	// underlying start value instead.
	startCard, ok, err := room.Find("external-pair-stage")
	if err != nil || !ok || startCard.Joined == "" {
		t.Fatalf("find tracked card after start: ok=%v err=%v joined=%q", ok, err, startCard.Joined)
	}

	heartbeat := run("track", "heartbeat", "pair-stage", "--owner-pid", fmt.Sprint(os.Getpid()), "--ttl", "2h")
	if !strings.Contains(heartbeat, "HEARTBEAT pair-stage") {
		t.Fatalf("heartbeat output = %q", heartbeat)
	}
	assignments, err = reconciledAgentRoster()
	if err != nil || len(assignments) != 1 || assignments[0].Agent != "Parfit" {
		t.Fatalf("heartbeat changed assignment identity: %#v err=%v", assignments, err)
	}
	beatCard, ok, err := room.Find("external-pair-stage")
	if err != nil || !ok {
		t.Fatalf("find tracked card after heartbeat: ok=%v err=%v", ok, err)
	}
	if beatCard.Joined != startCard.Joined {
		t.Fatalf("heartbeat rewrote assignment start: joined %q -> %q", startCard.Joined, beatCard.Joined)
	}

	card, ok, err := room.Find("external-pair-stage")
	if err != nil || !ok {
		t.Fatalf("find tracked card: ok=%v err=%v", ok, err)
	}
	card.LeaseUntil = time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
	if err := room.Join(card); err != nil {
		t.Fatal(err)
	}
	assignments, err = reconciledAgentRoster()
	if err != nil || len(assignments) != 1 || assignments[0].Health != "stale" {
		t.Fatalf("expired tracked assignment = %#v err=%v", assignments, err)
	}

	stop := run("track", "stop", "pair-stage", "--owner-pid", fmt.Sprint(os.Getpid()))
	if !strings.Contains(stop, "STOPPED pair-stage") {
		t.Fatalf("stop output = %q", stop)
	}
	if _, ok, _ := room.Find("external-pair-stage"); ok {
		t.Fatal("stopped tracked assignment remains in room")
	}
}

func TestAgentRosterDoesNotDuplicateWeaveRoomCard(t *testing.T) {
	home, sprintDir, roomDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_SPRINT_DIR", sprintDir)
	t.Setenv("BASHY_ROOM_DIR", roomDir)
	useAgentsHome(t, home)
	writeJSONFile(t, filepath.Join(home, "weave", "demo-a1", "queue.json"), agentsQueue{Root: "/work/demo", Items: []agentsQueueItem{{
		ID: 91, Title: "visible once", State: "working", Owner: "Beatrix", WrapperPID: os.Getpid(), StartedAt: time.Now(),
	}}})
	cardID := fmt.Sprintf("weave-91-%d", os.Getpid())
	if err := room.Join(room.Card{
		ID: cardID, Principal: "conductor", Tool: "claude", Model: "opus4.8", Binding: "claude:opus4.8",
		Nick: "Beatrix", Mode: "weave", Task: "#91 visible once", PID: os.Getpid(), Cwd: "/work/demo",
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { room.Leave(cardID) })

	assignments, err := reconciledAgentRoster()
	if err != nil {
		t.Fatal(err)
	}
	if len(assignments) != 1 {
		t.Fatalf("assignments = %#v, want one reconciled weave assignment", assignments)
	}
	got := assignments[0]
	if got.Run != 91 || got.Source != "weave" || got.Mode != "weave" || got.Binding != "claude:opus4.8" || got.PID != os.Getpid() {
		t.Fatalf("reconciled weave assignment = %#v", got)
	}
}

func TestRoomRepoUsesRepositoryRootFromNestedCwd(t *testing.T) {
	root := filepath.Join(t.TempDir(), "visible-repo")
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "internal", "agentos")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := roomRepo(nested); got != "visible-repo" {
		t.Fatalf("roomRepo(%q) = %q, want repository root label", nested, got)
	}
}

func TestAgentsListStillUsesRegisteredCatalog(t *testing.T) {
	useAgentsHome(t, t.TempDir())
	cmd := newAgentsRosterCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"list", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "[") {
		t.Fatalf("agents list no longer emitted catalog JSON: %q", out.String())
	}
}

func TestAgentsRootAndCatalogExplainAllAccordingToTheirViews(t *testing.T) {
	cmd := newAgentsRosterCmd()
	var rootHelp bytes.Buffer
	cmd.SetOut(&rootHelp)
	cmd.SetArgs([]string{"--help"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rootHelp.String(), "include stale, orphaned, and idle presence records") {
		t.Fatalf("agents root gives the wrong --all meaning:\n%s", rootHelp.String())
	}

	cmd = newAgentsRosterCmd()
	var listHelp bytes.Buffer
	cmd.SetOut(&listHelp)
	cmd.SetArgs([]string{"list", "--help"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(listHelp.String(), "--all shows every ring") ||
		strings.Contains(listHelp.String(), "include stale, orphaned, and idle presence records") {
		t.Fatalf("agents list gives the wrong --all meaning:\n%s", listHelp.String())
	}
}

func TestAgentsAllAppliesToAssignmentView(t *testing.T) {
	home, sprintDir, roomDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_SPRINT_DIR", sprintDir)
	t.Setenv("BASHY_ROOM_DIR", roomDir)
	useAgentsHome(t, home)
	writeJSONFile(t, filepath.Join(sprintDir, "queue.json"), agentsSprintBoard{Stories: []agentsSprint{{
		ID: 9, Title: "stale", Column: "doing",
		Lease: &agentsSprintLease{Holder: "stale-conductor", At: time.Now().Add(-time.Hour)},
	}}})
	cmd := newAgentsRosterCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--all", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "stale-conductor") {
		t.Fatalf("agents --all did not expose stale assignment: %q", out.String())
	}
}

func TestAgentRosterReconcilesConductorWorkerAndReplacement(t *testing.T) {
	home, sprintDir, roomDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_SPRINT_DIR", sprintDir)
	t.Setenv("BASHY_ROOM_DIR", roomDir)
	useAgentsHome(t, home)
	now := time.Now().UTC()
	cutoff := now.Add(time.Hour)
	board := agentsSprintBoard{Stories: []agentsSprint{{
		ID: 49, Title: "POSIX utilities", Column: "doing",
		Lease: &agentsSprintLease{Holder: "replacement-conductor", At: now.Add(-time.Minute)},
		Runs:  []agentsSprintRun{{Repo: "posix", ID: 7}},
		Boxes: []agentsSprintBox{{StartedAt: now.Add(-10 * time.Minute), Cutoff: cutoff}},
	}}}
	writeJSONFile(t, filepath.Join(sprintDir, "queue.json"), board)
	q := agentsQueue{Root: "/campaign/posix", Items: []agentsQueueItem{{
		ID: 7, Title: "xargs", State: "working", Owner: "replacement-worker",
		Points: 3, WrapperPID: os.Getpid(), StartedAt: now.Add(-2 * time.Minute),
		LaunchSpec: &agentsLaunchSpec{Agent: "replacement-worker", MaxRuntime: 10 * time.Minute},
		Comments:   []agentsComment{{At: now.Add(-30 * time.Second), Kind: "progress"}},
	}}}
	if err := os.MkdirAll(filepath.Join(home, "weave", "posix"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeJSONFile(t, filepath.Join(home, "weave", "posix", "queue.json"), q)
	if err := room.Join(room.Card{ID: fmt.Sprintf("weave-7-%d", os.Getpid()), Tool: "codex", Binding: "codex:model", Mode: "weave", PID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { room.Leave(fmt.Sprintf("weave-7-%d", os.Getpid())) })

	assignments, err := reconciledAgentRoster()
	if err != nil {
		t.Fatal(err)
	}
	if len(assignments) != 2 {
		t.Fatalf("assignments = %#v, want conductor and worker", assignments)
	}
	if assignments[0].Role != "conductor" || assignments[0].Agent != "replacement-conductor" || assignments[0].Sprint != 49 {
		t.Fatalf("conductor assignment = %#v", assignments[0])
	}
	worker := assignments[1]
	if worker.Role != "worker" || worker.Agent != "replacement-worker" || worker.Owner != "replacement-worker" || worker.Run != 7 || worker.Sprint != 49 {
		t.Fatalf("worker assignment = %#v", worker)
	}
	if worker.Points != 3 || !worker.Deadline.Equal(now.Add(8*time.Minute)) || worker.Health != "healthy" {
		t.Fatalf("worker evidence = %#v", worker)
	}
	var jsonOut, humanOut bytes.Buffer
	if err := renderAgentRoster(&jsonOut, true); err != nil {
		t.Fatal(err)
	}
	var envelope agentsRoster
	if err := json.Unmarshal(jsonOut.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if err := renderAgentRoster(&humanOut, false); err != nil {
		t.Fatal(err)
	}
	for _, assignment := range envelope.Assignments {
		if !strings.Contains(humanOut.String(), assignment.Agent) || !strings.Contains(humanOut.String(), assignment.Health) {
			t.Fatalf("human roster disagrees with JSON assignment %#v:\n%s", assignment, humanOut.String())
		}
	}
}

func TestAgentRosterDerivesStaleAndBlockerAndDoesNotCrossPID(t *testing.T) {
	home, sprintDir, roomDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_SPRINT_DIR", sprintDir)
	t.Setenv("BASHY_ROOM_DIR", roomDir)
	useAgentsHome(t, home)
	queueDir := filepath.Join(home, "weave", "one")
	if err := os.MkdirAll(queueDir, 0o755); err != nil {
		t.Fatal(err)
	}
	q := agentsQueue{Root: "/campaign/one", Items: []agentsQueueItem{
		{ID: 7, Title: "stale", State: "working", Owner: "old", WrapperPID: 999999, Comments: []agentsComment{{Kind: "system"}, {Kind: "progress", At: time.Now().Add(-time.Minute)}}},
		{ID: 7, Title: "blocked", State: "working", Owner: "new", WrapperPID: os.Getpid(), Comments: []agentsComment{{Kind: "blocker", At: time.Now()}}},
		{ID: 8, Title: "allocated", State: "allocated", Owner: "launching"},
	}}
	writeJSONFile(t, filepath.Join(queueDir, "queue.json"), q)
	cardID := fmt.Sprintf("weave-7-%d", os.Getpid())
	if err := room.Join(room.Card{ID: cardID, Tool: "codex", Binding: "codex:model", Mode: "weave", PID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { room.Leave(cardID) })
	assignments, err := reconciledAgentRoster()
	if err != nil {
		t.Fatal(err)
	}
	byTitle := make(map[string]agentAssignment)
	for _, assignment := range assignments {
		byTitle[assignment.Title] = assignment
	}
	if byTitle["stale"].Health != "stale" || !strings.Contains(byTitle["stale"].HealthReason, "not alive") {
		t.Fatalf("stale projection = %#v", byTitle["stale"])
	}
	if byTitle["blocked"].Health != "blocked" {
		t.Fatalf("blocker projection = %#v", byTitle["blocked"])
	}
	if byTitle["allocated"].Health != "orphaned" {
		t.Fatalf("zero-PID allocated item = %#v, want orphaned", byTitle["allocated"])
	}
}

func TestAgentRosterDefaultHidesStaleAndAllShowsIt(t *testing.T) {
	home, sprintDir, roomDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_SPRINT_DIR", sprintDir)
	t.Setenv("BASHY_ROOM_DIR", roomDir)
	useAgentsHome(t, home)
	writeJSONFile(t, filepath.Join(sprintDir, "queue.json"), agentsSprintBoard{Stories: []agentsSprint{{
		ID: 54, Title: "expired conductor", Column: "doing",
		Lease: &agentsSprintLease{Holder: "old-conductor", At: time.Now().Add(-time.Hour)},
	}}})
	queueDir := filepath.Join(home, "weave", "demo-a1")
	if err := os.MkdirAll(queueDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeJSONFile(t, filepath.Join(queueDir, "queue.json"), agentsQueue{Root: "/work/demo", Items: []agentsQueueItem{{
		ID: 8, Title: "orphan allocation", State: "allocated", Owner: "lost-worker",
	}}})

	var live bytes.Buffer
	if err := renderAgentRoster(&live, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(live.String(), "LIVE 0") || !strings.Contains(live.String(), "STALE 1") || !strings.Contains(live.String(), "ORPHANED 1") {
		t.Fatalf("default summary = %q", live.String())
	}
	for _, hidden := range []string{"old-conductor", "lost-worker"} {
		if strings.Contains(live.String(), hidden) {
			t.Fatalf("default roster exposed stale assignment %q: %s", hidden, live.String())
		}
	}

	var all bytes.Buffer
	if err := renderAgentRosterView(&all, false, true); err != nil {
		t.Fatal(err)
	}
	for _, visible := range []string{"old-conductor", "lost-worker"} {
		if !strings.Contains(all.String(), visible) {
			t.Fatalf("--all roster omitted %q: %s", visible, all.String())
		}
	}
}

func TestAgentRosterExcludesInactiveSprintLeasesAndOmitsZeroTimes(t *testing.T) {
	home, sprintDir, roomDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_SPRINT_DIR", sprintDir)
	t.Setenv("BASHY_ROOM_DIR", roomDir)
	useAgentsHome(t, home)
	now := time.Now().UTC().Add(-time.Hour)
	writeJSONFile(t, filepath.Join(sprintDir, "queue.json"), agentsSprintBoard{Stories: []agentsSprint{
		{ID: 4, Title: "finished", Column: "done", Lease: &agentsSprintLease{Holder: "old", At: now}},
		{ID: 15, Title: "queued", Column: "backlog", Lease: &agentsSprintLease{Holder: "queued", At: now}},
		{ID: 38, Title: "active but stale", Column: "doing", Lease: &agentsSprintLease{Holder: "stale-conductor", At: now}},
	}})
	assignments, err := reconciledAgentRoster()
	if err != nil {
		t.Fatal(err)
	}
	if len(assignments) != 1 || assignments[0].Sprint != 38 || assignments[0].Health != "stale" {
		t.Fatalf("lifecycle projection = %#v", assignments)
	}

	var out bytes.Buffer
	if err := renderAgentRosterView(&out, true, true); err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Assignments []map[string]any `json:"assignments"`
	}
	if err := json.Unmarshal(out.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw.Assignments) != 1 {
		t.Fatalf("JSON assignments = %#v", raw.Assignments)
	}
	if _, ok := raw.Assignments[0]["deadline"]; ok {
		t.Fatalf("zero deadline was serialized: %s", out.String())
	}
	zero, err := json.Marshal(agentAssignment{Agent: "zero", Role: "worker", State: "allocated", Health: "unknown"})
	if err != nil {
		t.Fatal(err)
	}
	for _, absent := range []string{"deadline", "last_progress"} {
		if strings.Contains(string(zero), `"`+absent+`"`) {
			t.Fatalf("zero %s was serialized: %s", absent, zero)
		}
	}
}

func writeJSONFile(t *testing.T, path string, value any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func useAgentsHome(t *testing.T, home string) {
	t.Helper()
	t.Setenv("BASHY_ROOM_DIR", filepath.Join(home, "room"))
	// The roster reads $BASHY_HOME/weave when BASHY_HOME is set (TestMain sets
	// it to the isolated test home). A test that already set BASHY_HOME to this
	// fixture home keeps it; otherwise point it at <home>/.bashy, where
	// writeAgentsQueue writes.
	if os.Getenv("BASHY_HOME") != home {
		t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	}
	// The fleet catalog must not read the host's own store or shared rings.
	t.Setenv("BASHY_FLEET_DIR", filepath.Join(home, "fleet"))
	for _, k := range []string{"BASHY_TOOLS_PATH", "BASHY_MODELS_PATH", "BASHY_AGENTS_PATH"} {
		t.Setenv(k, "")
	}
	old := agentsHomeDir
	agentsHomeDir = func() (string, error) { return home, nil }
	t.Cleanup(func() { agentsHomeDir = old })
}

func writeAgentsQueue(t *testing.T, home, name string, q agentsQueue) {
	t.Helper()
	dir := filepath.Join(home, ".bashy", "weave", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "queue.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// A conductor lease is a HEARTBEAT, so the roster's only evidence that anyone
// is conducting is a timestamp. That makes the arithmetic on that timestamp
// load-bearing: a lease the roster cannot age is reported "healthy" forever,
// and a sprint nobody is conducting keeps a live conductor row on the board.
//
// The canonical rule is role.Seat.Live, which answers with THREE states —
// live, lapsed, and unknown. Unknown is the one a bare `now.Sub(at) > ttl`
// subtraction cannot express, and it is not hypothetical: a heartbeat written
// by a host whose clock ran ahead is a negative age, which is never greater
// than the TTL and therefore reads as fresh on every future call.
func TestAgentRosterSprintLeaseLivenessMatchesCanonicalSeatRule(t *testing.T) {
	now := time.Now().UTC()
	cases := []struct {
		name   string
		at     time.Time
		health string
	}{
		{"fresh heartbeat is live", now.Add(-time.Minute), "healthy"},
		{"heartbeat past the ttl has lapsed", now.Add(-31 * time.Minute), "stale"},
		{"missing heartbeat proves nothing", time.Time{}, "orphaned"},
		// The regression: beyond clock skew, a future heartbeat is unproved,
		// not fresh. Reported healthy, this row never ages out of the roster.
		{"heartbeat from the future is unproved", now.Add(time.Hour), "orphaned"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home, sprintDir, roomDir := t.TempDir(), t.TempDir(), t.TempDir()
			t.Setenv("BASHY_HOME", home)
			t.Setenv("BASHY_SPRINT_DIR", sprintDir)
			t.Setenv("BASHY_ROOM_DIR", roomDir)
			useAgentsHome(t, home)
			writeJSONFile(t, filepath.Join(sprintDir, "queue.json"), agentsSprintBoard{Stories: []agentsSprint{{
				ID: 99, Title: "conductor liveness", Column: "doing",
				Lease: &agentsSprintLease{Holder: "codex", At: tc.at},
			}}})
			assignments, err := reconciledAgentRoster()
			if err != nil {
				t.Fatal(err)
			}
			if len(assignments) != 1 {
				t.Fatalf("roster = %#v, want exactly one conductor row", assignments)
			}
			if got := assignments[0].Health; got != tc.health {
				t.Fatalf("lease at %v: health = %q, want %q (reason %q)",
					tc.at, got, tc.health, assignments[0].HealthReason)
			}
		})
	}
}

// The boundary and the skew tolerance need a controlled clock, which the
// roster cannot give (it reads time.Now itself). Grade the lease directly so
// the exact instants are asserted rather than approached.
func TestSprintConductorHealthGradesTheLeaseInstant(t *testing.T) {
	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		at     time.Time
		health string
	}{
		{"just inside the ttl", now.Add(-weave.SprintLeaseTTL + time.Second), "healthy"},
		// role.Seat.Live lapses at >= TTL, so the boundary itself is stale.
		{"exactly at the ttl", now.Add(-weave.SprintLeaseTTL), "stale"},
		// A heartbeat a moment ahead is ordinary clock and filesystem drift
		// between two machines, not a corrupt record.
		{"within clock skew ahead", now.Add(time.Second), "healthy"},
		{"materially ahead", now.Add(time.Minute), "orphaned"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			health, reason := sprintConductorHealth(agentsSprintLease{Holder: "codex", At: tc.at}, time.Time{}, now)
			if health != tc.health {
				t.Fatalf("lease at %v: health = %q, want %q (reason %q)", tc.at, health, tc.health, reason)
			}
			if reason == "" {
				t.Fatal("every grade must say why; a bare verdict is not reviewable")
			}
		})
	}
}

// TestSprintConductorHealthCatchesTheDeadAttachedWatch is the regression for
// the ghost row: `bashy agent` reported one healthy conductor while nothing
// was running anywhere on the host.
//
// The lease heartbeat alone cannot catch this. An attached watch beats every
// TTL/3, so at the instant it dies its last beat is only minutes old and the
// arithmetic — correctly — says "current". Everything the roster knew was
// consistent with a live conductor; the conductor was gone. What was missing
// was not a better sum but a fact: WHICH process wrote that beat.
func TestSprintConductorHealthCatchesTheDeadAttachedWatch(t *testing.T) {
	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	// One second old. No timestamp rule will ever reject this.
	fresh := now.Add(-time.Second)

	// PID 0 is never a live process and is what every non-attached refresher
	// leaves behind, so a dead pid must be spelled out rather than borrowed.
	dead := deadPIDForTest(t)

	t.Run("fresh beat from a dead watch is not evidence", func(t *testing.T) {
		health, reason := sprintConductorHealth(
			agentsSprintLease{Holder: "codex", At: fresh, AttachedPID: dead}, time.Time{}, now)
		if health != "stale" {
			t.Fatalf("health = %q, want %q (reason %q)", health, "stale", reason)
		}
		if !strings.Contains(reason, strconv.Itoa(dead)) {
			t.Fatalf("reason = %q, want it to name the dead pid %d so the row is actionable", reason, dead)
		}
	})

	t.Run("fresh beat from a live watch still passes", func(t *testing.T) {
		health, _ := sprintConductorHealth(
			agentsSprintLease{Holder: "codex", At: fresh, AttachedPID: os.Getpid()}, time.Time{}, now)
		if health != "healthy" {
			t.Fatalf("health = %q, want healthy: a watch that IS running holds its seat", health)
		}
	})

	t.Run("no attached process leaves the heartbeat rule alone", func(t *testing.T) {
		// The ephemeral conductor: no process claims the seat, so the beat is
		// the only evidence there is and it must still be believed.
		health, _ := sprintConductorHealth(agentsSprintLease{Holder: "codex", At: fresh}, time.Time{}, now)
		if health != "healthy" {
			t.Fatalf("health = %q, want healthy: an LLM conductor holds no process", health)
		}
	})

	t.Run("a dead watch cannot resurrect an expired lease", func(t *testing.T) {
		health, _ := sprintConductorHealth(
			agentsSprintLease{Holder: "codex", At: now.Add(-2 * weave.SprintLeaseTTL), AttachedPID: dead}, time.Time{}, now)
		if health != "stale" {
			t.Fatalf("health = %q, want stale", health)
		}
	})
}

// deadPIDForTest returns a pid that has certainly exited: a child is started
// and reaped, so the number was real and is now free. Picking a large integer
// and hoping instead is how this kind of test flakes on a busy host.
func deadPIDForTest(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("sh", "-c", "exit 0")
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start a helper process to retire: %v", err)
	}
	pid := cmd.Process.Pid
	if err := cmd.Wait(); err != nil {
		t.Fatalf("helper process: %v", err)
	}
	if room.PidAlive(pid) {
		t.Skipf("pid %d was recycled before the assertion could use it", pid)
	}
	return pid
}

// TestSprintConductorHealthReportsAnOverrunCycle is the regression for the
// half of the ghost that no process check can catch.
//
// The lease is refreshed by ATTENTION — the holder reading its mail — so
// anything that reads that mailbox on a timer renews a full TTL. Measured on
// a real host: a sprint whose two-hour cycle had ended fourteen hours earlier
// and whose conductor had not checkpointed in eleven, reported "healthy"
// because a short-lived process read the mailbox every half hour. The roster
// was already printing the cutoff in the DEADLINE column while grading the row
// without it.
func TestSprintConductorHealthReportsAnOverrunCycle(t *testing.T) {
	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	fresh := agentsSprintLease{Holder: "codex", At: now.Add(-time.Minute)}

	t.Run("past the cutoff is not healthy", func(t *testing.T) {
		health, reason := sprintConductorHealth(fresh, now.Add(-14*time.Hour), now)
		if health != "overrun" {
			t.Fatalf("health = %q, want %q (reason %q)", health, "overrun", reason)
		}
		if !strings.Contains(reason, "14h0m0s") {
			t.Fatalf("reason = %q, want it to say how far past the cutoff the row is", reason)
		}
	})

	t.Run("an overrun row stays on the board", func(t *testing.T) {
		// Hiding it would be the opposite failure: a conductor legitimately
		// running long is exactly the row the operator needs to see.
		if !assignmentLive(agentAssignment{Health: "overrun"}) {
			t.Fatal("an overrun conductor was dropped from the default view")
		}
		summary := summarizeAgentRoster([]agentAssignment{{Health: "overrun"}})
		if summary.Live != 1 || summary.Overrun != 1 {
			t.Fatalf("summary = %+v, want it counted as one live, one overrun", summary)
		}
	})

	t.Run("inside the cutoff is healthy", func(t *testing.T) {
		if health, _ := sprintConductorHealth(fresh, now.Add(time.Hour), now); health != "healthy" {
			t.Fatalf("health = %q, want healthy: the cycle has an hour left", health)
		}
	})

	t.Run("no cutoff leaves the heartbeat rule alone", func(t *testing.T) {
		// A sprint that was never put on the clock states no bound, and an
		// absent bound may never be read as an expired one.
		if health, _ := sprintConductorHealth(fresh, time.Time{}, now); health != "healthy" {
			t.Fatalf("health = %q, want healthy: this sprint declared no cycle", health)
		}
	})

	t.Run("a lapsed heartbeat outranks the cutoff", func(t *testing.T) {
		// Overrun describes a LIVE row. With no heartbeat behind it there is
		// nothing to describe as running long.
		stale := agentsSprintLease{Holder: "codex", At: now.Add(-2 * weave.SprintLeaseTTL)}
		if health, _ := sprintConductorHealth(stale, now.Add(-14*time.Hour), now); health != "stale" {
			t.Fatalf("health = %q, want stale", health)
		}
	})
}

func TestAgentRosterRunGenerationRejectsReusedIDs(t *testing.T) {
	home, sprintDir := t.TempDir(), t.TempDir()
	useAgentsHome(t, home)
	t.Setenv("BASHY_SPRINT_DIR", sprintDir)
	old, now := time.Now().Add(-24*time.Hour), time.Now()
	writeAgentsQueue(t, home, "demo-a1", agentsQueue{Root: "/work/demo", Items: []agentsQueueItem{{ID: 7, Title: "new-generation", State: "working", Owner: "worker", WrapperPID: os.Getpid(), Created: now, StartedAt: now}}})
	oldSprint := agentsSprint{ID: 331, Column: "done", Updated: old, Runs: []agentsSprintRun{{Repo: "demo", ID: 7, Queue: "demo-a1", Born: old}}}
	writeJSONFile(t, filepath.Join(sprintDir, "queue.json"), agentsSprintBoard{Stories: []agentsSprint{oldSprint}})
	check := func(want int64) {
		t.Helper()
		rows, err := reconciledAgentRoster()
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.Title == "new-generation" {
				if row.Sprint != want {
					t.Fatalf("reused run attributed to %d, want %d", row.Sprint, want)
				}
				return
			}
		}
		t.Fatal("new run not visible")
	}
	check(0)
	current := agentsSprint{ID: 413, Column: "doing", Updated: now, Runs: []agentsSprintRun{{Repo: "demo", ID: 7, Queue: "demo-a1", Born: now}}}
	writeJSONFile(t, filepath.Join(sprintDir, "queue.json"), agentsSprintBoard{Stories: []agentsSprint{oldSprint, current}})
	check(413)
	oldSprint.Runs[0].Born = time.Time{} // Legacy closed card predates the new run.
	writeJSONFile(t, filepath.Join(sprintDir, "queue.json"), agentsSprintBoard{Stories: []agentsSprint{oldSprint}})
	check(0)
}

func TestAgentRosterJSONCarriesRoomCwdAndTableDoesNot(t *testing.T) {
	home, sprintDir, roomDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_SPRINT_DIR", sprintDir)
	t.Setenv("BASHY_ROOM_DIR", roomDir)
	useAgentsHome(t, home)
	cwd := filepath.Join(t.TempDir(), "workspaces", "issue-360")
	card := room.Card{
		ID: "codex-a-invoke", Principal: "operator", Tool: "codex", Model: "gpt-5.5",
		Binding: "codex:gpt-5.5", Nick: "codex-a", Mode: "weave", Task: "claim who",
		PID: os.Getpid(), Cwd: cwd, Joined: time.Now().UTC().Format(time.RFC3339),
	}
	if err := room.Join(card); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { room.Leave(card.ID) })

	var jsonOut bytes.Buffer
	if err := renderAgentRoster(&jsonOut, true); err != nil {
		t.Fatal(err)
	}
	var roster agentsRoster
	if err := json.Unmarshal(jsonOut.Bytes(), &roster); err != nil {
		t.Fatal(err)
	}
	if len(roster.Assignments) != 1 || roster.Assignments[0].Cwd != cwd {
		t.Fatalf("assignments = %#v, want the room card cwd", roster.Assignments)
	}
	if !strings.Contains(jsonOut.String(), `"cwd"`) {
		t.Fatalf("JSON envelope missing cwd field: %s", jsonOut.String())
	}

	var table bytes.Buffer
	if err := renderAgentRoster(&table, false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(table.String(), cwd) {
		t.Fatalf("table must stay unchanged, but printed the cwd:\n%s", table.String())
	}
}
