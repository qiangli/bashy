package agentos

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/shape"
)

func TestShapeStatusAll(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	oldApps, oldLookup, oldOptions, oldActor := shapeRegisteredApps, shapeAppLookup, shapeServiceOptions, shapeAuthoredActor
	t.Cleanup(func() {
		shapeRegisteredApps = oldApps
		shapeAppLookup = oldLookup
		shapeServiceOptions = oldOptions
		shapeAuthoredActor = oldActor
	})
	shapeRegisteredApps = func() ([]fleet.App, []error) {
		return []fleet.App{{Name: "busy", Type: fleet.AppTypeShaped, Shaping: &fleet.AppShaping{Kind: "cli"}}, {Name: "quiet", Type: fleet.AppTypeShaped, Shaping: &fleet.AppShaping{Kind: "cli"}}}, nil
	}
	shapeAppLookup = func(name string) (shape.App, error) {
		return shape.App{Name: name, Shaping: &fleet.AppShaping{Kind: "cli"}}, nil
	}
	shapeServiceOptions = func(string) shape.Options { return shape.Options{Home: home} }
	shapeAuthoredActor = func(string) (string, error) { return "tester", nil }
	svc := shape.Service{App: shape.App{Name: "busy"}, Options: shape.Options{Home: home}}
	dir, err := svc.CandidateDir("principal", "aaaaaaaaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = shape.SaveCandidate(dir, shape.Candidate{ID: "aaaaaaaaaaaaaaaa", App: "busy", Principal: "principal", Request: "show tasks", Status: shape.Requested}); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		cmd := bashyShapeCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs(append([]string{"--user", "principal", "status"}, args...))
		err := cmd.Execute()
		return out.String(), err
	}
	raw, err := run("--all", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var got shape.AllStatus
	if err = json.Unmarshal([]byte(raw), &got); err != nil || len(got.Apps) != 1 || got.Apps[0].App != "busy" || len(got.Apps[0].Candidates) != 1 {
		t.Fatalf("%s %v", raw, err)
	}
	raw, err = run("--all")
	if err != nil || !strings.Contains(raw, "busy: active") || !strings.Contains(raw, "aaaaaaaaaaaaaaaa requested: show tasks") || strings.Contains(raw, "quiet") {
		t.Fatalf("%q %v", raw, err)
	}
	if err = os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	raw, err = run("--all")
	if err != nil || raw != "no shaping in flight\n" {
		t.Fatalf("%q %v", raw, err)
	}
	raw, err = run("--all", "--json")
	if err != nil || !strings.Contains(raw, `"apps": []`) {
		t.Fatalf("%q %v", raw, err)
	}
	shapeAppLookup = func(name string) (shape.App, error) {
		if name == "busy" {
			return shape.App{}, errors.New("invalid app source")
		}
		return shape.App{Name: name, Shaping: &fleet.AppShaping{Kind: "cli"}}, nil
	}
	raw, err = run("--all", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil || len(got.Apps) != 1 ||
		got.Apps[0].App != "busy" || !strings.Contains(got.Apps[0].Error, "bashy shape status "+shellQuote("busy")) {
		t.Fatalf("app lookup failure: %q %v", raw, err)
	}
	for _, args := range [][]string{nil, {"busy", "--all"}, {"--all", "--remote", "remote"}} {
		if _, err = run(args...); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	shapeRegisteredApps = func() ([]fleet.App, []error) { return nil, []error{errors.New("invalid app record")} }
	raw, err = run("--all")
	if err == nil || raw != "" || !strings.Contains(err.Error(), "bashy app list") {
		t.Fatalf("enumeration failure: output %q error %v", raw, err)
	}

}
