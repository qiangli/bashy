package main

import (
	"os"

	"github.com/qiangli/bashy/yoke/internal/adapter"
	_ "github.com/qiangli/yoke/pkg/accounts/builtin"
	"github.com/qiangli/yoke/pkg/contacts"
	"github.com/qiangli/yoke/pkg/fleet"
)

func main() {
	os.Exit(adapter.RunCobra(contacts.NewContactsCmd(), "bashy contacts:", fleet.ExitCode))
}
