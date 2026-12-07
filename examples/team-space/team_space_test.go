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
			if err := os.WriteFile(fake, []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$TRACE\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			trace := filepath.Join(dir, "trace")
			run := func(script string, wantStop bool, args ...string) {
				t.Helper()
				cmd := exec.Command("bashy", append([]string{"--bashsharp", script}, args...)...)
				cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "XDG_CONFIG_HOME=" + dir, "TEAM_SPACE_BASHY_BIN=" + fake, "ONBOARD_BASHY_BIN=" + fake, "TRACE=" + trace}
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
			run(script, tc.style != "business", "setup", "crew", "work", "host", tc.style)
			if tc.style == "business" {
				run("../onboard/onboard.bsh", false, "connect", url, "--json")
			}
			got, err := os.ReadFile(trace)
			if err != nil {
				t.Fatal(err)
			}
			want := strings.Join([]string{"member invite " + email + " --circle work", "--bashsharp ../onboard/../satellite-member/satellite-member.bsh accept invite-id --circle work", "group add crew " + email, "meet open --board --shared --circle work --topic crew", "app new crew", "shape scope set edit --app crew --circle work --group " + tc.edit, "shape scope set shape --app crew --circle work --group " + tc.shape, "shape autonomy crew " + tc.level, ""}, "\n")
			if tc.style == "business" {
				want += "share add host/crew --circle work --group crew\nmcp connect " + url + " --json\n"
			}
			if string(got) != want {
				t.Fatalf("verb trace:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}
