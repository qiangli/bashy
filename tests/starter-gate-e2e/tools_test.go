package startergate

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/feed/gitstore"
)

func TestGateGitPath(t *testing.T) {
	original := gitstore.Bin
	t.Cleanup(func() { gitstore.Bin = original })
	for _, name := range []string{"", "git", "git.exe", filepath.Join("relative", "git")} {
		t.Run("reject_"+name, func(t *testing.T) {
			gitstore.Bin = func() string { return name }
			path, err := gateGitPath()
			if path != "" || err == nil || !strings.Contains(err.Error(), "bashy git-scm --version") {
				t.Fatalf("expected no executable and an actionable provisioning error, got %q, %v", path, err)
			}
		})
	}
	path := filepath.Join(t.TempDir(), executable("git"))
	gitstore.Bin = func() string { return path }
	if got, err := gateGitPath(); got != path || err != nil {
		t.Fatalf("resolved product Git path changed: got %q, %v", got, err)
	}
}
