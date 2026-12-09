package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// commandFolders are the five folders whose entries are independently built
// commands reached through their Bash# adapters (adapter_dispatch.go). bashy
// normally runs them across the process boundary.
var commandFolders = []string{"optional", "toolchain", "yoke", "custom", "examples"}

// Sprint 808's cold-install starter sentences intentionally link these three
// yoke command entries and their two internal dependencies. Keep this list
// exact so every other command entry still fails the import boundary.
var starterCommandPackages = map[string]bool{
	"github.com/qiangli/bashy/yoke/pkg/inboxcmd":          true,
	"github.com/qiangli/bashy/yoke/pkg/kbcmd":             true,
	"github.com/qiangli/bashy/yoke/pkg/mbcmd":             true,
	"github.com/qiangli/bashy/yoke/internal/commandcobra": true,
	"github.com/qiangli/bashy/yoke/internal/commswire":    true,
	// Sprint 816 T3: the --on-behalf-of flag helper (stdlib and cobra only),
	// shared by core's chat and meet schemas and the yoke chat/meet commands.
	"github.com/qiangli/bashy/yoke/pkg/chatmark": true,
}

func isCommandEntry(pkg string) bool {
	for _, folder := range commandFolders {
		prefix := "github.com/qiangli/bashy/" + folder
		if pkg == prefix || strings.HasPrefix(pkg, prefix+"/") {
			return true
		}
	}
	return false
}

// TestBashyImportBoundary is the link proof for the thin core (P5): the
// cmd/bashy dependency graph, on every release OS and build profile, holds no
// package from a command folder except the explicit Sprint 808 starters.
func TestBashyImportBoundary(t *testing.T) {
	for _, tc := range []struct{ goos, tags string }{
		{"linux", ""},
		{"darwin", ""},
		{"windows", ""},
		{"linux", "bashy_scratch"},
		{"linux", "bashy_engines bashy_obs"},
		{"darwin", "bashy_engines bashy_obs"},
	} {
		t.Run(tc.goos+"/"+strings.ReplaceAll(tc.tags, " ", "+"), func(t *testing.T) {
			cmd := exec.Command("go", "list", "-deps", "-tags", tc.tags, ".")
			cmd.Env = append(os.Environ(), "GOOS="+tc.goos, "GOARCH=amd64", "CGO_ENABLED=0")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("go list -deps: %v\n%s", err, out)
			}
			required := map[string]bool{
				"github.com/qiangli/bashy/internal/agentos": false,
				"github.com/bashsharp/bashsharp/cli":        false,
				"github.com/qiangli/coreutils/cmds/all":     false,
				"github.com/qiangli/bash/interp":            false,
			}
			for _, pkg := range strings.Fields(string(out)) {
				if _, ok := required[pkg]; ok {
					required[pkg] = true
				}
				if isCommandEntry(pkg) && !starterCommandPackages[pkg] {
					t.Errorf("cmd/bashy links command entry package %s", pkg)
				}
			}
			for pkg, seen := range required {
				if !seen {
					t.Errorf("cmd/bashy does not link %s", pkg)
				}
			}
		})
	}
}
