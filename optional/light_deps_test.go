package optional_test

import (
	"os/exec"
	"strings"
	"testing"
)

// TestSmallToolsLinkNoHeavyDeps guards S990.2 part 1: tar, tree, stat, atq,
// and atrm must not link fleet, go-git, OpenTelemetry, or the bash/interp
// interpreter package.
func TestSmallToolsLinkNoHeavyDeps(t *testing.T) {
	tools := []string{"./tar", "./tree", "./stat", "./atq", "./atrm"}
	for _, pkg := range tools {
		t.Run(strings.TrimPrefix(pkg, "./"), func(t *testing.T) {
			cmd := exec.Command("go", "list", "-deps", pkg)
			cmd.Env = append(cmd.Environ(), "GOWORK=off")
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("go list -deps %s: %v", pkg, err)
			}
			for _, dep := range strings.Fields(string(out)) {
				switch {
				case dep == "github.com/qiangli/yoke/pkg/fleet",
					strings.HasPrefix(dep, "github.com/qiangli/yoke/pkg/fleet/"):
					t.Errorf("%s links forbidden dep %s", pkg, dep)
				case strings.HasPrefix(dep, "github.com/go-git/"):
					t.Errorf("%s links forbidden dep %s", pkg, dep)
				case strings.HasPrefix(dep, "go.opentelemetry.io/"):
					t.Errorf("%s links forbidden dep %s", pkg, dep)
				case dep == "github.com/qiangli/bash/interp":
					t.Errorf("%s links forbidden dep %s", pkg, dep)
				}
			}
		})
	}
}
