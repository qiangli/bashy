// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"slices"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/fleet"
)

// Sprint 781 B10: `apps` was retired as the hidden plural alias of
// `bashy app` so the apps skill-script (examples/apps) can register
// under it through examples/defaults. `bashy app` keeps its meaning.
func TestAppsVerbIsFreeForRegistration(t *testing.T) {
	if _, ok := verbSynopsis["apps"]; ok {
		t.Errorf("built-in table still lists apps: %q", verbSynopsis["apps"])
	}
	if slices.Contains(hiddenFrontDoorVerbs, "apps") {
		t.Error("apps is still a hidden front-door verb")
	}
	if holder, taken := reservedCommandName("apps"); taken {
		t.Errorf("apps is still reserved by %s", holder)
	}
	if holder, taken := reservedCommandName("app"); !taken {
		t.Error("app should stay reserved (bashy's own web apps)")
	} else if holder == "" {
		t.Error("app reservation should name its holder")
	}
	if got := verbSynopsis["app"]; got == "" {
		t.Error("bashy app lost its synopsis")
	}
	if !slices.Contains(alwaysShimVerbs, "app") {
		t.Error("bashy app lost its bare shim")
	}
}

func TestAppsRegisteredSkillHelp(t *testing.T) {
	ringDir(t)
	writeRecord(t, fleet.Command{
		Name: "apps", Synopsis: "Discover apps and tools from public evidence and a local profile.",
		Exec: []string{"bashy", "--bashsharp", "apps.bsh"}, Effects: []string{"read", "net"},
	})
	entry, ok := lookupEntry("apps")
	if !ok {
		t.Fatal("apps registration was not visible")
	}
	help, err := skillHelp("apps", "Usage: apps discover\nFlags:\n  --json  JSON output\n  --dry-run  Preview\n", entry, "")
	if err != nil || !strings.Contains(help, `description: "Discover apps and tools`) ||
		!strings.Contains(help, "--json=supported") || !strings.Contains(help, "--dry-run=supported") {
		t.Fatalf("registered skill help: %v\n%s", err, help)
	}
}
