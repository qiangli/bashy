package agentos

import (
	"context"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/core/atlas"
	"github.com/qiangli/yoke/pkg/room"
	"github.com/qiangli/yoke/pkg/shape"
)

// shapeNotify maps the owner notices of the autonomy level (Sprint 767 D9)
// onto the surfaces that already exist: an "approval" notice is raised on the
// approval queue, bound to the candidate's own `shape approve` command, so
// the V10 member routes (`bashy notify`) deliver it and one decision settles
// it; every other notice (proposal, activated, undone) is a room-timeline
// notify event the same routes and the inbox already read. No new queue, no
// new route.
func shapeNotify(app string) func(context.Context, shape.Notice) error {
	return func(_ context.Context, n shape.Notice) error {
		if n.Kind == "approval" {
			_, err := ask.Raise(ask.ApprovalSpec{
				Source:  "shape-autonomy",
				Argv:    []string{"shape", "approve", app, n.Candidate},
				Effects: []string{atlas.EffRead, atlas.EffWrite, atlas.EffDestroy, atlas.EffPersist},
				Prompt:  n.Text,
			})
			return err
		}
		return room.Emit(room.Event{Type: "notify", Actor: "shape:" + app, Principal: "shape:" + app,
			Topic: "shape-autonomy", Target: n.Candidate, Body: n.Text})
	}
}

// shapeLevelSource marks the approvals that confirm a widening of the
// autonomy level.
const shapeLevelSource = "shape-autonomy-level"

// shapeConfirm is the owner confirmation of a level widening made through
// the gateway or the site (Sprint 767 D9). It rides the existing approval
// queue: the approval is bound to the digest of app, user and level and is
// raised for the owner as requester. The first call raises it and waits; the
// same call repeated after the owner allowed it applies the change; a refusal
// stays refused until it ages out.
func shapeConfirm(_ context.Context, c shape.LevelConfirm) (string, error) {
	if d, ok := ask.Resolve(shapeLevelSource, c.Digest, "", c.Argv); ok {
		if d.Allowed() {
			return shape.ConfirmAllowed, nil
		}
		return shape.ConfirmDenied, nil
	}
	_, err := ask.Raise(ask.ApprovalSpec{
		Source:    shapeLevelSource,
		Argv:      c.Argv,
		Effects:   []string{atlas.EffRead, atlas.EffWrite, atlas.EffPersist},
		Token:     c.Digest,
		Principal: c.Owner,
		Prompt:    c.Prompt,
	})
	return shape.ConfirmPending, err
}
