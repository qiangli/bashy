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
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/resources"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/src"
)

var superviseDuty = stewardDuty{Name: "supervise", Interval: 5 * time.Minute, Timeout: 3 * time.Minute, Effects: []string{atlas.EffRead, atlas.EffWrite, atlas.EffExec, atlas.EffNet}}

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
		items = append(items, supervision{Request: agentpool.Request{Role: "supervisor", Band: 4, Repo: repo, Item: "todo:" + t.ID}, ready: !strings.HasPrefix(t.Title, "Supervisor follow-up for sprint ") && t.Status == "todo" && t.Assignee == "" && t.SprintID == 0, done: t.Status == "done" || t.Status == "wontfix"})
	}
	return items
}

type superviseDeps struct {
	owner  string
	mail   func(context.Context, string, string, string) error
	board  func(context.Context) ([]supervision, error)
	policy func() (func(string) (bool, error), error)
	pool   func(context.Context) (*agentpool.Pool, error)
	steer  func(string, string) error
}

func stewardSupervise(ctx context.Context, w io.Writer) int {
	err := superviseTick(ctx, src.Home(), superviseDeps{owner: fleet.PairedOwnerEmail(), mail: mailSupervisorReport, board: supervisionBoard, policy: ask.SupervisionPolicy, pool: resources.OpenAgentPool, steer: func(id, text string) error { _, err := chat.Steer(id, "steward", text); return err }})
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
	p, err := d.pool(ctx)
	if err != nil {
		return err
	}
	var failures []error
	if err := supervisorReports(ctx, home, p, items, d); err != nil {
		failures = append(failures, err)
	}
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
		seat, err := p.Lease(ctx, item.Request)
		if errors.Is(err, agentpool.ErrSupervised) {
			continue
		}
		if err != nil {
			failures = append(failures, err)
			break
		}
		if err = d.steer(seat.ID, supervisorBrief(item, seat.ID)); err != nil {
			failures = append(failures, err, p.Release(ctx, seat.Lease))
		}
	}
	return errors.Join(failures...)
}

func supervisorBrief(item supervision, seat string) string {
	ref := fmt.Sprintf("Use sprint %d. Check its UUID against the item before acting.", item.Sprint)
	if item.Sprint == 0 {
		ref = "Read the standalone todo in the named store (--user for personal). Create its own sprint with --spec " + item.Item + " and a goal. Link the repo todo or create a delivery story for a personal todo. Close the original after verification."
	}
	return fmt.Sprintf(`You are leased supervisor %s for %s in %q. Run bashy skill show supervisor and conduct the work unattended. %s
Read the plan and decisions, trim at source, link goals and tests, and run bashy sprint supervise N --history. Use measured handoff times and adjust for dependencies and available lanes. Record any missing measurements explicitly. Replace N and placeholders with actual values.
Run bashy sprint supervise N --trims TRIMS --estimate BASIS --brief BRIEF --band L4. Include dependencies, test venues and cleanup. This takes the lease, hands off to a manager with you as reviewer and waits for its return. On timeout inspect progress and run bashy sprint supervise N --resume. Never launch agents yourself.
Independently check evidence and rerun tests. Record risk and findings with bashy sprint comment N --kind review -m NOTES. Trace shared state, authority and irreversible effects fully. Reject blockers with reproduction and repeat dispatch. Otherwise bashy sprint accept N STORY -m EVIDENCE for each story, commit reviewed files, then bashy sprint end N. Verify cleanup per skill, release claims and run bashy sprint supervise N --cleanup SUMMARY --follow-up FINDINGS once with delivery, gaps, decisions and cleanup evidence. The steward handles owner reporting. For owner-only decisions use bashy sprint supervise N --question QUESTION --recommend yes|no and wait for Needs-you. Repeat the same question after timeout. Use bashy ask for secrets. Resolve everything else within the team.`, seat, item.Item, item.Repo, ref)
}
