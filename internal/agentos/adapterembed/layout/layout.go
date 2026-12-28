// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Package layout defines the adapter mirror's contents independently of its
// generated files so the sync tool can rebuild the mirror from scratch.
package layout

import (
	"path"
	"regexp"
	"strings"
)

// BundledExamples lists the twelve apps that stay inside bashy under bundled/.
var BundledExamples = map[string]bool{
	"apps":            true,
	"board":           true,
	"defaults":        true,
	"desk":            true,
	"outpost-check":   true,
	"outpost-profile": true,
	"self-heal":       true,
	"shape-lint":      true,
	"source":          true,
	"today":           true,
	"toolbox":         true,
	"tray":            true,
	"wakeup":          true,
}

// ResolveBundledPath maps a legacy examples/<bundled>/... path to
// bundled/<bundled>/..., and a legacy optional/<moved>/... path to
// yoke/<moved>/.... Other paths are returned unchanged.
func ResolveBundledPath(relSlash string) string {
	rel := strings.TrimPrefix(relSlash, "./")
	if rest, ok := strings.CutPrefix(rel, "examples/"); ok {
		name, _, _ := strings.Cut(rest, "/")
		if BundledExamples[name] {
			return "bundled/" + rest
		}
		return relSlash
	}
	if rest, ok := strings.CutPrefix(rel, "optional/"); ok {
		name, _, _ := strings.Cut(rest, "/")
		if MovedOptionalToYoke[name] {
			return "yoke/" + rest
		}
	}
	return relSlash
}

// MovedOptionalToYoke lists the 14 adapters moved from optional/ to yoke/
// in Sprint 990 (S990.3 step b).
var MovedOptionalToYoke = map[string]bool{
	"agent-cli":   true,
	"agy":         true,
	"aider":       true,
	"claude":      true,
	"codex":       true,
	"copilot":     true,
	"dsh":         true,
	"govulncheck": true,
	"grok":        true,
	"muse":        true,
	"opencode":    true,
	"otel":        true,
	"podman":      true,
	"zcode":       true,
}

// Folders lists the top-level adapter trees embedded in FS.
var Folders = []string{"toolchain", "yoke", "bundled"}

// ExtraExampleScripts lists adapter/helper .bsh scripts under bundled/ or
// examples/ whose filenames do not match their immediate parent directory name.
var ExtraExampleScripts = map[string]bool{
	"bundled/defaults/bashy-defaults.bsh":                  true,
	"bundled/desk/kit/outpost.bsh":                         true,
	"examples/circle-storage/fix-hub-storage.bsh":          true,
	"examples/circle-storage/fix-recipient-membership.bsh": true,
	"examples/defaults/bashy-defaults.bsh":                 true,
	"examples/desk/kit/outpost.bsh":                        true,
	"examples/transcribe/adapters/transcribe-adapter.bsh":  true,
}

// IsShippedRegisterScript reports whether relSlash is a shipped tool's own
// registration script: `bundled/<app>/register.sh` or `examples/<app>/register.sh`,
// at any depth, except a test fixture. These travel in the bundle as DATA
// (never run from the mirror) so the front door can derive the index of shipped
// tool names from them (internal/agentos/shipped.go) without a hand-kept second list.
func IsShippedRegisterScript(relSlash string) bool {
	relSlash = strings.TrimPrefix(relSlash, "./")
	if (!strings.HasPrefix(relSlash, "bundled/") && !strings.HasPrefix(relSlash, "examples/")) || path.Base(relSlash) != "register.sh" {
		return false
	}
	return !strings.Contains(relSlash, "/internal/fixture/") && !strings.Contains(relSlash, "/testdata/")
}

// ShouldEmbed reports whether a slash-separated path relative to the bashy
// repository root belongs in the embedded adapter bundle.
func ShouldEmbed(relSlash string) bool {
	relSlash = strings.TrimPrefix(relSlash, "./")
	if IsShippedRegisterScript(relSlash) {
		return true
	}
	if !strings.HasSuffix(relSlash, ".bsh") {
		return false
	}
	if strings.Contains(relSlash, "/checks/") || strings.Contains(relSlash, "/testdata/") || strings.HasSuffix(relSlash, "/contract.bsh") {
		return false
	}
	top, rest, ok := strings.Cut(relSlash, "/")
	if !ok || rest == "" {
		return false
	}
	validFolder := false
	for _, f := range Folders {
		if top == f {
			validFolder = true
			break
		}
	}
	if !validFolder {
		return false
	}
	if ExtraExampleScripts[relSlash] {
		return true
	}
	dir := path.Dir(relSlash)
	if dir == top || dir == "." {
		return false
	}
	return path.Base(dir)+".bsh" == path.Base(relSlash)
}

// goModuleFiles maps the generated mirror filenames to their runtime names.
var goModuleFiles = [...]Companion{
	{Embedded: "go.mod.embed", Runtime: "go.mod"},
	{Embedded: "go.sum", Runtime: "go.sum", Optional: true},
}

var (
	goFence    = regexp.MustCompile(`(?m)^~{3,}go(?:[ \t\r]|$)`)
	goModFence = regexp.MustCompile(`(?m)^~{3,}gomod(?:[ \t\r]|$)`)
)

// NeedsGoModule reports whether a script's Go fence uses a sibling go.mod.
func NeedsGoModule(script []byte) bool {
	return goFence.Match(script) && !goModFence.Match(script)
}

// Companion describes a file relative to the script's directory in the mirror
// and at runtime.
type Companion struct {
	Embedded string
	Runtime  string
	Optional bool
	// Executable restores the executable bit at materialization (launchers
	// and helper binaries the script execs directly).
	Executable bool
}

var siblingRef = regexp.MustCompile(`["'( ]bin/[\w][\w.-]*`)
var siblingJoinRef = regexp.MustCompile(`"bin",\s*"([\w][\w.-]*)"`)

// ReferencedSiblings lists launcher/helper files under the script's own
// bin/ that its text references (never absolute paths such as /usr/bin/env,
// which the pattern cannot match). Every entry that exists beside the
// source script must be listed as a companion or the mirror cannot run
// the script standalone.
func ReferencedSiblings(data []byte) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range siblingRef.FindAll(data, -1) {
		s := strings.TrimLeft(string(m), "\"'( ")
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, m := range siblingJoinRef.FindAllSubmatch(data, -1) {
		s := "bin/" + string(m[1])
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// starterFiles names each starter app's content file and second Go file
// (empty when it has only main.go) under cmd/server, and whether it carries
// the facet blueprint (facets.json, facets.go and its test); the rest of a
// starter's layout is shared.
var starterFiles = map[string]struct {
	data, code string
	facets     bool
	extra      []string // further Go files under cmd/server
}{
	"artisan.bsh":      {"studio.json", "agent.go", true, nil},
	"storefront.bsh":   {"catalog.json", "pickup.go", true, []string{"records.go"}},
	"professional.bsh": {"practice.json", "agent.go", true, []string{"decisions.go", "decisions_test.go"}},
	"household.bsh":    {"household.json", "", true, nil},
	"club.bsh":         {"club.json", "agent.go", true, nil},
}

// registerYamlSibling matches a register.sh reading a sibling YAML list into
// a variable (`actions=$(read_actions "$here/actions.yaml" …)`), the shape
// whose entries become registered names; a YAML passed as plain config is
// not matched.
var registerYamlSibling = regexp.MustCompile(`=\$\([a-z_]+ "\$here/([a-z0-9_-]+\.yaml)"`)

// Companions lists files that must travel with a mirrored script.
func Companions(scriptPath string, data []byte) []Companion {
	var files []Companion
	if IsShippedRegisterScript(scriptPath) {
		// A register.sh that reads the names it registers from a YAML list
		// beside it carries that list as data, so the shipped-tool index can
		// derive the names (internal/agentos/shipped.go).
		seen := map[string]bool{}
		for _, m := range registerYamlSibling.FindAllSubmatch(data, -1) {
			name := string(m[1])
			if !seen[name] {
				seen[name] = true
				files = append(files, Companion{Embedded: name, Runtime: name})
			}
		}
		return files
	}
	if NeedsGoModule(data) {
		files = append(files, goModuleFiles[:]...)
	}
	switch scriptPath {
	case "bundled/defaults/bashy-defaults.bsh", "examples/defaults/bashy-defaults.bsh":
		files = append(files, Companion{Embedded: "gateway-groups.yaml", Runtime: "gateway-groups.yaml"})
	case "bundled/today/today.bsh", "examples/today/today.bsh":
		files = append(files,
			Companion{Embedded: "runner/engine.bsh", Runtime: "runner/engine.bsh"},
			Companion{Embedded: "runner/recover.bsh", Runtime: "runner/recover.bsh"},
			Companion{Embedded: "runner/go.mod.embed", Runtime: "runner/go.mod"})
		for _, name := range []string{"contract.bsh", "checks/go.bsh", "shaped.json", "site.json", "app.mod", "card.html", "page.html", "cmd/server/index.html", "cmd/server/view.json"} {
			files = append(files, Companion{Embedded: name, Runtime: name})
		}
		for _, name := range []string{"recovery.go", "verify_other.go", "verify_windows.go"} {
			files = append(files, Companion{Embedded: "runner/recovery/" + name + ".embed", Runtime: "runner/recovery/" + name})
		}
		files = append(files, Companion{Embedded: "cmd/server/main.go.embed", Runtime: "cmd/server/main.go"})

	case "bundled/board/tasks/tasks.bsh", "examples/board/tasks/tasks.bsh":
		for _, name := range []string{"app.mod", "index.html", "site.json"} {
			files = append(files, Companion{Embedded: name, Runtime: name})
		}
		files = append(files, Companion{Embedded: "main.go.embed", Runtime: "main.go"})

	case "examples/artisan/artisan.bsh", "examples/storefront/storefront.bsh", "examples/professional/professional.bsh",
		"examples/household/household.bsh", "examples/club/club.bsh":
		// Starter apps: the whole source travels so install can register
		// it as a shaped app. Go sources and go.mod stay data in the mirror.
		own := starterFiles[path.Base(scriptPath)]
		files = append(files, Companion{Embedded: "go.mod.embed", Runtime: "go.mod"})
		for _, name := range []string{"README.md", "contract.bsh", "checks/go.bsh", "shaped.json", "site.json", "starter.yaml", "spec/dag.md", "spec/CONTRACT.md", "spec/features.yaml", "cmd/server/pages.html", "cmd/server/" + own.data} {
			files = append(files, Companion{Embedded: name, Runtime: name})
		}
		if path.Base(scriptPath) == "storefront.bsh" {
			// The shop its tests and contract sell from.
			for _, name := range []string{"catalog.json", "facets.json"} {
				name = "spec/shop/cmd/server/" + name
				files = append(files, Companion{Embedded: name, Runtime: name})
			}
		}
		if path.Base(scriptPath) == "club.bsh" {
			// The contract's fake team-chat webhook (C-33), kept as data.
			files = append(files, Companion{Embedded: "spec/fakes/webhook.go.embed", Runtime: "spec/fakes/webhook.go"})
		}
		code := []string{"main.go", own.code, "main_test.go", "cli_test.go"}
		if own.facets {
			files = append(files, Companion{Embedded: "cmd/server/facets.json", Runtime: "cmd/server/facets.json"})
			code = append(code, "facets.go", "facets_test.go")
		}
		code = append(code, own.extra...)
		for _, name := range code {
			if name == "" {
				continue
			}
			name = "cmd/server/" + name
			files = append(files, Companion{Embedded: name + ".embed", Runtime: name})
		}
	case "examples/research/research.bsh":
		files = append(files, Companion{Embedded: "interests.yaml", Runtime: "interests.yaml"})
	case "bundled/apps/apps.bsh", "examples/apps/apps.bsh":
		files = append(files, Companion{Embedded: "sources.yaml", Runtime: "sources.yaml"},
			Companion{Embedded: "starters.yaml", Runtime: "starters.yaml"})
	case "examples/cast/cast.bsh":
		// The fence imports a local package in the same module. Keep its Go
		// sources as data until materialization restores their original names.
		for _, name := range []string{"cast.go", "pty_unix.go", "pty_windows.go", "signal_unix.go"} {
			name = path.Join("cast", name)
			files = append(files, Companion{Embedded: name + ".embed", Runtime: name})
		}
	case "examples/table/table.bsh":
		// What install copies, and what start updates an installed table from.
		for _, name := range []string{"shaped.json", "contract.bsh", "checks/table.bsh", "web-prefix.patch", "table_api.py", "shape-adapter/view.css"} {
			files = append(files, Companion{Embedded: name, Runtime: name})
		}
		for _, name := range []string{"go.mod", "shape-adapter/main.go", "shape-adapter/telemetry.go"} {
			files = append(files, Companion{Embedded: name + ".embed", Runtime: name})
		}
	case "examples/site/chat/chat.bsh":
		for _, name := range []string{"shaped.json", "contract.bsh", "checks/chat.bsh"} {
			files = append(files, Companion{Embedded: name, Runtime: name})
		}
	case "bundled/toolbox/toolbox.bsh", "examples/toolbox/toolbox.bsh":
		files = append(files, Companion{Embedded: "bin/toolbox", Runtime: "bin/toolbox", Executable: true})
	case "examples/site-check/site-check.bsh":
		for _, name := range []string{"go.mod", "main.go", "passive.go"} {
			files = append(files, Companion{Embedded: name + ".embed", Runtime: name})
		}
	case "examples/shaping/profile-page/profile-page.bsh":
		files = append(files, Companion{Embedded: "layout.yaml", Runtime: "layout.yaml"})
	case "examples/record/record.bsh":
		files = append(files, Companion{Embedded: "page.html", Runtime: "page.html"})
	}
	return files
}
