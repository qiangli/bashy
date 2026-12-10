package agentos

import (
	"slices"
	"strings"
	"sync"

	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/fleet"
)

// DeclaredNudgeRow is one entry of the generated nudge table. Rules are no
// longer Go switches: they are declared rows derived from the vocabulary
// (common-options/lens/adapt), and Suggest routes through them. This file is
// the bashy-side projection of the trigger table's hint generation.
type DeclaredNudgeRow struct {
	When    string // human condition
	Match   func(args []string, isBuiltin bool) bool
	Suggest string
}

// declaredNudgeRows is generated from the vocabulary. Failure-path rows fire
// describe common-option alternatives. The caller checks the exit status
// before using any row. Budget: one hint per tool per session.
var declaredNudgeRows = []DeclaredNudgeRow{
	{
		When: "failure: foreign command rejects --json, an adapter covers it",
		Match: func(args []string, _ bool) bool {
			return containsArg(args, "--json") && isForeignCommand(args[0]) && adaptCovers(args, "--json")
		},
		Suggest: "if the command rejected --json, an adapter covers it: try `bashy adapt --json -- CMD`.",
	},
	{
		When: "failure: foreign command rejects --json, no adapter covers it",
		Match: func(args []string, _ bool) bool {
			return containsArg(args, "--json") && isForeignCommand(args[0])
		},
		Suggest: "if the command rejected --json and needs an adapter, `bashy adapter list` shows covered commands (add one with `bashy adapter add`); otherwise run it without --json.",
	},
	{
		When: "failure: foreign command rejects --dry-run, an adapter covers it",
		Match: func(args []string, _ bool) bool {
			return containsArg(args, "--dry-run") && isForeignCommand(args[0]) && adaptCovers(args, "--dry-run")
		},
		Suggest: "if the command rejected --dry-run, an adapter covers a preview for it: try `bashy adapt --dry-run -- CMD`.",
	},
	{
		When: "failure: foreign command rejects --dry-run, no adapter covers it",
		Match: func(args []string, _ bool) bool {
			return containsArg(args, "--dry-run") && isForeignCommand(args[0])
		},
		Suggest: "if the command rejected --dry-run and needs a preview, `bashy adapter list` shows covered commands, or check `bashy help common-options`; otherwise run it without --dry-run.",
	},
	{
		When: "improvisation: python yaml / yq / pdftotext",
		Match: func(args []string, _ bool) bool {
			if args[0] == "python" && containsSubstring(args, "yaml") {
				return true
			}
			if args[0] == "yq" {
				return true
			}
			if args[0] == "pdftotext" || containsSubstring(args, "PyPDF2") || containsSubstring(args, "markitdown") {
				return true
			}
			return false
		},
		Suggest: "for structured data use `lens -f json -t yaml` / `lens -t md` (representation filter) instead of ad-hoc python/yq/pdftotext.",
	},
	{
		When: "improvisation: unzip -l / tar -t",
		Match: func(args []string, _ bool) bool {
			if args[0] == "unzip" && containsArg(args, "-l") {
				return true
			}
			if args[0] == "tar" && containsArg(args, "-t") {
				return true
			}
			return false
		},
		Suggest: "to list any archive/container uniformly, use `lens -t listing FILE` instead of tar -t / unzip -l.",
	},
}

func containsArg(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

func containsSubstring(args []string, sub string) bool {
	for _, a := range args {
		if strings.Contains(a, sub) {
			return true
		}
	}
	return false
}

func isForeignCommand(name string) bool {
	if isBashyExecutable(name) || name == bashySelfPath() {
		return false
	}
	// Bare native verbs and applets own their interfaces. Managed
	// passthroughs and an explicit path to an external tool remain eligible.
	if entry, ok := atlas.Lookup(name); ok {
		return entry.Origin == atlas.OriginExternal
	}
	_, registered := registeredLookup(name)
	return !registered
}

// hintAdapters caches the adapter catalog for hint matching: adapt only
// covers a command when an adapter record matches it, so the hint must not
// promise adapt for commands outside the catalog (todo 348b21cf).
var (
	hintAdaptersOnce sync.Once
	hintAdapters     []fleet.Adapter
)

// adaptCovers reports whether an adapter matches the target argv in args
// (the command words with the common option removed) and declares a mapping
// for option, mirroring adapt.Build's longest-prefix match.
func adaptCovers(args []string, option string) bool {
	target := make([]string, 0, len(args))
	for _, a := range args {
		if a != option {
			target = append(target, a)
		}
	}
	if len(target) == 0 {
		return false
	}
	hintAdaptersOnce.Do(func() {
		rows, _ := fleet.New().Adapters()
		hintAdapters = rows
	})
	var best *fleet.Adapter
	for i := range hintAdapters {
		a := &hintAdapters[i]
		if len(target) < len(a.Match) || !slices.Equal(target[:len(a.Match)], a.Match) {
			continue
		}
		if best == nil || len(a.Match) > len(best.Match) {
			best = a
		}
	}
	if best == nil {
		return false
	}
	switch option {
	case "--json":
		return best.JSON != nil
	case "--dry-run":
		return best.DryRun != nil &&
			(best.PreviewLevel == "local-preview" || best.PreviewLevel == "provider-validated-preview")
	}
	return false
}

// SuggestDeclared returns the first declared-row hint for the given argv, or "".
func SuggestDeclared(args []string, isBuiltin bool) string {
	if len(args) == 0 {
		return ""
	}
	for _, row := range declaredNudgeRows {
		if row.Match(args, isBuiltin) {
			return row.Suggest
		}
	}
	return ""
}
