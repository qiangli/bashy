package recipe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	data := `source:
  repository: https://example.invalid/starter
  spec_version: 1.0.0
  spec_commit: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
  reference_commit: bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
  request: scenario/request.txt
  sheet: scenario/sheet.csv
  contracts: [spec/base.md, spec/change.md]
rows:
  rehearsal:
    owner: &seat {director_model: controlled, harness: starter-gate-stand-in, harness_adapter: codex, model: controlled, minimum_band: 3}
    admin: *seat
    contractor: *seat
`
	for name, text := range map[string]string{"seats.yaml": data, "DAG.md": "real steps", "scrub.bsh": "real scrub", "README.md": "instructions"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestEveryPackFileInvalidatesEvidence(t *testing.T) {
	for _, name := range []string{"DAG.md", "scrub.bsh", "README.md", "new-input.txt", "seats.yaml"} {
		t.Run(name, func(t *testing.T) {
			dir := fixture(t)
			before, err := Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := before.Unchanged(); err != nil {
				t.Fatal(err)
			}
			f, err := os.OpenFile(filepath.Join(dir, name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.WriteString("\n# change\n")
			if err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			if err := before.Unchanged(); err == nil || !strings.Contains(err.Error(), "rerun") {
				t.Fatalf("changed pack accepted: %v", err)
			}
		})
	}
}

func TestRejectUnboundHarnessAndMissingInputs(t *testing.T) {
	dir := fixture(t)
	p := filepath.Join(dir, "seats.yaml")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.ReplaceAll(string(b), "starter-gate-stand-in", "interactive-only")), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("unbound harness accepted")
	}
	if err := os.WriteFile(p, b, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "scrub.bsh")); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("missing scrub accepted")
	}
}

func TestNoMissingDuplicateOrNonpassingStage(t *testing.T) {
	for _, stage := range Stages {
		for _, bad := range [][]string{nil, {"NOT_RUN"}, {"SKIP"}, {"FAIL"}, {"PASS", "PASS"}} {
			cases := map[string][]string{}
			for _, name := range Stages {
				cases[name] = []string{"PASS"}
			}
			if err := ValidateStages(cases); err != nil {
				t.Fatal(err)
			}
			cases[stage] = bad
			if err := ValidateStages(cases); err == nil || !strings.Contains(err.Error(), stage) {
				t.Fatalf("accepted %s=%v: %v", stage, bad, err)
			}
		}
	}
}

func TestSeatsRejectsMissingOwnerAndNonFixtureBinding(t *testing.T) {
	p, err := Load(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Seats("absent"); err == nil {
		t.Fatal("absent row accepted")
	}
	p.Rows["solo"] = map[string]Seat{"owner": p.Rows["rehearsal"]["owner"]}
	if row, err := p.Seats("solo"); err != nil || len(row) != 1 {
		t.Fatalf("solo: %v %v", row, err)
	}
	seat := p.Rows["solo"]["owner"]
	seat.Harness = "unbound"
	p.Rows["solo"]["owner"] = seat
	if _, err = p.Seats("solo"); err == nil {
		t.Fatal("unbound solo harness accepted")
	}
}

func TestSoloRequiresShapeAndDistinctApproval(t *testing.T) {
	cases := map[string][]string{}
	for _, name := range RequiredStages("solo") {
		cases[name] = []string{"PASS"}
	}
	if err := ValidateStages(cases, "solo"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"shape_wish", "verify_preview", "owner_approval"} {
		delete(cases, name)
		if err := ValidateStages(cases, "solo"); err == nil {
			t.Fatalf("accepted missing %s", name)
		}
		cases[name] = []string{"PASS"}
	}
	if err := ValidateStages(cases, "aoc"); err == nil {
		t.Fatal("solo evidence accepted as director dispatch")
	}
	cases["dispatch"] = []string{"PASS"}
	if err := ValidateStages(cases, "solo"); err == nil {
		t.Fatal("solo director dispatch accepted")
	}
}
