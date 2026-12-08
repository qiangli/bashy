package startergate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestStorefrontStarterInputs(t *testing.T) {
	dir := filepath.Join("..", "..", "examples", "storefront")
	s, err := readStarter(filepath.Join(dir, "starter.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if s.SpecDir != "spec" || s.Binary != "storefront" || !filepath.IsLocal(s.ShopData) {
		t.Fatalf("storefront inputs: %+v", s)
	}
	for _, path := range []string{filepath.Join(s.SpecDir, "dag.md"), s.ShopData} {
		if _, err := os.Stat(filepath.Join(dir, path)); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "shaped.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Server struct {
			Main string
			Args []string
		}
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Server.Main != "cmd/server" || !reflect.DeepEqual(manifest.Server.Args, []string{"-addr", "$ADDR", "-data", "$DATA"}) {
		t.Fatalf("shaped server: %+v", manifest.Server)
	}
	if _, err := os.Stat(filepath.Join(dir, manifest.Server.Main, "main.go")); err != nil {
		t.Fatal(err)
	}
}

func TestStorefrontStarterLauncher(t *testing.T) {
	dir, err := filepath.Abs(filepath.Join("..", "..", "examples", "storefront"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := readStarter(filepath.Join(dir, "starter.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	g := &gate{ctx: t.Context(), bin: t.TempDir(), starter: s}
	cmd := g.appBuildCommand(dir)
	want := []string{filepath.Join(g.bin, executable("bashy")), "dag", "-f", filepath.Join("spec", "dag.md"), "build"}
	if cmd.Dir != dir || !reflect.DeepEqual(cmd.Args, want) {
		t.Fatalf("launcher directory %s, arguments %q", cmd.Dir, cmd.Args)
	}
}
