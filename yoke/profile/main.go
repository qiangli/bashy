package main

import (
	"os"

	"github.com/qiangli/bashy/yoke/internal/adapter"
	_ "github.com/qiangli/yoke/pkg/accounts/builtin"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/social"
)

func main() {
	os.Exit(adapter.RunCobra(social.NewProfileCmd(), "bashy profile:", fleet.ExitCode))
}
