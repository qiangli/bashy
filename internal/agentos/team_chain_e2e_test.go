// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

//go:build e2e

package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty/v2"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/steward"
	"github.com/qiangli/yoke/pkg/team"
)

type teamChainApproval struct {
	ID       string        `json:"id"`
	State    string        `json:"state"`
	Sprint   string        `json:"sprint"`
	Holder   string        `json:"holder"`
	HeldAt   string        `json:"held_at"`
	Need     *ask.Need     `json:"need"`
	Decision *ask.Decision `json:"decision"`
}

func TestTeamChainE2E(t *testing.T) {
	// Steward's singleton registry follows the OS account home. Only the
	// sandbox runner can provide a fresh OS account home for this test.
	if runtime.GOOS != "linux" || os.Getenv("BASHY_E2E_SANDBOX") != "1" {
		t.Skip("requires the isolated OS account of bashy dag test-team-chain-e2e")
	}
	bin := bashyBinary(t)
	root := t.TempDir()
	home := filepath.Join(root, "home")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	// Start with a clean environment so no host identity, store, or harness
	// setting can follow the child commands into the fixture.
	env := []string{
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"HOME=" + home,
		"BASHY_HOME=" + filepath.Join(root, "bashy"),
		"BASHY_ASK_DIR=" + filepath.Join(root, "ask"),
		"BASHY_SPRINT_DIR=" + filepath.Join(root, "sprint"),
		"BASHY_SPRINT_ANNOUNCE=0",
		"BASHY_STEWARD_DIR=" + filepath.Join(root, "steward"),
		"BASHY_HOST_ID=team-chain-fixture",
		"BASHY_APPROVE_HOP_NORMAL=1s",
		"BASHY_APPROVE_HOP_URGENT=1s",
		"BASHY_APPROVE_HOP_LOW=1s",
	}
	const person, manager, genie = "owner-fixture", "mgr", "genie-fake"
	ownerEnv := []string{"BASHY_PRINCIPAL=" + person}
	managerEnv := []string{"BASHY_AGENT=" + manager}
	genieEnv := []string{"BASHY_AGENT=" + genie, "BASHY_EPISODE=team-chain-steward"}
	command := func(identity []string, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = root
		cmd.Env = slices.Concat(env, identity)
		return cmd
	}
	run := func(identity []string, args ...string) []byte {
		t.Helper()
		cmd := command(identity, args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%v: %v\nstdout: %s\nstderr: %s", args, err, out, &stderr)
		}
		return out
	}
	refused := func(identity []string, detail string, args ...string) {
		t.Helper()
		out, err := command(identity, args...).CombinedOutput()
		exit, exited := err.(*exec.ExitError)
		if !exited || exit.ExitCode() <= 0 || !bytes.Contains(out, []byte(detail)) ||
			!regexp.MustCompile(`(?m)^\s*fix: +\S`).Match(out) {
			t.Fatalf("%v: expected a refusal mentioning %q with a fix line, got %v\n%s", args, detail, err, out)
		}
	}

	var grant steward.Grant
	// In this CLI, authorize takes the grantee from its caller identity.
	// The fake person is the operator asserted by --actor and types the
	// confirmation for both issuance and consumption at the terminal.
	teamChainConfirm(t, command(genieEnv, "steward", "authorize", "--action", "claim",
		"--actor", person, "--reason", "Team chain fixture", "--json"), 0, &grant)
	if grant.ID == "" || grant.Actor != person || grant.Grantee.Name != genie || grant.Action != "claim" {
		t.Fatalf("unexpected steward grant: %+v", grant)
	}
	var seat steward.View
	teamChainConfirm(t, command(genieEnv, "steward", "claim", "--grant", grant.ID,
		"--intent", "Hold the fixture steward seat", "--json"), grant.FromEpoch, &seat)
	epoch := seat.Authority.Epoch
	if epoch <= grant.FromEpoch || seat.Authority.Holder.Name != genie || seat.Liveness != steward.LivenessLive {
		t.Fatalf("unexpected steward claim: %+v", seat)
	}
	teamChainDecode(t, run(genieEnv, "steward", "heartbeat", "--epoch", strconv.FormatUint(epoch, 10), "--json"), &seat)
	if seat.Authority.Epoch != epoch || seat.Authority.Holder.Name != genie || seat.Liveness != steward.LivenessLive {
		t.Fatalf("unexpected steward heartbeat: %+v", seat)
	}

	// The sprint CLI requires a registered manager address and an oriented card.
	type bindingRecord struct {
		Type string `json:"t"`
		Name string `json:"name"`
	}
	run(ownerEnv, "agent", "add", manager, "--tool", "codex", "--model", "gpt5.6-sol")
	binding := run(ownerEnv, "agent", "show", manager, "--json")
	if !slices.ContainsFunc(teamChainLines[bindingRecord](t, binding), func(record bindingRecord) bool {
		return record.Type == "node" && record.Name == manager
	}) {
		t.Fatalf("agent show did not return a node for %s:\n%s", manager, binding)
	}
	var sprint struct {
		Status string `json:"status"`
		Result struct {
			Number int64 `json:"sprint"`
		} `json:"result"`
	}
	teamChainDecode(t, run(managerEnv, "sprint", "add", "Team chain fixture",
		"--primary-goal", "Route a team decision", "--spec", "docs/design-team-chain-of-command.md", "--json"), &sprint)
	number := sprint.Result.Number
	if sprint.Status != "ok" || number <= 0 {
		t.Fatalf("unexpected sprint add response: %+v", sprint)
	}
	n := strconv.FormatInt(number, 10)
	teamChainDecode(t, run(managerEnv, "sprint", "take", n, "--owner", manager, "--json"), &sprint)
	if sprint.Status != "ok" || sprint.Result.Number != number {
		t.Fatalf("unexpected sprint take response: %+v", sprint)
	}

	scope, conductor := "sprint:"+n, "conductor:"+n
	var created []team.Role
	teamChainDecode(t, run(managerEnv, "team", "apply", "webapp", "--scope", scope, "--json"), &created)
	if len(created) != 3 {
		t.Fatalf("team apply returned %d roles, want 3: %+v", len(created), created)
	}
	var shown struct {
		Roles        []team.Link      `json:"roles"`
		BudgetTotals map[string]int64 `json:"budget_totals"`
	}
	teamChainDecode(t, run(managerEnv, "team", "show", "--scope", scope, "--json"), &shown)
	if len(shown.Roles) != 4 || shown.BudgetTotals[scope] != 26 {
		t.Fatalf("expected conductor, three roles and 26 points: %+v", shown)
	}
	roles := make(map[string]team.Link, len(shown.Roles))
	for _, link := range shown.Roles {
		roles[link.Label] = link
	}
	if link := roles[conductor]; link.Holder != manager || link.Liveness != "live" {
		t.Fatalf("conductor is not held live by %s: %+v", manager, link)
	}
	for label, budget := range map[string]int{"architect": 10, "ux-designer": 8, "code-reviewer": 8} {
		link := roles[label+":"+n]
		if link.ReportsTo != conductor || link.Scope != scope || link.Budget == nil || int(*link.Budget) != budget {
			t.Fatalf("unexpected team role %s: %+v", label, link)
		}
	}
	teamChainDecode(t, run(ownerEnv, "sprint", "add", "Another sprint", "--json"), &sprint)
	if sprint.Status != "ok" || sprint.Result.Number != number+1 {
		t.Fatalf("unexpected second sprint add response: %+v", sprint)
	}
	refused(managerEnv, "outside its reporting subtree", "team", "apply", "webapp", "--scope", fmt.Sprintf("sprint:%d", number+1))
	refused(ownerEnv, "nowhere", "team", "add", "rogue", "--reports-to", "nowhere")

	var delegation struct {
		Delegation ask.Delegation `json:"delegation"`
	}
	teamChainDecode(t, run(ownerEnv, "approve", "delegate", "--to", genie, "--kind", "decision",
		"--sprint", n, "--json"), &delegation)
	if delegation.Delegation.To != genie || delegation.Delegation.Human != person {
		t.Fatalf("unexpected steward delegation: %+v", delegation)
	}

	workerEnv := append(slices.Clone(ownerEnv), "BASHY_AGENT=w1", "WEAVE_STORY="+n+"/x")
	var request teamChainApproval
	teamChainDecode(t, run(workerEnv, "approve", "request", "--kind", "decision", "--title", "Fixture design decision", "--json"), &request)
	if request.ID == "" || request.Sprint != n || request.State != "pending" ||
		request.HeldAt != conductor || request.Holder != manager || request.Need == nil ||
		request.Need.From != "w1" || request.Need.RequestRoute == nil {
		t.Fatalf("expected w1's request to land on %s held by %s: %+v", conductor, manager, request)
	}

	// Both seats stay live. Each hop advances only after its deadline.
	deadline := time.Now().Add(10 * time.Second)
	var current teamChainApproval
	sawSteward := false
	for {
		var queue struct {
			Approvals []teamChainApproval `json:"approvals"`
		}
		teamChainDecode(t, run(workerEnv, "approve", "list", "--json"), &queue)
		if len(queue.Approvals) != 1 || queue.Approvals[0].ID != request.ID {
			t.Fatalf("expected one pending request %s: %+v", request.ID, queue)
		}
		current = queue.Approvals[0]
		if current.HeldAt == "steward" {
			if current.Holder != genie {
				t.Fatalf("steward hop was held by %q, want %q", current.Holder, genie)
			}
			sawSteward = true
		}
		if current.HeldAt == "owner" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("request %s did not climb to the owner, still at %s held by %s", request.ID, current.HeldAt, current.Holder)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !sawSteward {
		t.Fatalf("request %s reached the owner without landing on the live steward", request.ID)
	}
	if current.Holder != person || current.Need == nil || current.Need.RequestRoute == nil {
		t.Fatalf("owner did not receive the routed request: %+v", current)
	}
	var hops []string
	for _, hop := range current.Need.Hops {
		hops = append(hops, hop.Link+":"+hop.Why)
	}
	wantHops := []string{conductor + ":landed", "steward:climbed-timeout", "assistant:skipped-vacant", "owner:climbed-timeout"}
	if !slices.Equal(hops, wantHops) {
		t.Fatalf("route log = %v, want %v", hops, wantHops)
	}

	notices := run(ownerEnv, "bus", "watch", "--drain", "--as", person, "--to", person, "--json")
	if !slices.ContainsFunc(teamChainLines[bus.WatchEvent](t, notices), func(event bus.WatchEvent) bool {
		return event.To == person && event.Body == "Approval waiting: bashy approve show "+request.ID
	}) {
		t.Fatalf("owner bus drain is missing the notification for %s:\n%s", request.ID, notices)
	}

	wait := command(workerEnv, "approve", "wait", request.ID, "--timeout", "10s", "--json")
	var waitOut, waitErr bytes.Buffer
	wait.Stdout, wait.Stderr = &waitOut, &waitErr
	if err := wait.Start(); err != nil {
		t.Fatalf("start worker wait: %v", err)
	}
	done := make(chan struct{})
	var waitExit error
	go func() {
		waitExit = wait.Wait()
		close(done)
	}()
	defer func() {
		cancel()
		<-done
	}()
	select {
	case <-done:
		t.Fatalf("worker wait returned before the decision: %v\n%s\n%s", waitExit, &waitOut, &waitErr)
	case <-time.After(250 * time.Millisecond):
	}
	checkAllowed := func(step string, out []byte) {
		t.Helper()
		var answered teamChainApproval
		teamChainDecode(t, out, &answered)
		if answered.ID != request.ID || answered.State != "allow" || answered.Decision == nil ||
			answered.Decision.Verdict != "allow" || answered.Decision.By != person {
			t.Fatalf("%s: expected %s to allow %s, got %s", step, person, request.ID, out)
		}
	}
	checkAllowed("owner allow", run(ownerEnv, "approve", "allow", request.ID, "--json"))
	<-done
	if waitExit != nil {
		t.Fatalf("worker wait: %v\nstdout: %s\nstderr: %s", waitExit, &waitOut, &waitErr)
	}
	checkAllowed("worker wait", waitOut.Bytes())
	t.Logf("sprint %s approval %s reached the owner through %v and woke w1", n, request.ID, hops)
}

func teamChainConfirm(t *testing.T, cmd *exec.Cmd, epoch uint64, dst any) {
	t.Helper()
	master, tty, err := pty.Open()
	if err != nil {
		t.Fatalf("open confirmation terminal: %v", err)
	}
	defer master.Close()
	defer tty.Close()
	cmd.Stdin = tty
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if _, err := fmt.Fprintln(master, epoch); err != nil {
		t.Fatalf("type confirmation epoch: %v", err)
	}
	out, err := cmd.Output()
	prompt := fmt.Sprintf("Type the epoch to confirm (%d):", epoch)
	if err != nil || !strings.Contains(stderr.String(), prompt) {
		t.Fatalf("%v: expected terminal confirmation %q and exit 0, got %v\nstdout: %s\nstderr: %s",
			cmd.Args[1:], prompt, err, out, &stderr)
	}
	teamChainDecode(t, out, dst)
}

func teamChainDecode(t *testing.T, out []byte, dst any) {
	t.Helper()
	if err := json.Unmarshal(out, dst); err != nil {
		t.Fatalf("decode CLI JSON: %v\n%s", err, out)
	}
}

func teamChainLines[T any](t *testing.T, out []byte) []T {
	t.Helper()
	var records []T
	for _, line := range bytes.Split(bytes.TrimSpace(out), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var record T
		teamChainDecode(t, line, &record)
		records = append(records, record)
	}
	return records
}
