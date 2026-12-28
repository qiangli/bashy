//go:build windows

package today

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run against the candidate binary so this covers the shell-to-Go boundary,
// not just the Go runner in isolation.
func TestWindowsTodaySeenNativeProfile(t *testing.T) {
	binary := os.Getenv("BASHY_TEST_BINARY")
	if binary == "" {
		t.Skip("set BASHY_TEST_BINARY to the candidate bashy executable")
	}
	profile := filepath.Join(t.TempDir(), "profile with spaces")
	if err := os.MkdirAll(profile, 0700); err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs(filepath.Join("runner", "engine.bsh"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "--bashsharp", script, "seen")
	excluded := map[string]bool{"HOME": true, "USERPROFILE": true, "BASHY_HOME": true, "XDG_CONFIG_HOME": true}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !excluded[strings.ToUpper(key)] {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "HOME="+profile, "USERPROFILE="+profile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("today seen: %v\n%s", err, out)
	}
	marker := filepath.Join(profile, ".bashy", "apps", "today", "last_seen")
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("native marker: %v", err)
	}
	vol := filepath.VolumeName(profile)
	if len(vol) == 2 && vol[1] == ':' {
		wrong := filepath.Join(vol+`\`, strings.ToLower(vol[:1]), strings.TrimLeft(profile[len(vol):], `\/`), ".bashy", "apps", "today", "last_seen")
		if _, err := os.Stat(wrong); !os.IsNotExist(err) {
			t.Fatalf("unexpected misplaced marker %s: %v", wrong, err)
		}
	}
}
