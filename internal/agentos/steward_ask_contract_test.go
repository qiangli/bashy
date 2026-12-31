package agentos

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
)

func TestStewardAskFilesBoundQuestion(t *testing.T) {
	isolatedStewardFleet(t)
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	t.Setenv("BASHY_ASK_DIR", t.TempDir())
	const candidate = "test-candidate"
	spawned := stubStewardLaunch(t, candidate)
	store, err := openHostStewardStore()
	if err != nil {
		t.Fatal(err)
	}
	before, err := store.Status(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cmd := newStewardStartCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--agent", candidate, "--ask"})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := cmd.ExecuteContext(ctx); err != nil {
		t.Fatal(err)
	}
	pending, err := ask.PendingNeeds()
	if err != nil || len(pending) != 1 {
		t.Fatalf("want one pending request, got %d, err %v", len(pending), err)
	}
	r := pending[0]
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{candidate, "steward", "epoch", "claim"} {
		if !strings.Contains(strings.ToLower(string(data)), term) {
			t.Errorf("missing %q in question", term)
		}
	}
	if !r.Expires.After(time.Now()) {
		t.Error("question needs a future expiry")
	}
	after, err := store.Status(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if *spawned != 0 || !after.Authority.Vacant || after.Authority.Epoch != before.Authority.Epoch {
		t.Fatal("filing alone must leave the seat and launcher unchanged")
	}
}

func TestStewardAskNeedsNamedMember(t *testing.T) {
	isolatedStewardFleet(t)
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	t.Setenv("BASHY_ASK_DIR", t.TempDir())
	spawned := stubStewardLaunch(t, "test-candidate")
	cmd := newStewardStartCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--ask"})
	if err := cmd.ExecuteContext(t.Context()); err == nil || !strings.Contains(err.Error(), "--agent") {
		t.Fatalf("want a named member instruction, got %v", err)
	}
	if pending, err := ask.PendingNeeds(); err != nil || len(pending) != 0 || *spawned != 0 {
		t.Fatalf("unexpected request or launch: %d %d %v", len(pending), *spawned, err)
	}
}
