package teamspace

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the actual Bash# entry points. Only the composed verbs are faked.
func TestTeamSpace(t *testing.T) {
	for _, tc := range []struct{ style, edit, shape, level string }{
		{"business", "crew-admins", "crew-contractors", "approve"},
		{"family", "crew", "crew", "auto"},
		{"friends", "crew", "crew", "auto"},
		{"classmates", "crew-students", "crew-students", "auto"},
	} {
		t.Run(tc.style, func(t *testing.T) {
			dir := t.TempDir()
			fake := filepath.Join(dir, "verb")
			const fakeVerb = `#!/bin/sh
set -eu
printf '%s\n' "$*" >> "$TRACE"
cd "$SANDBOX"
case "$1 $2" in
    'member invite') printf '%s' "$3" > pending ;;
    '--bashsharp '*) test "$3" = accept && test "$4" = invite-id && mv pending member ;;
    'group add') test "$4" = "$(cat member)" && touch "$3.group" ;;
    'meet open') touch room && printf 'meet: resolved session\n  id           fixture-room\n' ;;
    'meet invite') test -f room && test "$3" = fixture-room && test "$4 $5" = "--group crew" && touch opened ;;
    'app new') test -f room && touch "$3.app" ;;
    'shape scope') test -f "$6.app" && test -f "${10}.group" && touch "$4.scope" ;;
    'shape autonomy') test -f edit.scope && test -f shape.scope && touch autonomy ;;
    'share add') test -f autonomy && test -f "$7.group" && touch shared ;;
    'profile show') test -f shared && test "$3 $4 $5" = "--group crew --url" && echo "https://niwota.info/teamspace/owner-profile/crew" ;;
    'mcp connect') test -f shared && test -f member ;;
    *) exit 2 ;;
esac
`
			if err := os.WriteFile(fake, []byte(fakeVerb), 0700); err != nil {
				t.Fatal(err)
			}
			trace := filepath.Join(dir, "trace")
			run := func(script string, wantStop bool, args ...string) {
				t.Helper()
				cmd := exec.Command("bashy", append([]string{"--bashsharp", script}, args...)...)
				cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "XDG_CONFIG_HOME=" + dir, "TEAM_SPACE_BASHY_BIN=" + fake, "ONBOARD_BASHY_BIN=" + fake, "SANDBOX=" + dir, "TRACE=" + trace}
				out, err := cmd.CombinedOutput()
				if (err != nil) != wantStop || wantStop && !strings.Contains(string(out), "co-approvers") {
					t.Fatalf("%v: %v %s", args, err, out)
				}
			}
			const script = "team-space.bsh"
			const email = "member@example.invalid"
			const url = "https://satellite.invalid/matrix/h/host/app/crew/mcp"
			run(script, false, "invite", "work", email)
			run("../onboard/onboard.bsh", false, "accept", "invite-id", "--circle", "work")
			run(script, false, "members", "crew", email)
			roleCalls := []string{}
			for _, group := range []string{tc.edit, tc.shape} {
				if group != "crew" && (len(roleCalls) == 0 || roleCalls[len(roleCalls)-1] != "group add "+group+" "+email) {
					run(script, false, "members", group, email)
					roleCalls = append(roleCalls, "group add "+group+" "+email)
				}
			}
			run(script, tc.style != "business", "setup", "crew", "work", "host", tc.style)
			if tc.style != "business" {
				if _, err := os.Stat(filepath.Join(dir, "shared")); !os.IsNotExist(err) {
					t.Fatal("setup must stop before sharing with an unresolved approver")
				}
				// The fixture owner accepts sole approval and resumes at share.
				run(script, false, "share", "crew", "work", "host")
				run(script, false, "link", "crew")
			}
			run("../onboard/onboard.bsh", false, "connect", url, "--json")
			run(script, false, "room", "crew", "work", "open")
			got, err := os.ReadFile(trace)
			if err != nil {
				t.Fatal(err)
			}
			calls := []string{
				"member invite " + email + " --circle work",
				"--bashsharp ../onboard/../satellite-member/satellite-member.bsh accept invite-id --circle work",
				"group add crew " + email,
			}
			calls = append(calls, roleCalls...)
			calls = append(calls,
				"meet open --board --shared --circle work --topic crew",
				"app new crew",
				"shape scope set edit --app crew --circle work --group "+tc.edit,
				"shape scope set shape --app crew --circle work --group "+tc.shape,
				"shape autonomy crew "+tc.level,
				"share add host/crew --circle work --group crew",
				"profile show --group crew --url",
				"mcp connect "+url+" --json",
				"meet open --board --shared --circle work --topic crew",
				"meet invite fixture-room --group crew",
			)
			want := strings.Join(calls, "\n") + "\n"
			if string(got) != want {
				t.Fatalf("verb trace:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}
