package agentos

import (
	"fmt"
	"strings"

	"github.com/qiangli/yoke/pkg/agentpool"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/board"
	"github.com/qiangli/yoke/pkg/todo"
)

type rootBudget struct {
	cards    map[string]bool
	reserved int
}

func (s supervision) finding() bool {
	t := s.todo
	return t != nil && (t.Feedback || t.Parent != "" || t.Depth != 0 || t.Triage != "" || t.FixFailures != 0)
}

func (s supervision) canFix(l ask.SupervisionLimits) bool {
	t := s.todo
	return l.AllowsKind(t.Kind) && t.Triage == "fix" && todo.PriorityRank(t.Priority) <= todo.PriorityRank(l.Priority) &&
		t.Depth <= l.MaxDepth && t.FixFailures < l.Failures && s.budget != nil && len(s.budget.cards)+s.budget.reserved < l.RootSprints
}

// Count a card once whether it is linked by story, --spec todo:ID, or both.
// Keep completed descendants in the count and resolve parents in their own store.
func indexFixes(items []supervision, cards []board.Sprint) {
	type key struct{ repo, id string }
	byID := map[key]*supervision{}
	byNumber := map[int64]string{}
	specs := map[string][]string{}
	open := map[string]bool{}
	for _, c := range cards {
		byNumber[c.ID] = c.UUID
		if strings.HasPrefix(c.SpecRef, "todo:") {
			if c.Column != "done" {
				open[c.SpecRef] = true
			}
			specs[c.SpecRef] = append(specs[c.SpecRef], c.UUID)
		}
	}
	for i := range items {
		s := &items[i]
		if s.todo != nil {
			byID[key{s.Repo, s.todo.ID}] = s
		}
	}

	blocked := map[string]bool{}
	for _, s := range byID {
		t := s.todo
		ids := specs[s.Item]
		if t.SprintUUID != "" {
			ids = append(ids, t.SprintUUID)
		} else if t.SprintID != 0 {
			id := byNumber[t.SprintID]
			if id == "" {
				id = fmt.Sprint(t.SprintID)
			}
			ids = append(ids, id)
		}
		s.linked = open[s.Item] || t.SprintID != 0 || t.SprintUUID != ""
		if s.finding() {
			for _, id := range ids {
				blocked["sprint:"+id] = true
			}
			if s.linked {
				s.ready = false
			}
		}
		root := s
		for root != nil && root.todo.Parent != "" {
			parent := byID[key{s.Repo, root.todo.Parent}]
			if parent == nil || parent.todo.Depth < 0 || parent.todo.Depth != root.todo.Depth-1 {
				root = nil
				break
			}
			root = parent
		}
		if root == nil || root.todo.Depth != 0 {
			continue
		}
		if root.budget == nil {
			root.budget = &rootBudget{cards: map[string]bool{}}
		}
		s.budget = root.budget
		for _, id := range ids {
			s.budget.cards[id] = true
		}

	}
	for i := range items {
		if blocked[items[i].Item] {
			items[i].ready = false
		}
	}
}

// A leased supervisor may not have created its sprint yet.
func reserveSupervisors(items []supervision, sessions []agentpool.Session) {
	for _, x := range sessions {
		if x.Lease == "" || x.Request == nil || x.Request.Role != "supervisor" {
			continue
		}
		for i := range items {
			s := &items[i]
			if s.Item == x.Request.Item && s.Repo == x.Request.Repo && s.budget != nil {
				if !s.linked {
					s.budget.reserved++
				}
				s.ready = false
			}
		}
	}
}

func askFixRetry(item string, n int) error {
	key := "fix-retry:" + item
	if _, err := ask.Find("key:" + key); err == nil {
		return nil
	}
	_, err := ask.RaiseNeed(ask.NeedSpec{Kind: ask.NeedApproval, At: "owner", Key: key, Refs: []string{item},
		Title:   fmt.Sprintf("Retry %s after %d failed fixes?", item, n),
		Options: []ask.ApprovalOption{{ID: "yes", Name: "Go"}, {ID: "no", Name: "No-go"}}, Recommend: "no", Default: "no", CheckQuestion: true})
	return err
}
