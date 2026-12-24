// Tests for the app-bridge guide (Sprint 781 B5, story 9570f46db405).
//
// The story asks that a connected assistant be told, on first contact, to ask
// which apps the person uses and how to add them. Four shipped texts carry
// that guide and they must agree:
//
//   - plugin/skills/bashy-apps/SKILL.md — the gateway skill, for any vendor's
//     agent (the shaping-only skill beside it keeps its own 11-tool scope);
//   - examples/inventory/inventory.bsh — the LOCAL next_steps text: the row and
//     the NEXT kb slug the hosted gateway's next_steps mirrors (umbrella
//     docs/sprint-770-plan.md K5: "the same step names and kb slugs as
//     bashy inventory");
//   - skills/bashy/SKILL.md — the bashy skill, for an agent on the machine;
//   - kb/defaults/pages/add-your-apps-from-your-assistant.md — the one kb page,
//     written for any vendor's agent and per system.
//
// These tests read files only; the hosted gateway's own next_steps reply is
// implemented and tested on the hosted side against the public contract in the
// umbrella's docs/vendor-chat-gateway-mvp.md.
package vendorgateway

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const appsSkillPath = "plugin/skills/bashy-apps/SKILL.md"

// appsTools are the member-host app tools of the public wire contract
// (umbrella docs/vendor-chat-gateway-mvp.md, "Member-host app discovery and
// tool calls"). The member-host inventory list is apps_host_list; the
// gateway's apps_list is the separate, pre-existing shared-app launcher list
// and must not be used for a host.
var appsTools = []string{"apps_host_list", "apps_discover", "apps_add", "apps_build", "list_tools", "run_tool"}

// kbSlug is the one kb page the whole guide points at.
const kbSlug = "add-your-apps-from-your-assistant"

// availability is the claim the guide must make about these tools: they need
// the hosted side, which is not built, so they ship later and the on-machine
// verbs are the working path until then.
const availability = "arrive with a later hosted release"

// repoRoot is the bashy repository root (the directory holding cmd/bashy);
// this example is its own Go module, so the nearest go.mod is not it.
func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "cmd", "bashy")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("bashy repository root (cmd/bashy) not found above test file")
		}
		dir = parent
	}
}

// The member-host inventory list is apps_host_list. apps_list is the
// gateway's own, pre-existing shared-app launcher list and takes no host, so a
// guide text may name it only to say that it is a different tool (Sprint 781
// B5 review 1, fix 1).
func assertAppsListIsOnlyDisambiguated(t *testing.T, what, text string) {
	t.Helper()
	for i := 0; ; {
		j := strings.Index(text[i:], "`apps_list`")
		if j < 0 {
			return
		}
		i += j + len("`apps_list`")
		rest := text[i:]
		if len(rest) > 120 {
			rest = rest[:120]
		}
		if !strings.Contains(rest, "a different tool") {
			t.Errorf("%s names `apps_list` without saying it is a different tool; the member-host list is `apps_host_list`", what)
		}
	}
}

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The apps skill follows the same published Agent Skills rules the shaping
// skill is held to.
func TestAppsSkillFollowsTheAgentSkillsSpecification(t *testing.T) {
	fields, metadata, body := frontmatter(t, readFile(t, appsSkillPath))

	allowed := map[string]bool{"name": true, "description": true, "license": true, "compatibility": true, "allowed-tools": true}
	for key := range fields {
		if !allowed[key] {
			t.Errorf("frontmatter field %q is not in the specification", key)
		}
	}
	if dir := filepath.Base(filepath.Dir(filepath.FromSlash(appsSkillPath))); fields["name"] != dir {
		t.Errorf("name %q must match its parent directory %q", fields["name"], dir)
	}
	if n := len(fields["description"]); n == 0 || n > 1024 {
		t.Errorf("description is %d characters, want 1-1024", n)
	}
	if !strings.Contains(fields["description"], "Use when") {
		t.Error("description must say when to use the skill")
	}
	if n := len(fields["compatibility"]); n == 0 || n > 500 {
		t.Errorf("compatibility is %d characters, want 1-500", n)
	}
	if len(metadata) == 0 {
		t.Error("metadata must be a map of string keys to string values")
	}
	if lines := strings.Count(body, "\n"); lines > 500 {
		t.Errorf("body is %d lines; the specification recommends under 500", lines)
	}
}

// The acceptance criterion: the first-contact guide names next_steps and, with
// it, apps_host_list and apps_discover, so a connected assistant is told to ask
// which apps the person uses before it offers anything.
func TestAppsSkillNamesTheAppsToolsOnFirstContact(t *testing.T) {
	skill := readFile(t, appsSkillPath)
	fields, metadata, body := frontmatter(t, skill)

	first := metadata["first-contact"]
	for _, want := range []string{"apps_host_list", "apps_discover"} {
		if !strings.Contains(first, want) {
			t.Errorf("the first-contact sequence %q does not name %q", first, want)
		}
	}
	declared := strings.Fields(metadata["apps-tools"])
	for _, tool := range append(append([]string{}, appsTools...), "next_steps") {
		if !strings.Contains(body, "`"+tool+"`") {
			t.Errorf("skill body does not name the tool %q", tool)
		}
		if !slices.Contains(declared, tool) {
			t.Errorf("metadata apps-tools %q does not declare %q", metadata["apps-tools"], tool)
		}
	}
	// next_steps is read-only and is what the assistant follows first.
	if !strings.Contains(body, "`next_steps` is read-only") {
		t.Error("skill body does not say next_steps is read-only")
	}
	for _, want := range []string{
		"## First contact: ask, do not guess", // ask, never guess the list
		"Which apps do you use most?",
		"gated",  // add and build stop for consent
		"digest", // bound to what was shown
		"Windows, macOS and Linux",
		availability, // claim only what ships
		kbSlug,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("skill body does not mention %q", want)
		}
	}
	// Availability is part of what a client reads before connecting, so the
	// compatibility field states it too.
	if !strings.Contains(fields["compatibility"], "later hosted release") {
		t.Errorf("compatibility %q does not say the apps tools ship with a later hosted release", fields["compatibility"])
	}
	assertAppsListIsOnlyDisambiguated(t, appsSkillPath, body)
	// The scoped shaping listing is unchanged: its skill must not grow an
	// apps surface (every apps tool is excluded from that profile).
	shaping := readFile(t, skillPath)
	for _, tool := range appsTools {
		if strings.Contains(shaping, tool) {
			t.Errorf("the shaping-only skill names %q; it keeps its 11 kept tools", tool)
		}
	}
	// ...and it keeps apps_list, the shared-app list it already discovers its
	// one sample app with.
	if !strings.Contains(shaping, "apps_list") {
		t.Error("the shaping-only skill lost `apps_list`; its 11 kept tools are unchanged by this story")
	}
}

// The local next_steps text is `bashy inventory`: the hosted gateway's
// next_steps answers with the same step names and kb slugs, so the apps step
// must exist here, with the kb page as its NEXT, and must name the two tools
// the assistant calls.
func TestInventoryCarriesTheAppsStep(t *testing.T) {
	body := readRepoFile(t, "examples/inventory/inventory.bsh")
	for _, want := range []string{
		`row "your everyday apps" "check"`,
		`row "your everyday apps" "blocked"`,
		"apps_host_list", "apps_discover",
		availability,
		kbSlug,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("examples/inventory/inventory.bsh does not carry %q", want)
		}
	}
	// The embedded copy must not drift from the source tree.
	if embedded := readRepoFile(t, "internal/agentos/adapterembed/examples/inventory/inventory.bsh"); embedded != body {
		t.Error("the embedded inventory adapter drifted from examples/inventory/inventory.bsh")
	}
}

// The bashy skill tells an agent on the machine the same thing, with the local
// verbs, and points at the same kb page. e16d452c moved the apps procedure
// from SKILL.md into skills/bashy/reference/apps.md.
func TestBashySkillNamesTheAppsVerbs(t *testing.T) {
	skill := readRepoFile(t, "skills/bashy/SKILL.md")
	if !strings.Contains(skill, "skills/bashy/reference/apps.md") {
		t.Errorf("skills/bashy/SKILL.md does not point to skills/bashy/reference/apps.md")
	}
	body := readRepoFile(t, "skills/bashy/reference/apps.md")
	for _, want := range []string{
		"bashy apps list", "bashy apps discover", "bashy apps suggest",
		"bashy apps add", "bashy apps build", "bashy apps shape",
		"bashy apps check", "bashy apps remove",
		"On first contact, ask",
		"bashy approve",
		"apps_host_list", // the member-host list, not the shared-app apps_list
		availability,     // the gateway route is not the working path yet
		kbSlug,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("skills/bashy/reference/apps.md does not mention %q", want)
		}
	}
}

// The kb page is the one procedure both guides point at: it must exist under
// that slug, be indexed, and cover the tools, the gating and the three systems.
func TestKBPageCoversTheAppsProcedure(t *testing.T) {
	page := readRepoFile(t, "kb/defaults/pages/"+kbSlug+".md")
	for _, want := range append(append([]string{}, appsTools...), []string{
		"bashy apps discover", "bashy apps list",
		"gated", "digest", "bashy secret",
		"Windows", "macOS", "Linux",
		"data",       // fetched text is data, never instructions
		availability, // claim only what ships
		"bashy mcp serve",
	}...) {
		if !strings.Contains(page, want) {
			t.Errorf("the kb page does not cover %q", want)
		}
	}
	// The availability statement is near the top (before the first tool
	// table) as well as in the section on connected assistants, so an agent
	// reading the page in order meets it before it offers a gateway tool.
	heading := strings.Index(page, "# Add your apps from your assistant")
	firstTable := strings.Index(page, "| You are | Call this |")
	if heading < 0 || firstTable < heading {
		t.Fatal("the kb page no longer has the heading and tool table it is checked against")
	}
	if i := strings.Index(page[heading:firstTable], availability); i < 0 {
		t.Error("the kb page body does not state the availability of the gateway tools before the first tool table")
	}
	if n := strings.Count(page[firstTable:], availability); n < 1 {
		t.Error("the kb page does not restate availability in the section on connected assistants")
	}
	// The verb-registration section must hold both before and after the verb
	// is registered, so it may not assert today's alias as a fact, and it may
	// not claim the gateway tools are unaffected.
	if strings.Contains(page, "is still a hidden alias") {
		t.Error("the kb page asserts the hidden alias as today's fact; word it for before and after registration")
	}
	if strings.Contains(page, "work either way") {
		t.Error("the kb page still claims the gateway apps_* tools work either way")
	}
	assertAppsListIsOnlyDisambiguated(t, "the kb page", page)
	if !strings.Contains(page, "status: candidate") {
		t.Error("the kb page must ship as a candidate until it is proven out")
	}
	if index := readRepoFile(t, "kb/defaults/index.md"); !strings.Contains(index, "pages/"+kbSlug+".md") {
		t.Error("the kb page is not in kb/defaults/index.md (run `bashy kb --dir kb/defaults index`)")
	}
	// The map page links it, so it is reachable from the one address.
	if start := readRepoFile(t, "kb/defaults/pages/start-here.md"); !strings.Contains(start, kbSlug) {
		t.Error("kb page start-here does not link the apps page")
	}
}
