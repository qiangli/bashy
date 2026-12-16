package agentos

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/weave"
)

// hygieneDuty is the steward tidying sprints (S914 W3): weave.StewardHygiene
// ends finished sprints and raises the water mark's one upward item; the
// supervise duty reads the same mark to hold new starts.
var hygieneDuty = stewardDuty{Name: "hygiene", Interval: 10 * time.Minute, Timeout: 5 * time.Minute,
	Effects: []string{atlas.EffRead, atlas.EffWrite}}

func stewardHygiene(ctx context.Context, w io.Writer) int {
	now := time.Now().UTC()
	r, err := weave.StewardHygiene(ctx, weave.HygieneOptions{Now: now})
	if err != nil {
		fmt.Fprintln(w, "steward hygiene:", err, "— inspect the board with bashy sprint status and the numbers with bashy otel query marks")
		return 1
	}
	for _, line := range r.Lines {
		fmt.Fprintln(w, line)
	}
	// The hourly line, once in the first pass of each hour.
	if now.Truncate(time.Hour) != now.Add(-hygieneDuty.Interval).Truncate(time.Hour) {
		fmt.Fprintln(w, r.Line())
	}
	return 0
}
