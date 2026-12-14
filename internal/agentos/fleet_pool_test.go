package agentos

import "testing"

func TestFleetPoolStatusMount(t *testing.T) {
	cmd, _, err := newFleetCmd().Find([]string{"pool", "status"})
	if err != nil || cmd.Name() != "status" || cmd.Parent().Name() != "pool" {
		t.Fatalf("fleet pool status missing: %v", err)
	}
}
