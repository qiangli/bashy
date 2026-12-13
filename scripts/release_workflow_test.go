package scripts_test

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestReleaseWorkflowContracts(t *testing.T) {
	cases := []struct {
		script string
		tools  []string
	}{
		{"test-bashy-scratch-release.py", []string{"python3"}},
		{"test-release-remote-assets.py", []string{"python3"}},
		{"test-release-signing-status.sh", []string{"bash", "python3"}},
		{"test-release-provenance-cleanup.sh", []string{"bash", "jq"}},
	}
	root := repoRoot(t)
	for _, tc := range cases {
		t.Run(tc.script, func(t *testing.T) {
			for _, tool := range tc.tools {
				if _, err := exec.LookPath(tool); err != nil {
					t.Skipf("%s not on PATH", tool)
				}
			}
			cmd := exec.Command(tc.tools[0], filepath.Join(root, "scripts", tc.script))
			cmd.Dir = root
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%s: %v\n%s", tc.script, err, out)
			}
			t.Logf("%s", out)
		})
	}
}
