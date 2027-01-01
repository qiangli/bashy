package agentos

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Exercise the installed dispatch paths from an empty directory. A reader
// should not need the source checkout, a team or another user's settings.
func TestTeamHelpWithoutTeam(t *testing.T) {
	t.Chdir(t.TempDir())
	var first string
	privateExample := regexp.MustCompile(`(?i)sprint[ :][0-9]|conductor:[0-9]|/Users/|/home/|\.\./|shapeware/|working-rules-for-agents-who-decides-what`)
	for _, profile := range []struct{ user, host, agent string }{
		{"reader-a", "outpost-a", ""},
		{"reader-b", "outpost-b", "other-vendor:local-alias"},
	} {
		home := t.TempDir()
		for key, value := range map[string]string{
			"HOME": home, "USERPROFILE": home, "BASHY_HOME": filepath.Join(home, "state"), "USER": profile.user, "LOGNAME": profile.user,
			"BASHY_HOST_ID": profile.host, "BASHY_AGENT": profile.agent, "XDG_CONFIG_HOME": filepath.Join(home, "config"),
		} {
			t.Setenv(key, value)
		}
		classic := string(skillHelpProcess(t, "classic", "team", "--help"))
		for _, want := range []string{activeAssistantRule, "without a team", "assistant", "steward", "bashy skill show team", "bashy team show"} {
			if !strings.Contains(classic, want) {
				t.Errorf("classic help lacks %q", want)
			}
		}
		guide := string(skillHelpProcess(t, "classic", "skill", "show", "team"))
		if first != "" && first != guide {
			t.Fatal("team guide changed with the reader")
		}
		first = guide
		if privateExample.MatchString(guide) || strings.Contains(guide, home) {
			t.Error("team help assumes a checkout, private path or specific sprint")
		}
		for _, text := range []string{guide, string(skillHelpProcess(t, "skill", "team", "--help"))} {
			text = strings.Join(strings.Fields(text), " ")
			for _, want := range []string{activeAssistantRule, "without a team", "ordinary session", "personal assistant", "steward", "fresh independent agent", "reporting route", "checkpoint", "evidence", "replace or escalate", "explicit personal request", "bashy sprint personal --help", "independent review", "person-only approvals", "transfer", "another user"} {
				if !strings.Contains(text, want) {
					t.Errorf("%s team guidance lacks %q", profile.user, want)
				}
			}
		}
		steward := string(skillHelpProcess(t, "classic", "skill", "show", "steward"))
		for _, want := range []string{activeAssistantRule, unattendedApprovalRule, "Never dispatch unattended without approvals (`--yolo`, or `\"yolo\": true` in the pool settings)"} {
			if !strings.Contains(strings.Join(strings.Fields(steward), " "), want) {
				t.Errorf("steward skill missing %q", want)
			}
		}
		if privateExample.MatchString(steward) {
			t.Error("steward guide assumes a particular host, project or sprint")
		}
		if !strings.Contains(steward, "only while you hold the steward role") || !strings.Contains(steward, "bashy skill show team") {
			t.Error("steward guide needs a current assignment and role guidance")
		}
		main := string(skillHelpProcess(t, "classic", "skill", "show", "bashy"))
		if !strings.Contains(main, activeAssistantRule) || !strings.Contains(main, "bashy skill show team") {
			t.Error("main skill does not point to team guidance")
		}
		if _, err := os.Stat(filepath.Join(home, "state", "team", "roles.json")); !os.IsNotExist(err) {
			t.Fatalf("reading help touched roles: %v", err)
		}
	}
}
