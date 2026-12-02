package bashydefaults

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestOutpostCheck(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses executable shell fixtures")
	}
	const install = "curl -fsSL https://dhnt.io/install.sh | sh"
	const service = "sudo -- \"$(command -v outpost)\" service install --system"
	const pairing = "outpost register"
	const master = `{"agent_name":"fixture-host","oauth2_email":"fixture@example.invalid","server_addr":"ai.dhnt.io","protocol":"wss","access_token":"fixture-secret"}`
	const attached = `{"cloudbox":{"host":"fixture-host","owner_email":"fixture@example.invalid"},"attachments":[{"name":"fixture satellite","endpoint":"https://satellite.example.invalid","tunnel":{"agent_name":"fixture-host","access_token":"fixture-secret"}}]}`
	for _, tc := range []struct {
		name, build, doctor, config, reach, wantNext, wantRelease string
	}{
		{name: "missing", wantNext: install, wantRelease: "blocked"},
		{name: "older promotion stamp", build: "older-dev", doctor: "old", wantNext: install, wantRelease: "add"},
		{name: "release API rate limited", build: "limited", doctor: "old", wantNext: install, wantRelease: "add"},
		{name: "unstamped older build", build: "old", doctor: "old", wantNext: install, wantRelease: "add"},
		{name: "boot before pairing", build: "current", doctor: "stopped", wantNext: service, wantRelease: "ok"},
		{name: "legacy daemon down", build: "current", doctor: "not responding", wantNext: "outpost start", wantRelease: "ok"},
		{name: "pair", build: "current", doctor: "old", wantNext: pairing, wantRelease: "ok"},
		{name: "satellite unreachable", build: "current", doctor: "ready", config: attached, reach: "false", wantNext: "outpost reach fixture-host", wantRelease: "ok"},
		{name: "satellite online", build: "current", doctor: "ready", config: attached, reach: "true", wantRelease: "ok"},
		{name: "master online", build: "current", doctor: "ready", config: master, reach: "true", wantRelease: "ok"},
		{name: "newer release", build: "newer", doctor: "ready", config: attached, reach: "true", wantRelease: "ok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, body string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0700); err != nil {
					t.Fatal(err)
				}
			}
			write("curl", `#!/bin/sh
case "$*" in
 *github.com/qiangli/bashy/releases/latest) printf 'HTTP/2 302\r\nlocation: https://github.com/qiangli/bashy/releases/tag/v1.0.0-rc.41\r\n' ;;
 */releases/latest)
    [ "$FIXTURE_BUILD" != limited ] || exit 22
    echo '{"tag_name":"v1.0.0-rc.41"}' ;;
 */outpost/tags*) echo '[{"name":"v0.14.38","commit":{"sha":"a32ccba1234"}}]' ;;
 */api/v1/peers)
    read -r header
    [ "$header" = 'Authorization: Bearer fixture-secret' ] || exit 1
    printf '{"peers":[{"host":"fixture-host","online":%s}]}' "$FIXTURE_REACH" ;;
esac
`)
			if tc.build != "" {
				write("outpost", `#!/bin/sh
case "$*:$FIXTURE_BUILD:$FIXTURE_DOCTOR" in
 'version --json:old:'*) echo 'unknown flag: --json'; exit 1 ;;
 'version:old:'*) echo 'a32ccba (go1.27.4) built 2026-11-22' ;;
 'version --json:older-dev:'*|'version --json:limited:'*) echo '{"version":"v1.0.0-rc.35-dev"}' ;;
 'version --json:current:'*) echo '{"version":"v1.0.0-rc.41-dev"}' ;;
 'version --json:newer:'*) echo '{"version":"v1.0.0-rc.43"}' ;;
 'doctor:'*':not responding') printf '! daemon        admin endpoint not responding\n✓ service:      boot\n' ;;
 'doctor --json:'*':old') echo 'unknown flag: --json'; exit 1 ;;
 'doctor:'*':old') printf '✓ daemon        admin endpoint responding\n✓ service:      boot\n' ;;
 'doctor --json:'*':stopped') echo '{"checks":[{"name":"daemon","status":"warn"},{"name":"service:","detail":"none"}]}' ;;
 'doctor --json:'*':ready') echo '{"checks":[{"name":"daemon","status":"ok"},{"name":"service:","detail":"boot"}]}' ;;
 *) exit 1 ;;
esac
`)
			}
			if tc.config != "" {
				if err := os.Mkdir(filepath.Join(dir, "matrix"), 0700); err != nil {
					t.Fatal(err)
				}
				write("matrix/agent.json", tc.config)
			}
			cmd := exec.Command(bashyBin(t), "outpost", "check", "--json")
			cmd.Env = append(os.Environ(), "PATH="+dir+":/usr/bin:/bin", "BASHY_HOME="+dir, "HOME="+dir,
				"XDG_CACHE_HOME="+dir, "XDG_CONFIG_HOME="+dir, "BASHY_RELEASE_BASE=", "BASHY_HINTS=off",
				"BASHY_ADAPTERS_ROOT="+moduleRoot(t), "FIXTURE_BUILD="+tc.build, "FIXTURE_DOCTOR="+tc.doctor, "FIXTURE_REACH="+tc.reach)
			raw, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, raw)
			}
			var result struct {
				Schema      string
				Have, Total int
				Next        *string `json:"next_step"`
				Rows        []struct{ Item, Status, Detail string }
			}
			if err := json.Unmarshal(raw, &result); err != nil {
				t.Fatalf("bad output: %v: %s", err, raw)
			}
			if result.Schema != "bashy-outpost-check-v1" || len(result.Rows) != 6 || strings.Contains(string(raw), "fixture-secret") {
				t.Fatalf("unexpected result: %s", raw)
			}
			if result.Rows[1].Status != tc.wantRelease {
				t.Errorf("release status should be %q: %s", tc.wantRelease, raw)
			}
			if tc.wantNext == "" {
				if result.Next != nil || result.Have != result.Total {
					t.Fatalf("expected all checks green: %s", raw)
				}
			} else if result.Next == nil || *result.Next != tc.wantNext {
				t.Fatalf("expected next step %q: %s", tc.wantNext, raw)
			}
		})
	}
}
