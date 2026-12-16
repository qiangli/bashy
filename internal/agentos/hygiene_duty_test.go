package agentos

import (
	"context"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/agentpool"
	"github.com/qiangli/yoke/pkg/board"
	"github.com/qiangli/yoke/pkg/shape/state"
)

// S914 W3: while the water mark is raised the steward starts no new sprint;
// other work still dispatches. The mark itself is tested in yoke pkg/weave.
func TestSuperviseHoldsNewSprintStartsAtTheWaterMark(t *testing.T) {
	home := t.TempDir()
	if err := state.SetAuto(home, true); err != nil {
		t.Fatal(err)
	}
	b := &board.Board{Sprints: []board.Sprint{{ID: 1, UUID: "new", Column: "backlog"}}, Todos: []board.Todo{{ID: "one", Status: "todo"}}}
	p := sandboxPool(t)
	var prompts []string
	d := superviseDeps{board: func(context.Context) ([]supervision, error) { return supervisionItems(b), nil },
		policy: func() (func(string, bool) (bool, error), error) {
			return func(string, bool) (bool, error) { return true, nil }, nil
		},
		pool:  func(context.Context) (*agentpool.Pool, error) { return p, nil },
		steer: func(id, msg string) error { prompts = append(prompts, msg); return nil },
		held:  func() (bool, string, error) { return true, "30 open stories against 1.0 closed/day", nil }}
	if err := superviseTick(t.Context(), home, d); err != nil {
		t.Fatal(err)
	}
	if len(prompts) != 1 || !strings.Contains(prompts[0], "todo:one") {
		t.Fatalf("held tick dispatched %q; want only the todo, no new sprint", prompts)
	}
	found := false
	for _, d := range stewardDuties {
		found = found || d.Name == "hygiene"
	}
	if !found {
		t.Fatal("hygiene duty is not in the steward catalog")
	}
}
