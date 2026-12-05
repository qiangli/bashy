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
