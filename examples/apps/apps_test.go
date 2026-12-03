package apps

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGoFence(t *testing.T) {
	raw, err := os.ReadFile("apps.bsh")
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(string(raw), "~~~go\n")
	if start < 0 {
		t.Fatal("Go fence missing")
	}
	start += len("~~~go\n")
	end := strings.Index(string(raw[start:]), "\n~~~")
	if end < 0 {
		t.Fatal("Go fence unclosed")
	}
	dir := t.TempDir()
	files := map[string][]byte{"main.go": raw[start : start+end]}
	for _, name := range []string{"testdata/engine_test.go", "go.mod", "go.sum", "sources.yaml", "starters.yaml"} {
		b, e := os.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		if name == "testdata/engine_test.go" {
			name = "engine_test.go"
		}
		files[name] = b
	}
	for name, b := range files {
		if e := os.WriteFile(filepath.Join(dir, name), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "-v", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, e := cmd.CombinedOutput()
	t.Log(string(out))
	if e != nil {
		t.Fatal(e)
	}
}
func TestDryRunEntryPoint(t *testing.T) {
	if _, e := exec.LookPath("bashy"); e != nil {
		t.Skip("bashy binary unavailable")
	}
	dir := t.TempDir()
	profile := filepath.Join(dir, "my profile.yaml")
	if e := os.WriteFile(profile, []byte("interests: [family calendar]\nname: A Private Name\n"), 0600); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bashy", "--bashsharp", "./apps.bsh", "discover", "school messages", "--profile", profile, "--max", "4", "--dry-run", "--json")
	cmd.Env = append(os.Environ(), "BASHY_HOME="+dir, "GOWORK=off")
	raw, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("dry run: %v: %s", e, raw)
	}
	var result struct {
		Queries []struct{ Source, Query string }
	}
	if e = json.Unmarshal(raw, &result); e != nil || len(result.Queries) != 6 {
		t.Fatalf("preview: %s: %v", raw, e)
	}
	if result.Queries[0].Query != "messaging calendar apps and tools" || strings.Contains(string(raw), "A Private Name") {
		t.Fatalf("query privacy/order: %s", raw)
	}
	if _, e = os.Stat(filepath.Join(dir, "apps", "catalog")); !os.IsNotExist(e) {
		t.Fatalf("dry-run wrote cache: %v", e)
	}
	// The gateway places validated positional input after the option terminator.
	cmd = exec.CommandContext(ctx, "bashy", "--bashsharp", "./apps.bsh", "discover", "--max", "4", "--dry-run", "--json", "--", "school messages")
	cmd.Env = append(os.Environ(), "BASHY_HOME="+dir, "GOWORK=off")
	raw, e = cmd.CombinedOutput()
	if e != nil || json.Unmarshal(raw, &result) != nil || len(result.Queries) != 6 {
		t.Fatalf("gateway-style arguments: %v: %s", e, raw)
	}
}
