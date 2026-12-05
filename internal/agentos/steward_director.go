package agentos

import (
	"bytes"
	"context"
	"os"
	"os/exec"
)

// invokeDirectorInboxPass crosses the existing yoke/meet adapter boundary.
// That keeps Bashy's standalone build compatible with its released yoke pin
// while an umbrella delivery carries the new yoke and Bashy commits together.
func invokeDirectorInboxPass(ctx context.Context, reader string) (string, error) {
	cmd := exec.CommandContext(ctx, bashySelfPath(), "meet", "director-pass", "--reader", reader)
	cmd.Env = os.Environ()
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	err := cmd.Run()
	return output.String(), err
}
