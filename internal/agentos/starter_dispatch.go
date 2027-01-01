package agentos

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/qiangli/bashy/yoke/pkg/kbcmd"
	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/inboxcmd"
	"github.com/qiangli/yoke/pkg/mbcmd"
	"github.com/qiangli/yoke/pkg/src"
)

func starterHelp(args []string) bool {
	return len(args) == 1 && (args[0] == "--help" || args[0] == "-h")
}

func starterAdapter(entry string, args []string) bool {
	switch entry {
	case "kb":
		return starterHelp(args) || len(args) > 0 && (args[0] == "search" || args[0] == "retro")
	case "inbox":
		return len(args) == 0 || starterHelp(args)
	case "mb":
		if starterHelp(args) || len(args) == 2 && args[0] == "send" && starterHelp(args[1:]) {
			return true
		}
		if len(args) < 3 || args[0] != "send" || strings.HasPrefix(args[1], "-") {
			return false
		}
		// The starter uses a positional local recipient. Leave explicit
		// addresses, selectors and alternative flag forms to the adapter.
		for _, arg := range args[2:] {
			if strings.HasPrefix(arg, "-") {
				return false
			}
		}
		_, _, qualified := bus.SplitSeatAddress(bus.NormalizeSeatAddress(args[1]))
		return !qualified
	}
	return false
}

func coldStarterAdapter(entry string) bool {
	if strings.TrimSpace(os.Getenv(adaptersRootEnv)) != "" {
		return false
	}
	if home := src.Home(); home != "" && hasAdapterSource(home) {
		return false
	}
	if len(adapterCandidateRoots()) > 0 {
		return false
	}
	cache := os.Getenv(adapterCacheEnvKey)
	if runtime.GOOS == "windows" {
		home, _ := os.UserHomeDir()
		if export := adapterCacheExport(os.Environ(), true, home); export != "" {
			cache = strings.TrimPrefix(export, adapterCacheEnvKey+"=")
		}
	}
	if cache == "" {
		base := os.Getenv("XDG_CACHE_HOME")
		if base == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return false
			}
			base = filepath.Join(home, ".cache")
		}
		cache = filepath.Join(base, "bashy", "adapters")
	}
	binary := filepath.Join(cache, "yoke", entry)
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	return !isRegularFile(binary)
}

func runStarterAdapter(entry string, args []string) int {
	clearAdapterTrampolineEnv()
	switch entry {
	case "kb":
		return kbcmd.Run(args, os.Stdout, os.Stderr)
	case "inbox":
		return inboxcmd.Run(args, os.Stdout, os.Stderr)
	default:
		return mbcmd.Run(args, os.Stdout, os.Stderr)
	}
}

// These local entry points leave the daily release check to other commands.
// Help can re-enter dispatch in a subprocess to compose the skill format.
func skipStarterUpdate(args []string) bool {
	if len(args) == 0 {
		return false
	}
	if args[0] == "help" || len(args) > 1 && starterHelp(args[1:2]) {
		return true
	}
	switch args[0] {
	case "inspect":
		return len(args) > 1 && args[1] == "context"
	case "claim":
		return true
	case "kb":
		return len(args) > 1 && args[1] == "session-context" || starterAdapter("kb", args[1:])
	case "messages":
		return starterAdapter("mb", args[1:])
	case "todo", "approve":
		return len(args) > 1 && (args[0] == "todo" && args[1] == "add" ||
			args[0] == "approve" && args[1] == "request")
	default:
		return starterAdapter(args[0], args[1:])
	}
}
