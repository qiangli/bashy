package agentos

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/qiangli/yoke/pkg/fleet"
)

func packReserved(name string) bool {
	// Only adapters with the original front door still in charge may move.
	if reason := yokeReason[name]; reason != "" {
		folder, entry, ok := lookupAdaptedVerb(name)
		return reason != "leaves later" || !ok || folder != "yoke" || entry != name
	}
	switch name {
	case "bash", "sh", "bashy", "bashsharp", "shell", "gateway", "identity", "cloudbox", "runner", "bashy-defaults":
		return true
	}
	if _, ok := reservedCommandName(name); ok {
		return true
	}
	if _, ok := registeredLookup(name); ok {
		return true
	}
	if _, ok := lookupShippedTool(name); ok {
		return true
	}
	return isAdaptedVerb(name)
}

var yokeStore = fleet.PackStore{Reserved: packReserved}

func dispatchYoke(ctx context.Context, args []string) int {
	const usage = "bashy yoke status | update VERSION | update --undo"
	var err error
	switch {
	case len(args) == 1 && args[0] == "status":
	case len(args) == 2 && args[0] == "update":
		if args[1] == "--undo" {
			err = yokeStore.Undo()
		} else {
			err = yokeStore.Update(ctx, args[1])
		}
	case len(args) == 0 || len(args) == 1 && (args[0] == "--help" || args[0] == "-h"):
		fmt.Println(usage)
		return 0
	default:
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "bashy yoke:", err)
		return 1
	}
	fmt.Printf("interface %d, minimum pack %s\n", fleet.PackInterface, fleet.PackFloor)
	for i, p := range yokeStore.Packs("") {
		label := []string{"active", "previous"}[i]
		switch {
		case p.Problem != "":
			fmt.Printf("%s %s unavailable: %s\n", label, p.Version, p.Problem)
		case p.Version == "":
			fmt.Println(label, "none")
		default:
			fmt.Printf("%s %s (%d commands) %s\n", label, p.Version, len(p.Names), strings.Join(p.Names, " "))
		}
	}
	return 0
}
