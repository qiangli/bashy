package agentos

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/qiangli/yoke/pkg/fleet"
)

func TestRegisteredScriptGoneEndsWithError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	rec := fleet.Command{Name: "zz-gone", Exec: []string{"bashy", "--bashsharp", filepath.Join(home, "gone.bsh")}}
	for _, args := range [][]string{nil, {"--help"}, {"-h"}} {
		if code := runRegisteredFrontDoor(rec, args); code != 127 {
			t.Errorf("zz-gone %q: exit %d, want 127", args, code)
		}
	}

	// A script whose source checkout moved is still there.
	moved := filepath.Join(home, "src", "github.com", "o", "r")
	for path, body := range map[string]string{
		filepath.Join(moved, "x.bsh"):                   "echo x\n",
		filepath.Join(home, "src", ".relocated", "old"): "github.com/o/r\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(moved, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec.Exec[2] = filepath.Join(home, "src", "old", "x.bsh")
	if registeredScriptGone(rec) {
		t.Error("a relocated script counts as gone")
	}
}
