package agentos

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/qiangli/bash/interp"
	"github.com/qiangli/yoke/pkg/fleet"
)

// packReserved names what no pack may bring. A command that the person
// registered is not here: it wins for its own name and the rest installs.
func packReserved(name string) bool {
	// Only adapters with the original front door still in charge may move.
	if reason := yokeReason[name]; reason != "" {
		folder, entry, ok := lookupAdaptedVerb(name)
		return reason != "leaves later" || !ok || folder != "yoke" || entry != name
	}
	switch name {
	case "bash", "sh", "bashy", "bashsharp", "shell", "help", "gateway", "identity", "cloudbox", "runner", "bashy-defaults":
		return true
	}
	if _, ok := reservedCommandName(name); ok {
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
			fmt.Printf("%s %s (%d commands)", label, p.Version, len(p.Names))
			if len(p.Names) > 0 {
				fmt.Print(" ", strings.Join(p.Names, " "))
			}
			fmt.Println()
		}
	}
	return 0
}

// Only names new to this bashy need a catalog row. Existing verbs retain
// their identity, policy, aliases and help on the original front door.
func packNames() []string {
	var names []string
	p := yokeStore.Packs("*")[0]
	if p.Problem == "" {
		for _, name := range p.Names {
			if !packTaken(name) {
				names = append(names, name)
			}
		}
	}
	return names
}

// packTaken reports whether a pack name belongs to somebody else by now: to
// bashy itself or to a command the person registered.
func packTaken(name string) bool {
	if yokeReason[name] != "" || packReserved(name) {
		return true
	}
	_, registered := registeredLookup(name)
	return registered
}

func packCommand(name string) (version string, active bool) {
	version, active = yokeStore.CommandVersion(name)
	if version != "" && packTaken(name) {
		return "", false
	}
	return version, active
}

func packOnly(name string) bool {
	_, active := packCommand(name)
	return active
}

func missingPack(name, version string) string {
	return fmt.Sprintf("bashy %s: pack unavailable; run bashy yoke update %s\n", name, version)
}

// The interpreter has already resolved aliases, functions and builtins.
// Preserve the live shell PATH and pass literal argv through the remaining
// containment and limit handlers to the same executable as a normal shim.
func packHandler(next interp.ExecHandlerFunc) interp.ExecHandlerFunc {
	return func(ctx context.Context, args []string) error {
		if version, _ := packCommand(args[0]); version != "" {
			hc := interp.HandlerCtx(ctx)
			if _, err := interp.LookPathDir(hc.Dir, hc.Env, args[0]); err != nil {
				return next(ctx, append([]string{bashySelfPath()}, args...))
			}
		}
		return next(ctx, args)
	}
}

// Called only inside the observed front door, after the per-verb gates
// and shape slot. A failed start may fall back. Never retry a child that
// actually ran, even on a nonzero exit.
func runPack(entry, invoked string, args []string, d delegation, parent string, only bool) (int, bool) {
	packs := yokeStore.Packs(entry)
	var failure, repair string
	for i, p := range packs {
		if p.Problem != "" {
			if failure == "" {
				failure = p.Problem
				repair = p.Version
			}
			continue
		}
		if p.Program == "" {
			continue
		}
		if !frontDoorObserving.Load() {
			fmt.Fprintf(os.Stderr, "bashy %s: pack requires the guarded front door\n", invoked)
			return 126, true
		}
		if _, _, err := GatewayCapFromEnv(nil); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 126, true
		}
		self, err := os.Executable()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 126, true
		}
		env := setEnv(appendAdapterEnv(os.Environ(), invoked, false), "BASHY_EXE", self)
		if parent != "" {
			env = setEnv(env, "BASHY_STAGE_TRACEPARENT", parent)
		}
		cmd := exec.Command(p.Program, append([]string{entry}, args...)...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		cmd.Env = d.env(env)
		if err := cmd.Start(); err != nil {
			if failure == "" {
				failure = err.Error()
				repair = p.Version
			}
			continue
		}
		if i == 1 {
			fmt.Fprintf(os.Stderr, "bashy %s: falling back to previous pack %s\n", invoked, p.Version)
		}
		if err := cmd.Wait(); err != nil {
			return childErrorStatus(err), true
		}
		return 0, true
	}
	if only {
		if repair == "" {
			repair = fleet.PackFloor
		}
		fmt.Fprintf(os.Stderr, "bashy %s: pack unavailable (%s); run bashy yoke update %s\n", invoked, failure, repair)
		return 127, true
	}
	if failure != "" {
		fmt.Fprintf(os.Stderr, "bashy %s: %s; falling back to built-in\n", invoked, failure)
	}
	return 0, false
}
