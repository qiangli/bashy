package agentos

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/weave"
)

// stallsDuty is the steward acting on stalls (S914 W2): the decision logic
// is weave.StewardStalls; this duty feeds it each seat's last output from
// the agent workload view (W1) and sends the one line upward to the host's
// person.
var stallsDuty = stewardDuty{Name: "stalls", Interval: 10 * time.Minute, Timeout: 5 * time.Minute,
	Effects: []string{atlas.EffRead, atlas.EffWrite, atlas.EffNet}}

func stewardStalls(ctx context.Context, w io.Writer) int {
	roster, err := reconciledAgentRoster()
	if err != nil {
		fmt.Fprintln(w, "steward stalls:", err, "— inspect the workload view with bashy agent --all")
		return 1
	}
	now := time.Now().UTC()
	upward := func(body string) error {
		_, err := bus.Send(bus.SendRequest{From: "steward", To: meet.HostHuman(), Topic: "stalls", Body: body})
		return err
	}
	r, err := weave.StewardStalls(ctx, weave.StewardStallOptions{
		Now: now,
		Seats: func(sprint int64, manager string) (weave.StallSeat, []weave.StallSeat) {
			return stallSeats(roster, sprint, manager)
		},
		Upward: upward,
	})
	if err != nil {
		fmt.Fprintln(w, "steward stalls:", err)
		return 1
	}
	for _, line := range r.Lines {
		fmt.Fprintln(w, line)
	}
	// The hourly line, once in the first pass of each hour.
	if now.Truncate(time.Hour) != now.Add(-stallsDuty.Interval).Truncate(time.Hour) {
		line, err := weave.HourlyStallLine(now)
		if err != nil {
			fmt.Fprintln(w, "steward stalls: hourly line:", err)
			return 1
		}
		fmt.Fprintln(w, line)
		if !strings.HasSuffix(line, "found 0, acted on 0, reaped 0") {
			if err := upward(line); err != nil {
				fmt.Fprintln(w, "steward stalls: hourly line not sent:", err)
			}
		}
	}
	return 0
}

// stallSeats reads one sprint's manager and workers from the roster. A seat
// with no row has produced nothing the view can see.
func stallSeats(roster []agentAssignment, sprint int64, manager string) (weave.StallSeat, []weave.StallSeat) {
	mgr := weave.StallSeat{Agent: manager}
	var workers []weave.StallSeat
	for _, a := range roster {
		if a.Sprint != sprint {
			continue
		}
		seat := weave.StallSeat{Agent: a.Agent, Producing: a.Output == outputProducing, LastOutput: a.LastProgress}
		switch {
		case a.Role == "conductor" && a.Agent == manager:
			mgr = seat
		case a.Role == "worker":
			workers = append(workers, seat)
		}
	}
	return mgr, workers
}
