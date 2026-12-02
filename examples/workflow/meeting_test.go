package workflow

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Exercise the exact embedded body with local fake meet/gateway/form commands.
// No service, model, container or product rebuild is needed for this gate.
func TestMeetingStandIn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", filepath.Join(moduleRoot(t), "examples", "workflow", "meeting_test.py"))
	out, err := cmd.CombinedOutput()
	t.Log(string(out))
	if err != nil {
		t.Fatal(err)
	}
}

func TestMeetingFrontDoor(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", filepath.Join(moduleRoot(t), "examples", "workflow", "meeting_test.py"), "MeetingTest.test_two_meetings_and_human_edited_send")
	cmd.Env = append(os.Environ(), "MEETING_TEST_BASHY="+bashyBin(t))
	out, err := cmd.CombinedOutput()
	t.Log(string(out))
	if err != nil {
		t.Fatal(err)
	}
}
