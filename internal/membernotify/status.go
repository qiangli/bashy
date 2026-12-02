// Package membernotify projects pending work from the hosting outpost's stores.
package membernotify

import (
	"cmp"
	"context"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/principal"
	"github.com/qiangli/yoke/pkg/todo"
)

const statusSchema = "bashy.notify.status.v1"

// Item is a subject and a reference to the authoritative record.
type Item struct {
	Kind    string   `json:"kind"`
	Ref     string   `json:"ref"`
	Room    string   `json:"room,omitempty"`
	Seq     int64    `json:"seq,omitempty"`
	State   string   `json:"state"`
	Subject string   `json:"subject"`
	Actions []string `json:"actions"`
}

func (i Item) key() string {
	return i.Kind + ":" + i.Ref + ":" + strconv.FormatInt(i.Seq, 10) + ":" + i.State
}

type status struct {
	SchemaVersion string `json:"schema_version"`
	Pending       []Item `json:"pending"`
}

func snapshot(member string, now time.Time) (status, error) {
	out := status{SchemaVersion: statusSchema, Pending: []Item{}}
	approvals, err := ask.PendingApprovals()
	if err != nil {
		return out, err
	}
	for _, request := range approvals {
		if approvalFor(request, member, now) {
			actions := []string{"open", "deny"}
			if !request.IsNeed() || len(request.Approval.Options) == 0 {
				actions = append(actions, "approve")
			}
			out.Pending = append(out.Pending, Item{
				Kind: "approval", Ref: request.ID, State: "pending",
				Subject: "Approval waiting", Actions: actions,
			})
		}
	}
	rooms, err := meet.Rooms()
	if err != nil {
		return out, err
	}
	for _, room := range rooms {
		if !hasMember(room, member) {
			continue
		}
		directed, other, _, _, err := meet.UnreadRecords(room.ID, member, 0)
		if err != nil {
			return out, err
		}
		records := append(directed, other...)
		slices.SortFunc(records, func(a, b meet.UnreadRecord) int {
			return cmp.Compare(a.Seq, b.Seq)
		})
		retracted := make(map[string]bool)
		for _, r := range records {
			if r.Event.Kind == "retraction" && r.Event.Retracts != "" {
				retracted[r.Event.Retracts] = true
			}
		}
		for _, r := range records {
			if retracted[r.Event.TS.Format(time.RFC3339Nano)] {
				continue
			}
			if item, ok := roomItem(room.ID, member, r); ok {
				out.Pending = append(out.Pending, item)
			}
		}
	}
	personal, err := todo.UserStore(member)
	if err != nil {
		return out, err
	}
	items, err := todo.List(personal, "")
	if err != nil {
		return out, err
	}
	for _, item := range items {
		if todo.IsOpen(item.Status) && (item.Assignee == "" || strings.EqualFold(item.Assignee, member)) {
			out.Pending = append(out.Pending, Item{
				Kind: "task", Ref: item.ID, State: item.Status,
				Subject: "Task " + item.Status, Actions: []string{"open"},
			})
		}
	}
	return out, nil
}

func approvalFor(request ask.Request, member string, now time.Time) bool {
	if !request.Pending(now) || request.Approval == nil {
		return false
	}
	if request.IsNeed() {
		return strings.EqualFold(request.Approval.Need.Human, member) && ask.NeedsHuman(request, now)
	}
	return strings.EqualFold(request.Requester.Principal, member)
}

func hasMember(room meet.RoomSummary, member string) bool {
	return slices.ContainsFunc(room.Members, func(name string) bool { return strings.EqualFold(name, member) })
}

func roomItem(room, member string, record meet.UnreadRecord) (Item, bool) {
	event := record.Event
	switch event.Kind {
	case "message", "human", "turn":
	default:
		return Item{}, false
	}
	item := Item{
		Kind: "room", Ref: room, Room: room, Seq: record.Seq, State: "unread",
		Subject: "New room activity", Actions: []string{"open", "reply"},
	}
	mentioned := strings.EqualFold(event.To, member)
	for _, mention := range principal.Mentions(event.Text) {
		if (mention.Kind == "" || mention.Kind == principal.KindPerson) && strings.EqualFold(mention.Name, member) {
			mentioned = true
			break
		}
	}
	if mentioned {
		item.Kind, item.Subject = "mention", "You were mentioned in a room"
	}
	return item, true
}

func decide(member, id, token, verdict string) error {
	if decoded, err := hex.DecodeString(id); err != nil || len(decoded) != 16 {
		return fmt.Errorf("a full approval ID is required")
	}
	request, err := ask.Load(id)
	if err != nil {
		return err
	}
	if !approvalFor(request, member, time.Now()) {
		return fmt.Errorf("approval is not pending for this member")
	}
	if token == "" {
		return fmt.Errorf("review the approval with notify open and supply its token")
	}
	if verdict == ask.VerdictAllow && request.IsNeed() && len(request.Approval.Options) != 0 {
		return fmt.Errorf("use approve allow --option to choose an answer")
	}
	_, err = ask.Decide(id, ask.Decision{Verdict: verdict, By: member}, ask.DecideOpts{
		Token: token, Via: "notify", Caller: ask.Caller{Human: member},
	})
	return err
}

type roomReply func(context.Context, string, string, string) error

func reply(ctx context.Context, post roomReply, member, room, text string) error {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > 256 || strings.ContainsAny(text, "\r\n\x00") {
		return fmt.Errorf("a quick reply must be one line of 1 to 256 bytes")
	}
	return post(ctx, member, room, text)
}

func postLocal(_ context.Context, member, room, text string) error {
	rooms, err := meet.Rooms()
	if err != nil {
		return err
	}
	for _, candidate := range rooms {
		if candidate.ID != room || !hasMember(candidate, member) {
			continue
		}
		state, _, err := meet.Room(room)
		if err != nil {
			return err
		}
		// PostAs can start the secretary in a recorded room. Use it only
		// for boards and rooms where no secretary can be started.
		if state.Status != "open" {
			return fmt.Errorf("the room is closed")
		}
		if !candidate.Board && (state.SecretaryPending || strings.TrimSpace(state.Secretary) != "") {
			return fmt.Errorf("this room requires the V11 quick-reply backend")
		}
		_, err = meet.PostAs(room, member, meet.AllSeats, text)
		return err
	}
	return fmt.Errorf("no open room for this member")
}
