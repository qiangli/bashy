package agentos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/agentpool"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/board"
	"github.com/qiangli/yoke/pkg/chat"
	"github.com/qiangli/yoke/pkg/resources"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/src"
)

var superviseDuty = stewardDuty{Name: "supervise", Interval: 5 * time.Minute, Timeout: 3 * time.Minute, Effects: []string{atlas.EffRead, atlas.EffWrite, atlas.EffExec}}

type supervision struct {
	agentpool.Request
	ready, done bool
}

func supervisionBoard(ctx context.Context) ([]supervision, error) {
	var b board.Board
	for _, source := range []board.Source{board.NewSprintSource(), board.NewTodoSource()} {
		if err := source.Load(ctx, &b, board.Options{All: true}); err != nil {
			return nil, err
		}
	}
	return supervisionItems(&b), nil
}

func supervisionItems(b *board.Board) []supervision {
	var items []supervision
	for _, s := range b.Sprints {
		if s.UUID == "" {
			continue
		}
		repo := "sprint"
		if len(s.StoryRoots) > 0 {
			repo = s.StoryRoots[0]
		}
		items = append(items, supervision{Request: agentpool.Request{Role: "supervisor", Band: 4, Repo: repo, Sprint: s.ID, Item: "sprint:" + s.UUID}, ready: s.Column == "backlog" && s.LeaseHolder == "" && s.Conductor == "", done: s.Column == "done"})
	}
	for _, t := range b.Todos {
		if t.ID == "" {
			continue
		}
		repo := "personal"
		if len(t.Store) == 2 && t.Store[0] == "--base-dir" {
			repo = t.Store[1]
		}
		items = append(items, supervision{Request: agentpool.Request{Role: "supervisor", Band: 4, Repo: repo, Item: "todo:" + t.ID}, ready: t.Status == "todo" && t.Assignee == "" && t.SprintID == 0, done: t.Status == "done" || t.Status == "wontfix"})
	}
	return items
}

type superviseDeps struct {
	board  func(context.Context) ([]supervision, error)
	policy func() (func(string) (bool, error), error)
	pool   func(context.Context) (*agentpool.Pool, error)
	steer  func(string, string) error
}

func stewardSupervise(ctx context.Context, w io.Writer) int {
	err := superviseTick(ctx, src.Home(), superviseDeps{board: supervisionBoard, policy: ask.SupervisionPolicy, pool: resources.OpenAgentPool, steer: func(id, text string) error { _, err := chat.Steer(id, "steward", text); return err }})
	if err != nil {
		fmt.Fprintln(w, "steward supervise:", err)
		return 1
	}
	return 0
}

func superviseTick(ctx context.Context, home string, d superviseDeps) error {
	if !state.AutoEnabled(home) {
		return nil
	}
	items, err := d.board(ctx)
	if err != nil {
		return err
	}
	allowed, err := d.policy()
	if err != nil {
		return err
	}
	var p *agentpool.Pool
	var failures []error
	for _, item := range items {
		if !item.ready {
			continue
		}
		ok, err := allowed(item.Item)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if p == nil {
			p, err = d.pool(ctx)
			if err != nil {
				return err
			}
		}
		seat, err := p.Lease(ctx, item.Request)
		if errors.Is(err, agentpool.ErrSupervised) {
			continue
		}
		if err != nil {
			failures = append(failures, err)
			break
		}
		ref := fmt.Sprintf("sprint %d", item.Sprint)
		if item.Sprint == 0 {
			ref = "todo " + strings.TrimPrefix(item.Item, "todo:")
		}
		if err = d.steer(seat.ID, fmt.Sprintf("Load bashy skill show supervisor. Supervise %s (%s), repository %q.", ref, item.Item, item.Repo)); err != nil {
			failures = append(failures, err, p.Release(ctx, seat.Lease))
		}
	}
	return errors.Join(failures...)
}
