package agentos

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/qiangli/yoke/pkg/userprefs"
)

func prefsCallerGate() error {
	if strings.TrimSpace(os.Getenv(EnvGatewayCap)) != "" {
		caller := strings.TrimSpace(os.Getenv(EnvGatewayCaller))
		if caller == "" {
			caller = "visitor"
		}
		return fmt.Errorf("preferences belong to the computer's owner and cannot be accessed by %s", caller)
	}
	return nil
}

func newPrefsFrontDoorCmd() *cobra.Command {
	return userprefs.NewCmd(prefsCallerGate)
}
