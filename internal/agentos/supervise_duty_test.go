package agentos

import (
	"context"
	"fmt"
	"github.com/qiangli/yoke/pkg/agentpool"
	"github.com/qiangli/yoke/pkg/board"
	fleetdispatch "github.com/qiangli/yoke/pkg/dispatch"
	"github.com/qiangli/yoke/pkg/shape/state"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSuperviseDuty(t *testing.T) {
	found := false
	for _, d := range stewardDuties {
		if d.Name == "supervise" {
			found = true
		}
	}
	if !found {
		t.Fatal("no supervise duty")
	}
}

type sandboxSeats struct{ n int }

func (b *sandboxSeats) Start(_ context.Context, a fleetdispatch.Agent) (agentpool.Session, error) {
	b.n++
	return agentpool.Session{ID: fmt.Sprintf("seat-%d", b.n), Agent: a, PID: os.Getpid()}, nil
}
func (*sandboxSeats) Probe(context.Context, agentpool.Session) error { return nil }
func (*sandboxSeats) Stop(context.Context, agentpool.Session) error  { return nil }
func sandboxPool(t *testing.T) *agentpool.Pool {
	p := &agentpool.Pool{Dir: t.TempDir(), Backend: &sandboxSeats{}, Host: agentpool.Host{Measured: true, CPU: 4, DiskBytes: 8 << 30, MemoryBytes: 8 << 30}, Agents: []fleetdispatch.Agent{{Name: "fake", Tool: "fake", Band: 5}}}
	if err := os.WriteFile(filepath.Join(p.Dir, "settings.json"), []byte(`{"yolo":true,"bindings":["fake"],"vendors":{"fake":{"max":3}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

// S895.4: the steward is an unattended caller, so a pool whose settings leave
// approvals off refuses the supervisor seat and the duty fails loudly, naming
// --yolo, instead of leaving a seat at an approval prompt.
func TestSuperviseTickRefusesUnattendedSeatWithoutYolo(t *testing.T) {
	t.Setenv("BASHY_UNATTENDED_AGENT", "1")
	home := t.TempDir()
	if err := state.SetAuto(home, true); err != nil {
		t.Fatal(err)
	}
	p := sandboxPool(t)
	if err := os.WriteFile(filepath.Join(p.Dir, "settings.json"), []byte(`{"bindings":["fake"],"vendors":{"fake":{"max":3}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	b := &board.Board{Sprints: []board.Sprint{{ID: 1, UUID: "yes", Column: "backlog"}}}
	steered := 0
	d := superviseDeps{board: func(context.Context) ([]supervision, error) { return supervisionItems(b), nil }, policy: func() (func(string, bool) (bool, error), error) {
		return func(string, bool) (bool, error) { return true, nil }, nil
	}, pool: func(context.Context) (*agentpool.Pool, error) { return p, nil }, steer: func(string, string) error { steered++; return nil }}
	err := superviseTick(t.Context(), home, d)
	if err == nil || !strings.Contains(err.Error(), "--yolo") || steered != 0 {
		t.Fatalf("want a refusal naming --yolo and no seat steered, got err=%v steered=%d", err, steered)
	}
	if seats, _ := p.Sessions(); len(seats) != 0 {
		t.Fatalf("refusal must start no seat: %+v", seats)
	}
}
func TestSuperviseDutyProposesDispatchWhenAutoOff(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	if err := state.SetAuto(home, false); err != nil {
		t.Fatal(err)
	}
	b := &board.Board{Sprints: []board.Sprint{{ID: 12, UUID: "s12", Column: "backlog"}}}
	p := sandboxPool(t)
	steered := 0
	d := superviseDeps{board: func(context.Context) ([]supervision, error) { return supervisionItems(b), nil }, policy: func() (func(string, bool) (bool, error), error) {
		return func(string, bool) (bool, error) { return true, nil }, nil
	}, pool: func(context.Context) (*agentpool.Pool, error) { return p, nil }, steer: func(string, string) error { steered++; return nil }}
	if err := superviseTick(t.Context(), home, d); err != nil {
		t.Fatal(err)
	}
	if steered != 0 {
		t.Fatalf("supervise steered %d agents while automation is off", steered)
	}
	if seats, _ := p.Sessions(); len(seats) != 0 {
		t.Fatalf("supervise leased seats while off: %+v", seats)
	}
	proposals, err := state.Proposals()
	if err != nil {
		t.Fatal(err)
	}
	if len(proposals) != 1 || proposals[0].Action != "dispatch" || proposals[0].Subject != "supervise sprint 12" {
		t.Fatalf("proposals = %+v", proposals)
	}
}
func TestSuperviseTick(t *testing.T) {
	for _, band := range []int{5, 4} {
		t.Run(fmt.Sprint(band), func(t *testing.T) { testSupervisorBand(t, band) })
	}
}
func testSupervisorBand(t *testing.T, band int) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	if band != 5 {
		if err := os.WriteFile(filepath.Join(home, "approve-rules.yaml"), []byte("supervise: {supervisor_band: 4}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := state.SetAuto(home, false); err != nil {
		t.Fatal(err)
	}
	if err := superviseTick(t.Context(), home, superviseDeps{}); err != nil {
		t.Fatal(err)
	}
	if err := state.SetAuto(home, true); err != nil {
		t.Fatal(err)
	}
	b := &board.Board{Sprints: []board.Sprint{{ID: 1, UUID: "yes", Column: "backlog"}, {ID: 2, UUID: "no", Column: "backlog"}, {ID: 3, UUID: "busy", Column: "doing"}}, Todos: []board.Todo{{ID: "one", Status: "todo"}, {ID: "story", Status: "todo", SprintID: 2}}}
	p := sandboxPool(t)
	var prompts []string
	d := superviseDeps{board: func(context.Context) ([]supervision, error) { return supervisionItems(b), nil }, policy: func() (func(string, bool) (bool, error), error) {
		return func(k string, _ bool) (bool, error) { return k != "sprint:no", nil }, nil
	}, pool: func(context.Context) (*agentpool.Pool, error) { return p, nil }, steer: func(id, msg string) error { prompts = append(prompts, msg); return nil }}
	for range 2 {
		if err := superviseTick(t.Context(), home, d); err != nil {
			t.Fatal(err)
		}
	}
	seats, err := p.Sessions()
	if err != nil || len(seats) != 2 {
		t.Fatal(seats, err)
	}
	for _, seat := range seats {
		if seat.Request == nil || seat.Request.Band != band {
			t.Fatalf("want band %d, got %+v", band, seat.Request)
		}
	}
	if len(prompts) != 2 || !strings.Contains(prompts[0], "sprint:yes") || !strings.Contains(prompts[1], "todo:one") {
		t.Fatal(prompts)
	}
}

// A host whose pool has no seat at the supervisor band is told both fixes.
func TestSuperviseTickNamesTheFixWhenNoSeatMeetsTheBand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	if err := state.SetAuto(home, true); err != nil {
		t.Fatal(err)
	}
	b := &board.Board{Sprints: []board.Sprint{{ID: 1, UUID: "yes", Column: "backlog"}}}
	p := sandboxPool(t)
	p.Agents[0].Band = 4
	var prompts []string
	d := superviseDeps{board: func(context.Context) ([]supervision, error) { return supervisionItems(b), nil }, policy: func() (func(string, bool) (bool, error), error) {
		return func(string, bool) (bool, error) { return true, nil }, nil
	}, pool: func(context.Context) (*agentpool.Pool, error) { return p, nil }, steer: func(id, msg string) error { prompts = append(prompts, msg); return nil }}
	err := superviseTick(t.Context(), home, d)
	if err == nil || len(prompts) != 0 {
		t.Fatalf("leased below the band: %v %v", err, prompts)
	}
	for _, want := range []string{"band L5", "bashy fleet pool bind", "supervise.supervisor_band", "approve-rules.yaml"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error does not name %q: %v", want, err)
		}
	}
}

func TestSupervisorBriefHostFiles(t *testing.T) {
	brief := supervisorBrief(supervision{Sprint: 1}, "seat", 2)
	for _, want := range []string{"directly in ~/", "${BASHY_HOME:-$HOME/.bashy}/handoff/", "bashy mktemp -d", "last reader"} {
		if !strings.Contains(brief, want) {
			t.Errorf("missing host file guidance %q", want)
		}
	}
}
