package agentos

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/qiangli/yoke/pkg/shape"
)

// stubShapingDelegate is a fake shaping worker: it makes one file change in
// the candidate workspace and reports it, so tests exercise the wish path
// without a shaping agent configured on the host.
type stubShapingDelegate struct {
	agent, view string
	includeTask bool
}

func (d stubShapingDelegate) Delegate(_ context.Context, req shape.DelegateRequest) (shape.DelegateResult, error) {
	path := d.view
	if path == "" {
		path = "public/index.html"
	}
	path = filepath.Join(req.Dir, path)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return shape.DelegateResult{}, err
	}
	greeting := "Hello, Shaping!"
	if d.includeTask {
		greeting += "\n" + req.Task
	}
	err := os.WriteFile(path, []byte(greeting), 0o600)
	return shape.DelegateResult{Agent: d.agent, Output: "COVERED:\n- Changed greeting"}, err
}

// stubShapingAgent points the shaping-agent seams at the fake worker for the
// duration of one test, so the test does not read the host's fleet state.
func stubShapingAgent(t *testing.T) {
	t.Helper()
	oldPref, oldNew := preferredShapingAgent, newShapingDelegate
	t.Cleanup(func() { preferredShapingAgent, newShapingDelegate = oldPref, oldNew })
	preferredShapingAgent = func() string { return "fake:worker" }
	newShapingDelegate = func(agent string) shape.Delegator { return stubShapingDelegate{agent: agent} }
}

// The reserved bashy target resolves without app registration, records a
// defect report with its reproduction/expected/evidence fields, and refuses
// activation.
func TestShapeBashyTargetRecordsDefectReport(t *testing.T) {
	app, err := shapeAppLookup("bashy")
	if err != nil || app.Name != shape.BashyTarget {
		t.Fatalf("lookup bashy = %+v, %v", app, err)
	}
	home := t.TempDir()
	oldOptions, oldRoot := shapeServiceOptions, shapeTrackingRoot
	defer func() { shapeServiceOptions = oldOptions; shapeTrackingRoot = oldRoot }()
	shapeServiceOptions = func(string) shape.Options { return shape.ProductionOptions(home) }
	shapeTrackingRoot = func(string) (string, error) { return filepath.Join(home, "tracking"), nil }
	stubShapingAgent(t)
	r := shapeCLIRequest{Verb: "wish", App: "bashy", User: "principal", Actor: "actor",
		Request: "ollama --help fails", Reproduction: "bashy ollama --help", Expected: "usage, exit 0", Evidence: "exit 1"}
	result, err := executeShapeCLI(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	c := result.(shape.Candidate)
	if c.Status != shape.Reported || c.Reproduction != r.Reproduction || c.Expected != r.Expected || c.Evidence != r.Evidence {
		t.Fatalf("record = %+v", c)
	}
	approve := shapeCLIRequest{Verb: "approve", App: "bashy", ID: c.ID, User: "principal", Actor: "actor"}
	if _, err := executeShapeCLI(context.Background(), approve); !errors.Is(err, shape.ErrBashyActivation) {
		t.Fatalf("approve err = %v, want ErrBashyActivation", err)
	}
}

func TestShapeWishDeclaresDefectReportFlags(t *testing.T) {
	wish, _, err := cobraVerb("shape").Find([]string{"wish"})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"reproduction", "expected", "evidence"} {
		if wish.Flags().Lookup(f) == nil {
			t.Errorf("wish missing --%s", f)
		}
	}
}
