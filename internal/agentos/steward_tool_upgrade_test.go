package agentos

import (
	"testing"
	"time"
)

func TestStewardHasDailyToolUpgradeDuty(t *testing.T) {
	for _, duty := range stewardDuties {
		if duty.Name == "tool-upgrade" {
			if duty.Interval != 24*time.Hour {
				t.Fatalf("interval = %s", duty.Interval)
			}
			return
		}
	}
	t.Fatal("tool-upgrade duty is missing")
}
