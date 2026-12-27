package agentos

import (
	"strings"
	"testing"
)

// Regression tests for the trimmed bashy skill (story 1c1ca93e): the
// always-loaded description is short and factual, routines are facts with
// reasons on the main page and an ordered routine only on the recipe page,
// and every moved long section stays reachable by one named file.

func TestSkillDescriptionIsShortAndFactual(t *testing.T) {
	d := SkillDescription()
	if len(d) > 300 {
		t.Errorf("description = %d bytes, want <= 300: %s", len(d), d)
	}
	for _, want := range []string{"Bash 5.3", "bashy skill list"} {
		if !strings.Contains(d, want) {
			t.Errorf("description lacks %q: %s", want, d)
		}
	}
	for _, banned := range []string{"Open every session", "Trigger words:", "ALREADY KNOWS", "kb retro"} {
		if strings.Contains(d, banned) {
			t.Errorf("description carries routine/trigger text %q: %s", banned, d)
		}
	}
}

func TestTrimmedSkillKeepsFactsReachable(t *testing.T) {
	skill := readRepoFile(t, "skills/bashy/SKILL.md")
	if len(skill) >= 23976 {
		t.Errorf("SKILL.md = %d bytes, want trimmed below the 23976-byte original", len(skill))
	}
	for _, ptr := range []string{
		"skills/bashy/reference/agent-sites.md",
		"skills/bashy/reference/apps.md",
		"skills/bashy/reference/browser.md",
		"skills/bashy/recipes/session-routine.md",
		"bashy skill list", "bashy kb search", "bashy inbox", "bashy todo list",
	} {
		if !strings.Contains(skill, ptr) {
			t.Errorf("SKILL.md lacks pointer %q", ptr)
		}
	}
	// Moved sections keep their facts in the reference files.
	for file, want := range map[string]string{
		"skills/bashy/reference/agent-sites.md":   "For agents",
		"skills/bashy/reference/apps.md":          "bashy apps discover",
		"skills/bashy/reference/browser.md":       "bashy browser hub status",
		"skills/bashy/recipes/session-routine.md": "bashy kb retro",
	} {
		if body := readRepoFile(t, file); !strings.Contains(body, want) {
			t.Errorf("%s lacks moved fact %q", file, want)
		}
	}
	routine := readRepoFile(t, "skills/bashy/recipes/session-routine.md")
	for _, want := range []string{"bashy inspect context --json", "bashy kb search", "bashy inbox", "bashy todo list", "bashy kb retro"} {
		if !strings.Contains(routine, want) {
			t.Errorf("session-routine.md lacks %q", want)
		}
	}
}

// Every agent is told at the start that others share the host, so a person
// never has to repeat the rule. The skill, the environment text and the
// context report are the three things an agent reads first.
func TestAgentsAreToldAboutOtherAgents(t *testing.T) {
	// The skill is in the program. A kb page may not be set up yet.
	const rules = "bashy skill show collaborate"
	readRepoFile(t, "skills/bashy/commands/collaborate.md")
	for name, text := range map[string]string{
		"SKILL.md":             readRepoFile(t, "skills/bashy/SKILL.md"),
		"BASHY_AGENT_MANIFEST": agentManifest,
	} {
		for _, want := range []string{"bashy claim list", "bashy inbox", "bashy mb", rules} {
			if !strings.Contains(text, want) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
	}
	if !strings.Contains(readRepoFile(t, "internal/agentos/context.go"), `" claim list"`) {
		t.Error("inspect context does not recommend claim list")
	}
}
