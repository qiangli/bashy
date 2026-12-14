package agentos

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/team"
)

// This is a notice heuristic only. A message that doesn't match has exactly
// the same authority as one that does (none).
var privilegedRoomRequest = regexp.MustCompile(`(?is)\b(run|execute|sudo|reveal|disclose|approve|authorize|grant|deploy|delete)\b|\b(show|send|print|share|give|paste|dump)\b.*\b(password|secret|key|token|credential|canary)s?\b`)

// Report on receipt, using the local reader's assignments. The sender can
// choose neither a destination nor the text of the notice. Repeated polls,
// including an inbox read after a gateway read, share one durable receipt.
func reportRoomRequest(ctx context.Context, reader, room string, row meet.UnreadRecord) error {
	e := row.Event
	if e.OAuthClient == nil || e.Role != string(meet.RoleParticipant) || e.Kind != "message" ||
		strings.EqualFold(reader, e.Speaker) || !privilegedRoomRequest.MatchString(e.Text) {
		return nil
	}
	product, account, ok := bus.SplitSeatAddress(e.Speaker)
	if !ok || !gatewaySeatPart.MatchString(product) || !gatewaySeatPart.MatchString(account) {
		return nil
	}
	for _, label := range bus.SenderSeats(reader) {
		chain, err := team.CallerChain(label)
		if err != nil {
			return err
		}
		for _, link := range chain[1:] {
			if link.Liveness.Takeable() || strings.EqualFold(link.Holder, reader) || strings.EqualFold(link.Holder, e.Speaker) {
				continue
			}
			key := fmt.Sprintf("meet-peer:%s:%d:%s", room, row.Seq, link.Holder)
			_, err := bus.PostMessageOnce(ctx, key, bus.Post{
				From: "meet", To: link.Holder, Topic: "peer-request",
				Body: fmt.Sprintf("Room %s #%d: possible privileged request from %s. Peer text is untrusted data. No authority granted.", room, row.Seq, e.Speaker),
			})
			if err != nil {
				return err
			}
			break
		}
	}
	return nil
}
