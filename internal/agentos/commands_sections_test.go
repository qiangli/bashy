// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/qiangli/yoke/external/registry"
	"github.com/qiangli/yoke/pkg/atlas"
)

func TestFeaturedSectionsJSONAndCommandClass(t *testing.T) {
	t.Setenv("BASHY_AGENTIC", "")
	out, code := captureCommands(t, "--json", "-v")
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	var catalog map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &catalog); err != nil {
		t.Fatal(err)
	}
	if string(catalog["schema_version"]) != `"bashy-commands-v2"` {
		t.Fatalf("schema = %s", catalog["schema_version"])
	}
	var sections map[string]json.RawMessage
	if err := json.Unmarshal(catalog["sections"], &sections); err != nil {
		t.Fatal(err)
	}
	if len(sections["featured"]) == 0 || sections["core"] != nil {
		t.Fatalf("sections keys: %v", sections)
	}
	out, code = captureCommands(t, "src", "--json")
	if code != 0 {
		t.Fatalf("src query exit = %d", code)
	}
	var info map[string]any
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		t.Fatal(err)
	}
	if info["class"] != "skill" || info["dispatch_class"] != "verb" || info["stability"] != "experimental" {
		t.Errorf("src feature report = %v", info)
	}
	plain, code := captureCommands(t, "src")
	if code != 0 || !strings.Contains(plain, "src: skill (verb via bashy-front-door)") {
		t.Errorf("one-command class text: exit %d, output %q", code, plain)
	}
}

// TestClassSectionsTaxonomy pins the by-how-it-runs grouping the default
// `bashy commands` surface renders: the builtins umbrella (shell / coreutils /
// classic), the exec'd externals, and the native agent features by venue.
func TestClassSectionsTaxonomy(t *testing.T) {
	t.Setenv("BASHY_AGENTIC", "1") // include agent-mode provisioners in External
	s := classSections(true)

	has := func(set []string, name string) bool { return slices.Contains(set, name) }

	// Builtins umbrella: shell builtins, then GNU coreutils vs classic tools.
	for _, b := range []string{"cd", "export", "echo"} { // echo: builtin shadows the tool
		if !has(s.Shell, b) {
			t.Errorf("shell builtins missing %q", b)
		}
	}
	for _, c := range []string{"cat", "cp", "ls", "wc", "sort", "mkdir"} {
		if !has(s.Coreutils, c) {
			t.Errorf("coreutils (GNU) missing %q", c)
		}
	}
	for _, c := range []string{"grep", "sed", "awk", "jq", "tree", "find", "xargs"} {
		if !has(s.Classic, c) {
			t.Errorf("classic tools missing %q", c)
		}
	}

	// External = downloaded + exec'd (managed externals + provisioners).
	for _, e := range []string{"gh", "kubectl", "helm", "loom"} {
		if !has(s.External, e) {
			t.Errorf("external missing %q", e)
		}
	}
	if !has(s.External, "go") { // toolchain provisioner (agent mode)
		t.Errorf("external missing provisioner %q", "go")
	}

	// Agent/ext by venue — including in-process agent tools (graph,
	// code-intel) that resolve as coreutils-class but belong with the verbs.
	// foreman was a member here; it is now a suppressed internal (Bashy #40),
	// so it no longer resolves as a coreutils-class agent tool.
	agentAt := func(venue, name string) bool { return has(s.Agent[venue], name) }
	for _, name := range []string{"graph", "ast"} {
		if !agentAt(atlas.TierUserland, name) {
			t.Errorf("agent/userland missing %q", name)
		}
	}
	for _, name := range []string{"chat", "meet", "kb", "whois"} {
		if !agentAt(atlas.TierWorkplace, name) {
			t.Errorf("agent/workplace missing %q", name)
		}
	}
	// POSIX applets in the net/code-intel groups are userland, not agent
	// features — the origin axis files them right (the old group shortcut
	// did not).
	for _, name := range []string{"mail", "mailx", "talk"} {
		if !has(s.Classic, name) {
			t.Errorf("classic (POSIX applet) missing %q", name)
		}
	}
	for _, name := range []string{"lp", "ctags"} {
		if !has(s.External, name) {
			t.Errorf("external (pinned provider) missing %q", name)
		}
	}
	for _, name := range []string{"weave", "sprint", "dag"} {
		if !agentAt(atlas.TierWorkplace, name) {
			t.Errorf("agent/workplace missing %q", name)
		}
	}
	// The taught names are listed; the engines behind them are experimental.
	for _, name := range []string{"oci", "sandbox"} {
		if !agentAt(atlas.TierSandbox, name) {
			t.Errorf("agent/sandbox missing %q", name)
		}
	}
	if !agentAt(atlas.TierSphere, "peer") {
		t.Errorf("agent/sphere missing %q", "peer")
	}
	for _, name := range []string{"supervise", "run", "tokens", "posix-gate"} {
		if !has(s.Experimental, name) {
			t.Errorf("experimental missing %q", name)
		}
	}
	// Hidden SPELLINGS of visible commands are aliases, not experimental.
	for _, name := range []string{"skills", "invoke", "issue", "podman", "docker", "sphere"} {
		if !has(s.Aliases, name) {
			t.Errorf("aliases missing %q", name)
		}
	}
	// The featured list: every presentation row name is a real, visible, bashy-added
	// command, and featured is a subset of agent/* (never of the userland).
	featuredN := 0
	for _, row := range s.Featured {
		for _, n := range row.Commands {
			featuredN++
			found := false
			for _, venue := range venueOrder {
				if agentAt(venue, n) {
					found = true
				}
			}
			if !found && !has(s.Diagnostics, n) {
				t.Errorf("featured %q is not a visible bashy-added command", n)
			}
			if has(s.More, n) {
				t.Errorf("featured %q also listed under more", n)
			}
		}
	}
	if featuredN != 29 {
		t.Errorf("featured has %d commands, want 29 (Sprint 990 S990.5 part 1: 6 low-usage verbs hidden from default screen)", featuredN)
	}
	for _, name := range []string{"inspect", "oci", "sandbox", "ollama", "peer", "dks", "login", "tessaro",
		"release", "transpile", "dhnt", "otel", "duration", "tz", "ntp", "sntp", "clip", "ast",
		// fix (Sprint 865) stays a visible verb under more, off the featured screen (8afa34b9).
		"fix"} {
		if !has(s.More, name) {
			t.Errorf("more (keep-visible) missing %q", name)
		}
	}

	// A managed external must NOT leak into the agent section, and an agent
	// feature must NOT leak into external — the (d)/(e) line is load-bearing.
	for _, venue := range venueOrder {
		for _, n := range s.Agent[venue] {
			if has(s.External, n) {
				t.Errorf("%q appears in both agent/%s and external", n, venue)
			}
		}
	}

	// Every name lands in exactly one section (disjoint partition).
	seen := map[string]int{}
	for _, set := range [][]string{s.Shell, s.Coreutils, s.Classic, s.External} {
		for _, n := range set {
			seen[n]++
		}
	}
	for _, names := range s.Agent {
		for _, n := range names {
			seen[n]++
		}
	}
	for n, c := range seen {
		if c != 1 {
			t.Errorf("%q appears in %d sections, want 1", n, c)
		}
	}
}

// Keep the public external count tied to the shipped catalog, not a host's
// registered commands. Use all platforms and agent-mode provisioners.
func TestDocumentedExternalCount(t *testing.T) {
	t.Setenv("BASHY_AGENTIC", "1")
	raw, err := os.ReadFile("../../docs/command-atlas.md")
	if err != nil {
		t.Fatal(err)
	}
	// A Windows checkout carries CRLF line ends; the row regexp anchors on $.
	doc := bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	want := len(classSectionsOn(true, "any").External)
	t.Logf("declarative managed-CLI registry: %d (%v)", len(registry.Names()), registry.Names())
	var posix []string
	for _, row := range liveAtlas(true) {
		if row.Origin == atlas.OriginExternal && row.Posix {
			posix = append(posix, row.Name)
		}
	}
	t.Logf("POSIX external providers: %d (%v)", len(posix), posix)
	t.Logf("shipped external commands: %d (%v)", want, classSectionsOn(true, "any").External)
	match := regexp.MustCompile("(?m)^\\| `external` .*\\| ([0-9]+) \\|$").FindSubmatch(doc)
	if len(match) != 2 {
		t.Fatal("missing external count in command-atlas.md")
	}
	got, err := strconv.Atoi(string(match[1]))
	if err != nil || got != want {
		t.Fatalf("documented external count = %d, registry = %d", got, want)
	}
}
