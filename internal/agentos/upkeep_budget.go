package agentos

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/issue"
	"github.com/qiangli/yoke/pkg/resources"
	"github.com/qiangli/yoke/pkg/src"
	"github.com/qiangli/yoke/pkg/todo"
)

// Each version has one upgrade todo. Keep its counters across ticks, including
// when a different release temporarily becomes latest.
type upkeepBudget struct {
	Approval    string            `json:"approval,omitempty"`
	Staged      bool              `json:"staged,omitempty"`
	Root        string            `json:"root,omitempty"`
	Attempts    int               `json:"attempts_left"`
	Children    int               `json:"children_left"`
	Depth       int               `json:"depth_left"`
	Until       time.Time         `json:"cool_until,omitzero"`
	Held        string            `json:"held_for,omitempty"`
	Quarantined bool              `json:"quarantined,omitempty"`
	Stopped     string            `json:"stopped,omitempty"`
	Findings    map[string]string `json:"findings,omitempty"`
}

var upkeepDefaults = map[string]string{"attempts": "3", "depth": "2", "children": "5", "cooldown": "24h", "wall": "30m"}

func (s upkeepSettings) count(k string) int { n, _ := strconv.Atoi(s.Limits[k].Value); return n }
func (s upkeepSettings) duration(k string) time.Duration {
	v, _ := time.ParseDuration(s.Limits[k].Value)
	return v
}
func (r *upkeepRun) budget() *upkeepBudget {
	if r.Budgets == nil {
		r.Budgets = map[string]*upkeepBudget{}
	}
	b := r.Budgets[r.Latest]
	if b == nil {
		b = &upkeepBudget{Root: r.Root, Attempts: r.count("attempts"), Children: r.count("children"), Depth: r.count("depth")}
		r.Budgets[r.Latest] = b
	}
	return b
}

var upkeepCapacity = func(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if stewardBudgetReached(time.Now()) {
		return errors.New("steward daily allowance spent")
	}
	return resources.CheckCapacity(ctx)
}
var upkeepSummary = func(key, reason string) error {
	_, err := ask.RaiseNeed(ask.NeedSpec{Kind: ask.NeedInfo, At: "steward", Key: "upkeep-stop:" + key, Title: "Upkeep stopped for " + key + ": " + reason + ". Inspect bashy upkeep log"})
	return err
}

func (r *upkeepRun) stop(reason string) error {
	b := r.budget()
	if b.Stopped == "" {
		if err := upkeepSummary(r.Target+":"+r.Latest, reason); err != nil {
			return errors.Join(err, r.record("stop", err.Error()))
		}
		b.Stopped = reason
	}
	return r.record("stop", b.Stopped)
}
func (r *upkeepRun) check(ctx context.Context) error {
	b := r.budget()
	switch {
	case b.Stopped != "":
		return errors.New(b.Stopped)
	case b.Attempts <= 0:
		return errors.New("attempts spent")
	case b.Children <= 0:
		return errors.New("child limit reached")
	case b.Depth < 0:
		return errors.New("depth limit reached")
	}
	return upkeepCapacity(ctx)
}
func (r *upkeepRun) intake(ctx context.Context, st *issue.Store) (issue.Filed, error) {
	key := "upkeep:" + r.Target + ":" + r.Latest
	f, err := issue.File(ctx, st, issue.Issue{Source: "upkeep", Kind: issue.KindUpgrade, Reporter: "steward", Priority: r.Priority.Value, Signature: key, Snapshot: key, Text: "Upgrade " + r.Target + " to " + r.Latest})
	r.Root = f.ID
	r.budget().Root = f.ID
	if err != nil {
		return f, errors.Join(err, r.record("stop", err.Error()))
	}
	return f, r.record("intake", f.ID)
}

var errNeedsChange = errors.New("needs-change")

func (r *upkeepRun) failure(ctx context.Context, step string, cause error) error {
	b := r.budget()
	b.Attempts--
	hold := errors.Is(cause, errNeedsChange)
	if !hold {
		b.Until = time.Now().UTC().Add(r.duration("cooldown"))
	}
	if err := r.record(step, cause.Error()); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return r.stop(ctx.Err().Error())
	}
	if b.Depth < 1 || b.Children < 1 {
		return r.stop("finding would exceed depth or children")
	}
	st, err := todo.UserStoreAt(src.Home(), "steward")
	if err != nil {
		return err
	}
	if b.Root == "" {
		if _, err := r.intake(ctx, st); err != nil {
			return err
		}
	}
	key := strings.Join([]string{b.Root, step, cause.Error()}, ":")
	f, err := issue.File(ctx, st, issue.Issue{Source: "upkeep", Reporter: "steward", Kind: issue.KindBug, Ref: "todo:" + b.Root, Signature: key, Text: fmt.Sprintf("%s %s %s: %v", r.Target, r.Latest, step, cause)})
	if f.Created {
		b.Children--
	}
	if err != nil {
		return errors.Join(err, r.record("stop", err.Error()))
	}
	if b.Findings == nil {
		b.Findings = map[string]string{}
	}
	b.Findings[key] = f.ID
	if hold {
		b.Held = f.ID
		step = "needs-change"
	} else {
		step = "finding"
	}
	if err := r.record(step, f.ID); err != nil {
		return err
	}
	if err := r.check(ctx); err != nil {
		return r.stop(err.Error())
	}
	return nil
}

func (r *upkeepRun) work(ctx context.Context, t upkeepTarget, st *issue.Store) error {
	b := r.budget()
	if err := r.refreshChildren(st, b); err != nil {
		return err
	}
	if b.Quarantined {
		return r.record("skip", "quarantined")
	}
	if b.Held != "" {
		it, err := st.Finding(b.Held)
		if err != nil {
			return err
		}
		if it == nil || it.Status != "done" {
			return r.record("skip", "held for "+b.Held)
		}
		b.Held = ""
	}
	if time.Now().Before(b.Until) {
		return r.record("skip", "cooldown")
	}
	if err := r.check(ctx); err != nil {
		return r.stop(err.Error())
	}

	if t.stage == nil {
		return r.record("settle", "detected")
	}
	if err := r.record("preflight", "ready"); err != nil {
		return err
	}
	if err := t.stage(ctx, r); err != nil {
		if errors.Is(err, errUpkeepWait) {
			return r.record("skip", err.Error())
		}
		return errors.Join(err, r.failure(ctx, "stage", err))
	}
	b.Staged = true
	return r.record("stage", "staged")
}

// Resolve the same parent chain for triage and supervision. Only the steward
// store can spend a local upgrade's allowance, even if another store has
// filed the same signature.
func upkeepChildAllowed(ctx context.Context, st *issue.Store, it *issue.Issue) (bool, error) {
	if it.Parent == "" && it.Origin != "feedback:upkeep" {
		return true, nil
	}
	own, err := todo.UserStoreAt(src.Home(), "steward")
	if err != nil {
		return false, err
	}
	if st.Dir() != own.Dir() {
		return true, nil
	}
	root := it
	for root.Parent != "" {
		p, err := st.Finding(root.Parent)
		if err != nil {
			return false, err
		}
		if p == nil || p.Depth >= root.Depth {
			return false, nil
		}
		root = p
	}
	if root.Origin != "feedback:upkeep" {
		return true, nil
	}
	if root == it {
		return false, nil
	} // the mechanical worker owns the upgrade
	last, err := upkeepHistory(nil)
	if err != nil {
		return false, err
	}
	for _, r := range last {
		for _, b := range r.Budgets {
			if b.Root != root.ID {
				continue
			}
			if err := r.refreshChildren(st, b); err != nil {
				return false, err
			}
			if b.Stopped != "" || it.Depth > b.Depth || it.FixFailures >= b.Attempts || b.Children <= 0 {
				return false, nil
			}
			if err := upkeepCapacity(ctx); err != nil {
				return false, nil
			}
			return true, nil
		}
	}
	return false, nil
}

// Include grandchildren created by a leased repair, even after closure.
// A deleted child must never replenish a previously spent allowance.
func (r *upkeepRun) refreshChildren(st *issue.Store, b *upkeepBudget) error {
	rows, err := st.List()
	if err != nil {
		return err
	}
	parents := map[string]string{}
	for _, it := range rows {
		parents[it.ID] = it.Parent
	}
	left := r.count("children")
	for _, parent := range parents {
		for depth := 0; parent != "" && depth < len(rows); depth++ {
			if parent == b.Root {
				left--
				break
			}
			parent = parents[parent]
		}
	}
	b.Children = min(b.Children, max(0, left))
	return nil
}
