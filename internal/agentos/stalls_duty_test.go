package agentos

import (
	"testing"
	"time"
)

// S914 W2: the stalls duty reads each seat's last output from the workload
// view (W1); the ladder itself is tested in yoke pkg/weave.
func TestStallSeatsFromRoster(t *testing.T) {
	now := time.Now()
	roster := []agentAssignment{
		{Agent: "mgr", Role: "conductor", Sprint: 7, Output: outputNotProducing},
		{Agent: "w1", Role: "worker", Sprint: 7, Output: outputProducing, LastProgress: now},
		{Agent: "w2", Role: "worker", Sprint: 8, Output: outputNotProducing},
	}
	mgr, workers := stallSeats(roster, 7, "mgr")
	if mgr.Agent != "mgr" || mgr.Producing || len(workers) != 1 || workers[0].Agent != "w1" || !workers[0].Producing || !workers[0].LastOutput.Equal(now) {
		t.Fatalf("mgr=%+v workers=%+v", mgr, workers)
	}
	if mgr, _ := stallSeats(nil, 9, "gone"); mgr.Agent != "gone" || mgr.Producing {
		t.Fatalf("a manager with no row must read not producing: %+v", mgr)
	}
	found := false
	for _, d := range stewardDuties {
		found = found || d.Name == "stalls"
	}
	if !found {
		t.Fatal("stalls duty is not in the steward catalog")
	}
}
