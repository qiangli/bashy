package startergate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/mod/modfile"
)

// Extend a private copy of the supplied workspace to include adapter modules.
// The live bashy/yoke selections and all sibling overrides remain authoritative.
func (g *gate) workspaceEnv(t *testing.T) []string {
	cmd := exec.CommandContext(g.ctx, provisionedBashy(t), "go", "env", "GOWORK")
	cmd.Dir = g.root
	if os.Getenv("STARTER_GATE_LOCAL_CLONE") != "" {
		cmd.Env = append(os.Environ(), "BASHY_OFFLINE=1")
	}
	path := strings.TrimSpace(g.must(t, "locate workspace", capture(cmd, nil)))
	if path == "" || path == "off" {
		t.Fatal("run with the umbrella go.work active")
	}
	// The build subprocess changes directory. Keep the module roots and
	// the private workspace on the same physical path through checkout aliases.
	if os.Getenv("STARTER_GATE_MEMBERS") == "1" {
		var err error
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	w, err := modfile.ParseWork(path, data, nil)
	if err != nil {
		t.Fatal(err)
	}
	abs := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(filepath.Dir(path), p)
	}
	uses := append([]*modfile.Use(nil), w.Use...)
	for _, ptr := range uses {
		u := *ptr
		if err = w.DropUse(u.Path); err != nil {
			t.Fatal(err)
		}
		if err = w.AddUse(abs(u.Path), u.ModulePath); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range w.Replace {
		if r.New.Version == "" {
			if err = w.AddReplace(r.Old.Path, r.Old.Version, abs(r.New.Path), ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, dir := range []string{"yoke", "toolchain", "optional"} {
		if dir == "optional" {
			if _, err := os.Stat(filepath.Join(g.root, dir, "go.mod")); err != nil {
				continue
			}
		}
		if err = w.AddUse(filepath.Join(g.root, dir), ""); err != nil {
			t.Fatal(err)
		}
	}
	w.Cleanup()
	// Keep the build workspace out of the ancestor chain of standalone app clones.
	dest := filepath.Join(t.TempDir(), "go.work")
	if err = os.WriteFile(dest, modfile.Format(w.Syntax), 0600); err != nil {
		t.Fatal(err)
	}
	// Source revisions are recorded explicitly above the build. Go's optional
	// VCS stamping would ask Git to trust the host-owned mounted checkout.
	env := append(os.Environ(), "GOWORK="+dest, "CGO_ENABLED=0", "GOFLAGS="+strings.TrimSpace(os.Getenv("GOFLAGS")+" -buildvcs=false"))
	if os.Getenv("STARTER_GATE_LOCAL_CLONE") != "" {
		env = append(env, "BASHY_OFFLINE=1", "GOPROXY=off", "GOSUMDB=off")
	}
	return env
}
