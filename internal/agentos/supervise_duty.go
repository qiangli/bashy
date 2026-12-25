package agentos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/qiangli/yoke/pkg/agentpool"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/board"
	"github.com/qiangli/yoke/pkg/chat"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/resources"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/src"
	"github.com/qiangli/yoke/pkg/todo"
	"github.com/qiangli/yoke/pkg/weave"
)

var superviseDuty = stewardDuty{Name: "supervise", Interval: 5 * time.Minute, Timeout: 3 * time.Minute, Effects: []string{atlas.EffRead, atlas.EffWrite, atlas.EffExec, atlas.EffNet}}

type supervision struct {
	agentpool.Request
	ready, done bool
	todo        *board.Todo
	budget      *rootBudget
	linked      bool
}

func supervisionBoard(ctx context.Context, w io.Writer) ([]supervision, error) {
	var b board.Board
	if err := board.NewSprintSource().Load(ctx, &b, board.Options{All: true}); err != nil {
		return nil, err
	}
	// The todo source reads every store it can reach and then names the rest,
	// such as other owners' personal lists that `todo --user` cannot address.
	// Supervise the rows it read; a partial read is a warning, not a failure.
	if err := supervisionTodoSource().Load(ctx, &b, board.Options{All: true}); err != nil {
		fmt.Fprintln(w, "steward supervise: warning:", err)
	}
	return supervisionItems(&b), nil
}

var supervisionTodoSource = board.NewTodoSource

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
		items = append(items, supervision{Request: agentpool.Request{Role: "supervisor", Repo: repo, Sprint: s.ID, Item: "sprint:" + s.UUID}, ready: s.Column == "backlog" && s.LeaseHolder == "" && s.Conductor == "", done: s.Column == "done"})
	}
	for i := range b.Todos {
		t := &b.Todos[i]
		if t.ID == "" {
			continue
		}
		repo := "personal"
		if len(t.Store) == 2 && t.Store[0] == "--base-dir" {
			repo = t.Store[1]
		}
		items = append(items, supervision{todo: t, Request: agentpool.Request{Role: "supervisor", Repo: repo, Item: "todo:" + t.ID}, ready: !strings.HasPrefix(t.Title, "Supervisor follow-up for sprint ") && t.Status == "todo" && t.Assignee == "" && t.SprintID == 0 && t.SprintUUID == "", done: t.Status == "done" || t.Status == "wontfix"})
	}
	indexFixes(items, b.Sprints)
	return items
}

type superviseDeps struct {
	owner  string
	mail   func(context.Context, string, string, string) error
	board  func(context.Context) ([]supervision, error)
	policy func() (func(string, bool) (bool, error), error)
	pool   func(context.Context) (*agentpool.Pool, error)
	steer  func(string, string) error
	// held reports whether the steward holds new sprint starts (the water
	// mark, S914 W3); nil holds nothing.
	held func() (bool, string, error)
}

// steerSupervised types the steward duty's own fixed brief into a seat it
// leased. The duty is a service, so it has no caller to prove.
func steerSupervised(id, text string) error {
	_, err := chat.SteerSystem(id, "steward", text)
	return err
}

func stewardSupervise(ctx context.Context, w io.Writer) int {
	boardFn := func(ctx context.Context) ([]supervision, error) { return supervisionBoard(ctx, w) }
	err := superviseTick(ctx, src.Home(), superviseDeps{owner: fleet.PairedOwnerEmail(), mail: mailSupervisorReport, board: boardFn, policy: ask.SupervisionGate, pool: resources.OpenAgentPool, steer: steerSupervised,
		held: func() (bool, string, error) { return weave.NewStartsHeld(time.Now().UTC()) }})
	if err != nil {
		fmt.Fprintln(w, "steward supervise:", err)
		return 1
	}
	return 0
}

func superviseTick(ctx context.Context, home string, d superviseDeps) error {
	if !state.AutoEnabled(home) {
		if d.board == nil {
			return nil
		}
		items, err := d.board(ctx)
		if err != nil {
			return err
		}
		for _, item := range items {
			if !item.ready {
				continue
			}
			subject := "supervise " + item.Item
			if item.Sprint != 0 {
				subject = fmt.Sprintf("supervise sprint %d", item.Sprint)
			}
			if err := proposeDispatch(home, subject, autoOffReason); err != nil {
				return err
			}
		}
		return nil
	}
	p, err := d.pool(ctx)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(p.Dir, 0700); err != nil {
		return err
	}
	lock, err := lockfile.AcquireWithin(filepath.Join(p.Dir, "supervise.lock"), time.Second, lockfile.Holder{Intent: "supervisor dispatch and notices"})
	if err != nil {
		return err
	}
	defer lock.Release()
	limits := ask.DefaultSupervisionLimits()
	if rules, _, err := ask.LoadRules(""); err != nil {
		return err
	} else if rules != nil {
		limits = rules.Supervise
	}
	items, err := d.board(ctx)
	if err != nil {
		return err
	}
	allowed, err := d.policy()
	if err != nil {
		return err
	}
	var failures []error
	if err := supervisorReports(ctx, home, p, items, d); err != nil {
		failures = append(failures, err)
	}
	sessions, err := p.Sessions()
	if err != nil {
		return err
	}
	reserveSupervisors(items, sessions)
	startsHeld := false
	if d.held != nil {
		held, _, err := d.held()
		if err != nil {
			failures = append(failures, fmt.Errorf("water mark unreadable, new sprint starts held: %w", err))
			held = true
		}
		startsHeld = held
	}
	for _, item := range items {
		if item.finding() && !item.done && item.todo.FixFailures >= limits.Failures {
			if err := askFixRetry(item.Item, item.todo.FixFailures); err != nil {
				failures = append(failures, err)
			}
		}
	}
	for _, item := range items {
		if !item.ready || item.finding() && !item.canFix(limits) {
			continue
		}
		// The steward starts no new sprint while the water mark is raised.
		if startsHeld && strings.HasPrefix(item.Item, "sprint:") {
			continue
		}
		if item.Repo == "personal" && item.todo != nil && item.finding() {
			st, err := todo.UserStoreAt(home, "steward")
			if err != nil {
				return err
			}
			it, err := st.Finding(item.todo.ID)
			if err != nil {
				return err
			}
			if it != nil {
				ok, err := upkeepChildAllowed(ctx, st, it)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
			}
		}
		ok, err := allowed(item.Item, item.finding())
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		item.Band = limits.SupervisorBand
		seat, err := p.Lease(ctx, item.Request)
		if errors.Is(err, agentpool.ErrSupervised) {
			continue
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("no supervisor leased at band L%d: %w; if no enabled seat holds that band, enable one with bashy fleet pool bind NAME, or lower supervise.supervisor_band in %s", item.Band, err, filepath.Join(home, "approve-rules.yaml")))
			break
		}
		if err = d.steer(seat.ID, supervisorBrief(item, seat.ID, limits.Failures)); err != nil {
			failures = append(failures, err, p.Release(ctx, seat.Lease))
		} else if item.budget != nil {
			item.budget.reserved++
		}
	}
	return errors.Join(failures...)
}

const hostArtifactGuidance = "Never write generated files directly in ~/. Keep durable host records under ${BASHY_HOME:-$HOME/.bashy}/handoff/ in a private session directory. Use bashy mktemp -d for transient logs and scratch files, then clean up after the last reader. Pass this rule and exact paths to delegates."

func supervisorBrief(item supervision, seat string, failureLimit int) string {
	ref := fmt.Sprintf("Use sprint %d. Check its UUID against the item before acting.", item.Sprint)
	if item.Sprint == 0 {
		ref = "Read the standalone todo in the named store (--user for personal). Create its own sprint with --spec " + item.Item + " and a goal. Link the repo todo or create a delivery story for a personal todo. Close the original after verification."
	}
	retry := "repeat dispatch"
	if item.finding() {
		retry = fmt.Sprintf("repeat dispatch only below %d failed fixes. At the limit stop and wait for the steward’s Needs-you retry decision for %s", failureLimit, item.Item)
	}
	return fmt.Sprintf(`You are leased supervisor %s for %s in %q. Run bashy skill show supervisor and conduct the work unattended. %s
Read the plan and decisions, trim at source, link goals and tests, and run bashy sprint supervise N --history. Use measured handoff times and adjust for dependencies and available lanes. Record any missing measurements explicitly. Replace N and placeholders with actual values.
Run bashy sprint supervise N --trims TRIMS --estimate BASIS --brief BRIEF --judge REVIEWER --tests LEVEL --max DURATION --band L4. Name an independent judge, choose unit, integration or e2e, and set a positive hard stop such as 6h. Include dependencies, test venues and cleanup. This takes the lease, hands off to a manager with you as reviewer and waits for its return. On timeout inspect progress and run bashy sprint supervise N --resume. Never launch agents yourself.
Independently check evidence and rerun tests. Record risk and findings with bashy sprint comment N --kind review -m NOTES. Trace shared state, authority and irreversible effects fully. Reject blockers with reproduction and %s. Otherwise bashy sprint accept N STORY -m EVIDENCE for each story, commit reviewed files, then bashy sprint end N. Verify cleanup per skill, release claims and run bashy sprint supervise N --cleanup SUMMARY --follow-up FINDINGS once with delivery, gaps, decisions and cleanup evidence. The steward handles owner reporting. For owner-only decisions use bashy sprint supervise N --question QUESTION --recommend yes|no and wait for Needs-you. Repeat the same question after timeout. Use bashy ask for secrets. Resolve everything else within the team.`, seat, item.Item, item.Repo, ref, retry) + "\n" + hostArtifactGuidance
}
