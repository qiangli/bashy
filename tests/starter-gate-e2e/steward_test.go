package startergate

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/steward"
)

func (g *gate) stewardBinding(t *testing.T) {
	// The seat disables seeded models. Register the inert steward's model in
	// its own local catalog through the same verbs a real seat uses.
	g.cli(t, "b", "model", "add", "gpt5.6-sol", "--provider", "openai", "--kind", "subscription", "--upstream", "gpt5.6-sol")
	g.cli(t, "b", "agent", "add", directorIdentity, "--tool", "codex", "--model", "gpt5.6-sol")

	// Resolve, never launch: this regression also runs in native preflight.
	t.Setenv("BASHY_FLEET_SEEDS", "roster")
	for _, noun := range []string{"TOOLS", "MODELS", "AGENTS"} {
		t.Setenv("BASHY_"+noun+"_PATH", "")
	}
	catalog := fleet.New(fleet.WithRoot(filepath.Join(g.owners["b"].home, "fleet")), fleet.WithoutCloudOverlay())
	agent, tool, model, err := catalog.Binding(directorIdentity)
	if err != nil {
		t.Fatalf("seat steward binding must resolve with seeded roster disabled: %v", err)
	}
	if agent.Name != directorIdentity || tool.Name != "codex" || model.Name != "gpt5.6-sol" || model.Target() != "gpt5.6-sol" {
		t.Fatalf("unexpected steward binding: agent=%q tool=%q model=%q target=%q", agent.Name, tool.Name, model.Name, model.Target())
	}
}

func (g *gate) startSteward(t *testing.T) {
	// The Go test host verifies the OS account and tmpfs registry before invoking
	// the shipped authorize/claim verbs with the fake owner's verifier.
	claim := g.command(g.ctx, "b", []string{"BASHY_AGENT=" + directorIdentity}, "unused")
	claim.Path = filepath.Join(g.bin, executable("seat-host"))
	claim.Args = []string{claim.Path}
	raw := g.must(t, "isolated owner authorizes and claims steward", capture(claim, nil))
	var view steward.View
	if err := json.Unmarshal([]byte(raw), &view); err != nil || view.Liveness != steward.LivenessLive || view.Authority.Holder.Name != directorIdentity || view.Authority.Epoch == 0 {
		t.Fatalf("expected configured director to hold live steward: %v %s", err, raw)
	}
	// Only the supervisor's long-lived chat agent is inert. Restore the harness
	// binding as soon as that process is live, before the first 20-second tick.
	g.cli(t, "b", "tools", "set", "codex", "--set", "cli.binary="+filepath.Join(g.bin, executable("steward-idle")))
	g.stewardLog = filepath.Join(g.scratch, "steward-loop.log")
	log, err := os.Create(g.stewardLog)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(g.ctx)
	work := filepath.Join(g.scratch, "director-work")
	if err := os.MkdirAll(work, 0700); err != nil {
		cancel()
		log.Close()
		t.Fatal(err)
	}
	// The start process gets the acquired fencing epoch, not a forged pass
	// identity. Production must propagate the selected agent to director-pass.
	cmd := g.command(ctx, "b", []string{"BASHY_STEWARD_EPOCH=" + strconv.FormatUint(view.Authority.Epoch, 10)}, "steward", "start", "--agent", directorIdentity, "--foreground", "--mediator=false", "--sidecar=false", "--no-note", "--stop-timeout", "2s", "--cwd", work)
	cmd.Dir = work
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		cancel()
		log.Close()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	g.t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer stopCancel()
		_ = capture(g.command(stopCtx, "b", nil, "steward", "stop", "--timeout", "3s"), nil)
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
		log.Close()
	})
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		b, _ := os.ReadFile(g.stewardLog)
		if strings.Contains(string(b), "is live; reachable on bus") {
			g.cli(t, "b", "tools", "set", "codex", "--set", "cli.binary="+filepath.Join(g.bin, executable("harness")))
			return
		}
		select {
		case err := <-done:
			t.Fatalf("shipped steward loop exited: %v\n%s", err, b)
		default:
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("shipped steward loop did not become live")
}

func (g *gate) stewardLogOffset() int {
	b, _ := os.ReadFile(g.stewardLog)
	return len(b)
}

// Observe the shipped supervisor's pass, never launch a second pass or supply
// its identity. A logged refusal is a failing result, not successful dispatch.
func (g *gate) waitDirectorPass(offset int) result {
	ctx, cancel := context.WithTimeout(g.ctx, 90*time.Second)
	defer cancel()
	for {
		b, err := os.ReadFile(g.stewardLog)
		if err != nil {
			return result{err: err}
		}
		s := string(b[min(offset, len(b)):])
		if strings.Contains(s, "director inbox pass failed:") {
			return result{stderr: s, err: fmt.Errorf("shipped steward director pass refused")}
		}
		if strings.Contains(s, "director started") {
			return result{stdout: s}
		}
		select {
		case <-ctx.Done():
			return result{stderr: s, err: ctx.Err()}
		case <-time.After(100 * time.Millisecond):
		}
	}
}
