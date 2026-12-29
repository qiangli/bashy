package agentos

import "testing"

func TestFleetPoolStatusMount(t *testing.T) {
	cmd, _, err := newFleetCmd().Find([]string{"pool", "status"})
	if err != nil || cmd.Name() != "status" || cmd.Parent().Name() != "pool" {
		t.Fatalf("fleet pool status missing: %v", err)
	}
}

func TestFleetCatalogMount(t *testing.T) {
	for _, name := range []string{"update", "status"} {
		cmd, _, err := newFleetCmd().Find([]string{name})
		if err != nil || cmd.Name() != name || cmd.Parent().Name() != "fleet" {
			t.Errorf("fleet %s missing: %v", name, err)
		}
	}
}
