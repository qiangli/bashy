package agentos

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/execlog"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/shape/verify"
	"github.com/qiangli/yoke/pkg/src"
	"github.com/qiangli/yoke/pkg/webconsole"
)

type noGenieRecheck struct{ t *testing.T }

func (r noGenieRecheck) RunCheck(context.Context, verify.CheckRun) (verify.Outcome, error) {
	r.t.Fatal("undo re-ran checks despite verified same-schema base")
	return verify.Outcome{}, nil
}

// The gate sets BASHY_SHAPE_RUNNER to the exact candidate binary. The
// small unit lane fakes only the interpreter running the checks.
func TestGenieTodayRealLane(t *testing.T) {
	for _, retire := range []bool{false, true} {
		t.Run(map[bool]string{false: "undo", true: "retire"}[retire], func(t *testing.T) { testGenieToday(t, retire) })
	}
}
func testGenieToday(t *testing.T, retire bool) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_APPS_DIR", filepath.Join(home, "registry", "apps"))
	t.Setenv("BASHY_APPS_PATH", "")
	t.Setenv("BASHY_OFFLINE", "1")
	t.Setenv("BASHY_EXECHIST", "")
	const owner = "alice"
	catalog := fleet.WithRoot(filepath.Join(home, "registry"))
	for _, cmd := range fleet.NewAppCmds(catalog, fleet.WithAppValidate(webconsole.ValidateRegisteredApp)) {
		if cmd.Name() != "add" {
			continue
		}
		cmd.SetOut(io.Discard)
		cmd.SetArgs([]string{"today", "--type", "shaped", "--source", todayTree(t, "shaped.json", "site.json", "app.mod", "cmd/server/main.go", "cmd/server/index.html", "cmd/server/view.json", "contract.bsh", "checks/go.bsh")})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
	}
	if os.Getenv("BASHY_SHAPE_RUNNER") == "" {
		t.Log("fixture check runner")
		old := shapeServiceOptions
		defer func() { shapeServiceOptions = old }()
		shapeServiceOptions = func(string) shape.Options {
			opts := shape.ProductionOptions(home)
			opts.Verifier = shape.ProductionVerifier{Home: home, Runner: passingCheckRunner{}}
			return opts
		}
	} else {
		t.Log("running starter lint and Today build checks with candidate binary")
	}
	writer := execlog.Open(execlog.DefaultRoot())
	defer writer.Close()
	for range 3 {
		code := 0
		if err := writer.Append(execlog.Record{Cmd: "today", Exit: &code, Observed: true}, execlog.Scrub(nil, []string{"today", "--json"}, "", execlog.TemplateOpts{}), "fixture"); err != nil {
			t.Fatal(err)
		}
	}
	d := liveGenieDeps()
	d.budget = func(_ context.Context, _ time.Time, apps []string) ([]string, error) { return apps, nil }
	tick := func() {
		t.Helper()
		if err := genieTick(t.Context(), home, owner, time.Now(), d); err != nil {
			t.Fatal(err)
		}
	}
	tick()
	store, err := state.OpenAt(home, "today", owner)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Read()
	if err != nil || got.Genie == nil || len(got.Notices) != 1 || !strings.Contains(got.Notices[0].Message, "opened Today 3 times") {
		log, _ := state.ReadAutoLog(home)
		t.Fatalf("state %+v error %v log %+v", got, err, log)
	}
	if notices, e := src.Notices(home, "today", owner); e != nil || len(notices) != 0 {
		t.Fatal("dormant notice escaped into offers", notices, e)
	}
	if retire {
		t.Setenv("BASHY_GENIE_OPENS", "2")
		for i := 0; i < 2; i++ {
			n, e := state.GenieAccess(home, "today", owner, "open", "")
			if e != nil || (n != nil) != (i == 0) {
				t.Fatal(n, e)
			}
			tick()
			st, e := store.Read()
			if e != nil || (st.Genie == nil) != (i == 1) {
				t.Fatal(i, st, e)
			}
		}
		after, e := store.Read()
		if e != nil || after.ActiveRevision != got.LastKnownGood || len(after.Notices) > 0 || after.Lessons["today-compact"] != -1 {
			t.Fatal(after, e)
		}
		out, e := runShapeAuto(t, "log")
		if e != nil || !strings.Contains(out, "retired=1") {
			t.Fatal(out, e)
		}
		return
	}
	undo, err := src.UndoSealed(t.Context(), home, "today", owner, src.RestoreSealedOptions{Runner: noGenieRecheck{t}})
	if err != nil || undo.Revision != got.LastKnownGood || undo.RevertNS <= 0 {
		t.Fatalf("%+v %v", undo, err)
	}
	t.Logf("reverted in %d ns", undo.RevertNS)
	tick()
	after, err := store.Read()
	if err != nil || after.Genie != nil || after.ActiveRevision != undo.Revision || after.Lessons["today-compact"] >= 0 {
		t.Fatalf("re-proposed: %+v %v", after, err)
	}
}
