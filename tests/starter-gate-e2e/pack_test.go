package startergate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/qiangli/bashy/tests/starter-gate-e2e/recipe"
	"gopkg.in/yaml.v3"
)

// This is an input integration check, not a workflow verdict. Both sandbox
// workflows must still execute each named stage and validate its evidence.
func TestRealRunPackInputs(t *testing.T) {
	paths, err := filepath.Glob("starters/*/starter.yaml")
	if err != nil || len(paths) == 0 {
		t.Fatalf("starter data: %v", err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(filepath.Dir(path)), func(t *testing.T) {
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var s starter
			if err := yaml.Unmarshal(b, &s); err != nil {
				t.Fatal(err)
			}
			if s.Pack == "" {
				t.Fatal("starter must identify its real-run pack")
			}
			p, err := recipe.Load(filepath.Join(filepath.Dir(path), s.Pack))
			if err != nil {
				t.Fatal(err)
			}
			if err := p.Unchanged(); err != nil {
				t.Fatal(err)
			}
			t.Logf("input integration only: %d files, digest %s; sandbox workflows NOT_RUN", len(p.Files), p.Digest)
		})
	}
}

func TestBusinessSeatRows(t *testing.T) {
	paths, err := filepath.Glob("starters/*/starter.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var s starter
		if err = yaml.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		p, err := recipe.Load(filepath.Join(filepath.Dir(path), s.Pack))
		if err != nil {
			t.Fatal(err)
		}
		for name, count := range map[string]int{"aoc": 3, "solo": 1, "owner-admin": 2, "visitor-aoc": 4} {
			seats, err := p.Seats(name)
			if err != nil || len(seats) != count {
				t.Fatalf("%s: %v seats=%v", name, err, seats)
			}
		}
	}
}

func TestVisitorSourceDoesNotRepinPriceRows(t *testing.T) {
	paths, _ := filepath.Glob("starters/*/starter.yaml")
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var s starter
		if err := yaml.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		for _, row := range []string{"aoc", "solo", "owner-admin", "visitor-aoc"} {
			p, err := recipe.Load(filepath.Join(filepath.Dir(path), s.Pack))
			if err != nil {
				t.Fatal(err)
			}
			base := p.Source
			if err := p.SelectSource(row); err != nil {
				t.Fatal(err)
			}
			if row == "visitor-aoc" {
				if p.Source.SpecVersion != "0.4.0" || p.Source.Question == "" || p.Source.ReferenceCommit != base.ReferenceCommit || p.Source.SpecCommit == base.SpecCommit {
					t.Fatalf("invalid visitor source: %+v", p.Source)
				}
			} else if p.Source.SpecVersion != "0.3.0" || p.Source.SpecCommit != base.SpecCommit {
				t.Fatalf("price row %s repinned", row)
			}
			if err := p.Unchanged(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestRecipeSeatRouting(t *testing.T) {
	for _, tc := range []struct {
		name          string
		roles         []string
		asker, shaper string
		solo          bool
	}{
		{"solo", []string{"owner"}, "c", "c", true},
		{"owner-admin", []string{"owner", "admin"}, "a", "c", false},
		{"aoc", []string{"owner", "admin", "contractor"}, "a", "b", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &gate{recipeName: tc.name, row: map[string]recipe.Seat{}}
			for _, role := range tc.roles {
				g.row[role] = recipe.Seat{}
			}
			if g.askingSeat() != tc.asker || g.shapingSeat() != tc.shaper || g.soloRecipe() != tc.solo {
				t.Fatalf("routing: asker=%s shaper=%s solo=%v", g.askingSeat(), g.shapingSeat(), g.soloRecipe())
			}
		})
	}
}
