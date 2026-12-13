package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/shape"
)

// The level change over the remote (gateway or site) path: narrowing is
// immediate, widening to auto raises one digest-bound approval whose
// requester is the owner and changes nothing until the owner allows it; the
// local owner verb path (no authenticated caller) stays direct.
func TestShapeAutonomyRemoteWideningNeedsOwnerConfirmation(t *testing.T) {
	home := t.TempDir()
	t.Setenv(ask.DirEnv, t.TempDir())
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("BASHY_ROOM_DIR", t.TempDir())
	source := filepath.Join(home, "src", "local", "notes")
	if err := os.MkdirAll(source, 0o700); err != nil {
		t.Fatal(err)
	}
	oldLookup, oldOptions, oldRoot := shapeAppLookup, shapeServiceOptions, shapeTrackingRoot
	defer func() { shapeAppLookup = oldLookup; shapeServiceOptions = oldOptions; shapeTrackingRoot = oldRoot }()
	shapeAppLookup = func(string) (shape.App, error) { return shape.App{Name: "notes", SourceDir: source}, nil }
	shapeServiceOptions = func(string) shape.Options { return shape.ProductionOptions(home) }
	shapeTrackingRoot = func(string) (string, error) { return filepath.Join(home, "tracking"), nil }

	ctx := context.Background()
	owner := &shape.Caller{Principal: "owner@example.com", Actor: "agent", RepresentedUser: "owner@example.com", Tier: "owner"}
	call := func(level string) map[string]string {
		t.Helper()
		r := shapeCLIRequest{Verb: "autonomy", App: "notes", User: "owner@example.com", Actor: "agent", Owner: "owner@example.com", Level: level}
		r.Caller = owner
		got, err := executeShapeCLI(ctx, r)
		if err != nil {
			t.Fatalf("%s %v", level, err)
		}
		return got.(map[string]string)
	}
	read := func() string { return call("")["level"] }

	// At approve and with no level set nothing changes.
	if got := read(); got != "unset" {
		t.Fatalf("level = %q, want unset", got)
	}
	// Widening: one approval for the owner, nothing changed, and a repeat is the same request.
	for range 2 {
		got := call("auto")
		if got["status"] != "needs-approval" || got["digest"] == "" {
			t.Fatalf("widening = %+v", got)
		}
	}
	pending, err := ask.PendingApprovals()
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending = %d %v, want 1", len(pending), err)
	}
	p := pending[0]
	if p.Requester.Principal != "owner@example.com" || p.Approval.Token != call("auto")["digest"] ||
		strings.Join(p.Approval.Argv, " ") != "shape autonomy notes auto" {
		t.Fatalf("approval = %+v", p)
	}
	if got := read(); got != "unset" {
		t.Fatalf("level moved before the owner allowed it: %q", got)
	}
	// The owner allows it; the same call applies it, once.
	if _, err = ask.Decide(p.ID, ask.Decision{Verdict: ask.VerdictAllow, By: "owner@example.com", Via: ask.ViaHuman}, ask.DecideOpts{Token: p.Approval.Token}); err != nil {
		t.Fatal(err)
	}
	if got := call("auto"); got["status"] != "" || got["level"] != "auto" {
		t.Fatalf("after allow = %+v", got)
	}
	// Narrowing through the gateway is immediate and raises nothing.
	if got := call("observe"); got["level"] != "observe" || got["status"] != "" {
		t.Fatalf("narrowing = %+v", got)
	}
	if again, _ := ask.PendingApprovals(); len(again) != 0 {
		t.Fatalf("narrowing raised %d approvals", len(again))
	}
	// A later widening needs a fresh confirmation: the allow was single-use.
	if got := call("auto"); got["status"] != "needs-approval" {
		t.Fatalf("second widening = %+v", got)
	}
	// With no authenticated caller the execute path refuses (the local owner
	// verb is the cobra command, which sets the owner tier itself).
	if _, err = executeShapeCLI(ctx, shapeCLIRequest{Verb: "autonomy", App: "notes", User: "x", Level: "auto"}); err == nil {
		t.Fatal("an unauthenticated caller set the level")
	}
}

func TestWriteShapeAutonomyJSONForReadAndSet(t *testing.T) {
	for _, set := range []bool{false, true} {
		var out bytes.Buffer
		if err := writeShapeAutonomy(&out, true, "club", "", "approve", set); err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		if err := json.Unmarshal(out.Bytes(), &v); err != nil || v["app"] != "club" || v["level"] != "approve" || (v["set"] == true) != set {
			t.Fatalf("set=%v: --json output %q is not the expected JSON (%v)", set, out.String(), err)
		}
	}
	var out bytes.Buffer
	if err := writeShapeAutonomy(&out, false, "club", "", "approve", true); err != nil || out.String() != "club: autonomy approve\n" {
		t.Fatalf("text output = %q, %v", out.String(), err)
	}
}
