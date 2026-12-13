package agentos

import (
	"testing"

	"github.com/qiangli/yoke/pkg/sdlc"
)

// The repo's PR lane config loads and validates as the lane reads it (b53c7ce9).
func TestRepoPRLaneConfig(t *testing.T) {
	cfg, err := sdlc.LoadConfig("../../.bashy/sdlc.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := sdlc.ValidatePRConfig(cfg.PullRequests); err != nil {
		t.Fatal(err)
	}
	if cfg.Intake.Kind != sdlc.IntakeKindPullRequest || cfg.Intake.Repository != "qiangli/bashy" {
		t.Fatalf("intake = %+v", cfg.Intake)
	}
}
