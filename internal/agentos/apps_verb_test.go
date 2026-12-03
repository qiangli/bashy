// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"slices"
	"testing"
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
