package apps

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDiscover(t *testing.T) {
	bashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Fatal("the apps gate requires an installed bashy")
	}
	python := "python3"
	args := []string{"-B", "-m", "unittest", "-v", "test_discovery"}
	if runtime.GOOS == "windows" {
		if _, err := exec.LookPath("py"); err == nil {
			python = "py"
			args = append([]string{"-3"}, args...)
		}
	}
	if _, err := exec.LookPath(python); err != nil {
		python = "python"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, args...)
	cmd.Env = append(os.Environ(), "APPS_TEST_BASHY="+bashy, "BASHY_HOME="+t.TempDir())
	out, err := cmd.CombinedOutput()
	t.Logf("%s", out)
	if err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverDryRunEntryPoint(t *testing.T) {
	dir := t.TempDir()
	profile := filepath.Join(dir, "my profile.yaml")
	if err := os.WriteFile(profile, []byte("interests: [family calendar]\nname: A Private Name\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bashy", "--bashsharp", "./apps.bsh", "discover",
		"school messages", "--profile", profile, "--max", "4", "--dry-run", "--json")
	cmd.Env = append(os.Environ(), "BASHY_HOME="+dir)
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("apps dry run: %v", err)
	}
	var output struct {
		Queries []struct{ Source, Query string }
	}
	if err := json.Unmarshal(raw, &output); err != nil || len(output.Queries) != 6 {
		t.Fatalf("unexpected query preview: %s (%v)", raw, err)
	}
	if got := output.Queries[0].Query; got != "messaging calendar apps and tools" {
		t.Fatalf("first query = %q", got)
	}
	if strings.Contains(string(raw), "A Private Name") {
		t.Fatal("profile leaked to query preview")
	}
	if _, err := os.Stat(filepath.Join(dir, "apps", "catalog")); !os.IsNotExist(err) {
		t.Fatalf("dry-run touched the catalog: %v", err)
	}
}
