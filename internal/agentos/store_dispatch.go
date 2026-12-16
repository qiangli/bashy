// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"fmt"
	"os"
	"strings"

	"github.com/qiangli/yoke/pkg/issue"
	"github.com/qiangli/yoke/pkg/todo"
)

// dispatchTodo and dispatchSprint keep the standalone yoke/todo and
// yoke/sprint adapters as the default route, but never let a store operation
// pay for a self-clone and a Go toolchain download (Story 47152899bfdf).
//
// Before this, the first `bashy todo|sprint` in a fresh HOME found no checkout,
// cloned the managed Bashy release source and let the wrapper run
// `go build`, which fetched the toolchain and modules (~58 s, ~1.7 GB, network;
// offline it failed). Both commands are already linked into this binary, so:
//
//   - BASHY_ADAPTER_INPROC=1 (set by a wrapper with no Go sources beside it, the
//     `# bashy-inproc-fallback` path) runs the command in-process;
//   - an active shape slot or a BASHY_ADAPTERS_ROOT override keeps the adapter
//     route exactly as before;
//   - BASHY_OFFLINE=1 or a sealed artifact store runs in-process instead of
//     building a checkout's adapter with a Go that cannot be downloaded;
//   - otherwise the adapter runs. With a checkout it builds from that source as
//     before; without one the embedded wrapper carries the fallback marker, so
//     resolveAdapterScript skips the source fetch and the wrapper re-enters
//     this binary in-process.
func dispatchTodo(invokedAs string, args []string) int {
	cmd, _, err := newTodoCommand().Find(args)
	if err == nil && cmd.Name() == "resolve" {
		return runTodoInproc(args)
	}
	if err == nil && (cmd.Name() == "done" || cmd.Name() == "status") &&
		strings.TrimSpace(os.Getenv(adaptersRootEnv)) == "" && !hasActiveShapeSlot(invokedAs, "todo") {
		return runTodoInproc(args)
	}
	return dispatchStoreVerb("todo", invokedAs, args, runTodoInproc)
}

func dispatchSprint(invokedAs string, args []string) int {
	if len(args) > 0 && args[0] == "drive" {
		return dispatchSprintDrive(args[1:])
	}
	return dispatchStoreVerb("sprint", invokedAs, args, func(args []string) int {
		clearAdapterTrampolineEnv()
		return runSprintDispatch(args, os.Stdout, os.Stderr)
	})
}

func dispatchStoreVerb(entry, invokedAs string, args []string, inproc func([]string) int) int {
	if invokedAs == "" {
		invokedAs = entry
	}
	if os.Getenv(adapterInprocEnv) == "1" {
		return inproc(args)
	}
	if strings.TrimSpace(os.Getenv(adaptersRootEnv)) == "" && !hasActiveShapeSlot(invokedAs, entry) &&
		shouldRunOfflineOrInproc(nil) {
		return inproc(args)
	}
	return runCommandAdapter("yoke", entry, invokedAs, args)
}

// hasActiveShapeSlot reports whether runCommandAdapter would launch a shaped
// slot for this command, so the offline shortcut never bypasses one.
func hasActiveShapeSlot(invokedAs, entry string) bool {
	if certProfile() {
		return false
	}
	for _, name := range uniqueStrings(invokedAs, entry) {
		if active, ok, err := shapeSlotSelect(name); err == nil && ok && active.Path != "" {
			return true
		}
	}
	return false
}

// runTodoInproc mirrors the yoke/todo adapter (adapter.RunCobra with the
// "bashy todo:" prefix and exit 1 on error).
func runTodoInproc(args []string) int {
	clearAdapterTrampolineEnv()
	cmd := newTodoCommand()
	setCobraArgs(cmd, args)
	if err := cmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "bashy todo:", err)
		return 1
	}
	return 0
}

func init() {
	issue.Route = routeFiledIssue
	previous := todo.StoryClosed
	todo.StoryClosed = func(store *issue.Store, item *issue.Issue, verb string) error {
		if previous != nil {
			if err := previous(store, item, verb); err != nil {
				return err
			}
		}
		return replyToIssueReporter(store, item)
	}
}
