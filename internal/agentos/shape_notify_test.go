package agentos

import (
	"context"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/room"
	"github.com/qiangli/yoke/pkg/shape"
)

// An "approval" notice lands once on the approval queue, bound to the
// candidate's own `shape approve`; a repeat is the same request, so a person
// is asked once. Other notices go to the room timeline and raise nothing.
func TestShapeNotifyApprovalQueueAndTimeline(t *testing.T) {
	t.Setenv(ask.DirEnv, t.TempDir())
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("BASHY_ROOM_DIR", t.TempDir())
	notify := shapeNotify("notes")
	ctx := context.Background()
	for range 2 {
		if err := notify(ctx, shape.Notice{Kind: "approval", Candidate: "c1", Text: "notes: a change needs your approval."}); err != nil {
			t.Fatal(err)
		}
	}
	pending, err := ask.PendingApprovals()
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || strings.Join(pending[0].Approval.Argv, " ") != "shape approve notes c1" {
		t.Fatalf("approval queue = %+v, want one `shape approve notes c1`", pending)
	}
	if err := notify(ctx, shape.Notice{Kind: "activated", Candidate: "c2", Text: "notes changed; undo with shape undo."}); err != nil {
		t.Fatal(err)
	}
	if again, _ := ask.PendingApprovals(); len(again) != 1 {
		t.Fatalf("an activated notice raised an approval: %d pending", len(again))
	}
	evs, err := room.Timeline(0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range evs {
		found = found || e.Type == "notify" && e.Topic == "shape-autonomy" && e.Target == "c2"
	}
	if !found {
		t.Fatalf("no shape-autonomy notify event in %+v", evs)
	}
}
