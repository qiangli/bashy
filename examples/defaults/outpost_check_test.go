package bashydefaults

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	checkInstall        = "curl -fsSL https://dhnt.io/install.sh | sh"
	checkInstallWindows = "irm https://dhnt.io/install.ps1 | iex"
	checkMaster         = `{"agent_name":"fixture-host","oauth2_email":"fixture@example.invalid","server_addr":"ai.dhnt.io","protocol":"wss","access_token":"fixture-secret"}`
	checkAttached       = `{"cloudbox":{"host":"fixture-host","owner_email":"fixture@example.invalid"},"attachments":[{"name":"fixture satellite","endpoint":"https://satellite.example.invalid","tunnel":{"agent_name":"fixture-host","access_token":"fixture-secret"}}]}`
)

// checkOSes are the three hosts the check is written for. The fake uname
// selects the branch, and each branch reads only its own fake host tools.
var checkOSes = []struct{ name, uname string }{
	{"linux", "Linux"},
	{"macos", "Darwin"},
	{"windows", "MINGW64_NT-10.0-26100"},
}

type checkResult struct {
	Schema      string
	OS          string
	Have, Total int
	Next        *string `json:"next_step"`
	Rows        []struct{ Item, Status, Detail, Next string }
	Processes   []struct {
		PID       int `json:"pid"`
		User      string
		Version   string
		Pairing   string
		AdminPort *int `json:"admin_port"`
		Path      string
	}
}

func (r checkResult) row(t *testing.T, item string) (status, detail string) {
	t.Helper()
	for _, row := range r.Rows {
		if row.Item == item {
			return row.Status, row.Detail
		}
	}
	t.Fatalf("no %q row", item)
	return "", ""
}

func (r checkResult) next() string {
	if r.Next == nil {
		return ""
	}
	return *r.Next
}

// checkFixture is one fake computer: a tools directory first on PATH with a
// fake of every host tool the check reads, each printing its FIXTURE_ variable.
type checkFixture struct {
	t    *testing.T
	dir  string
	path string
	bin  string
	env  map[string]string
}

const fakeCurl = `#!/bin/sh
case "$*" in
 *github.com/qiangli/bashy/releases/latest) printf 'HTTP/2 302\r\nlocation: https://github.com/qiangli/bashy/releases/tag/v1.0.0-rc.41\r\n' ;;
 */releases/latest)
    [ "$FIXTURE_BUILD" != limited ] || exit 22
    echo '{"tag_name":"v1.0.0-rc.41"}' ;;
 */outpost/tags*) echo '[{"name":"v0.14.38","commit":{"sha":"a32ccba1234"}}]' ;;
 */api/v1/peers)
    read -r header
    [ "$header" = 'Authorization: Bearer fixture-secret' ] || exit 1
    if [ -n "$FIXTURE_PEERS" ]; then printf '%s' "$FIXTURE_PEERS"
    else printf '{"peers":[{"host":"fixture-host","online":%s}]}' "$FIXTURE_REACH"; fi ;;
esac
`

// fakeOutpost is a current build unless FIXTURE_BUILD or FIXTURE_DOCTOR says
// otherwise. It logs every call. The rc15 build rejects every flag and has no
// doctor, so its daemon is read from the plain status text.
const fakeOutpost = `#!/bin/sh
echo "$*" >> "$FIXTURE_LOG"
if [ "$FIXTURE_BUILD" = rc15 ]; then
 case "$*" in
  *--*) echo 'Error: unknown flag' >&2; exit 1 ;;
  version) echo '9f1c2ab (go1.26.1) built 2026-08-14T10:00:00Z' ;;
  status) printf 'outpost: running (pid 4242)\nagent: fixture-host\n' ;;
  help*) printf 'Usage:\n  outpost %s\n\nFlags:\n  -h, --help   help\n' "$2" ;;
  *) exit 1 ;;
 esac
 exit
fi
case "$*:$FIXTURE_BUILD:$FIXTURE_DOCTOR" in
 'help version:old:'*|'help doctor:'*':old'|'help doctor:'*':not responding') printf 'Usage:\n  outpost %s\n' "$2" ;;
 'help service install:'*) printf 'Usage:\n  outpost service install [flags]\n\nFlags:\n      --run-as string\n      --system\n' ;;
 'help version:'*|'help doctor:'*) printf 'Usage:\n  outpost %s [flags]\n\nFlags:\n      --json\n' "$2" ;;
 'help '*) printf 'Usage:\n  outpost [command]\n' ;;
 'version --json:old:'*) echo 'unknown flag: --json'; exit 1 ;;
 'version:old:'*) echo 'a32ccba (go1.27.4) built 2026-11-22' ;;
 'version --json:older-dev:'*|'version --json:limited:'*) echo '{"version":"v1.0.0-rc.35-dev"}' ;;
 'version --json:current:'*) echo '{"version":"v1.0.0-rc.41-dev"}' ;;
 'version:current:'*) echo 'outpost v1.0.0-rc.41 (4e1555a, 2026-11-27)' ;;
 'version --json:newer:'*) echo '{"version":"v1.0.0-rc.43"}' ;;
 'doctor:'*':not responding') printf '! daemon        admin endpoint not responding\n✓ service:      boot\n' ;;
 'doctor --json:'*':old'|'doctor --json:'*':not responding') echo 'unknown flag: --json'; exit 1 ;;
 'doctor:'*':old') printf '✓ daemon        admin endpoint responding\n✓ service:      boot\n' ;;
 'doctor --json:'*':stopped') echo '{"checks":[{"name":"daemon","status":"warn"},{"name":"service:","detail":"none"}]}' ;;
 'doctor --json:'*':hidden') echo '{"checks":[{"name":"daemon","status":"warn"},{"name":"service:","detail":"unknown"}]}' ;;
 'doctor --json:'*':ready') echo '{"checks":[{"name":"daemon","status":"ok"},{"name":"service:","detail":"boot"}]}' ;;
 *) exit 1 ;;
esac
`

func newCheckFixture(t *testing.T) *checkFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses executable shell fixtures")
	}
	dir := t.TempDir()
	f := &checkFixture{t: t, dir: dir, path: dir + ":/usr/bin:/bin", bin: bashyBin(t), env: map[string]string{
		"FIXTURE_BUILD": "current", "FIXTURE_DOCTOR": "ready", "FIXTURE_LOG": filepath.Join(dir, "outpost.log"),
	}}
	f.write("curl", fakeCurl)
	f.write("uname", "#!/bin/sh\necho \"${FIXTURE_UNAME:-$(/usr/bin/uname -s)}\"\n")
	// A fake of each host tool keeps the developer's own outposts, services and
	// sockets out of the result.
	for _, tool := range []string{"ps", "lsof", "ss", "netstat", "powershell", "schtasks", "launchctl", "systemctl"} {
		name := "FIXTURE_" + strings.ToUpper(tool)
		f.write(tool, "#!/bin/sh\n[ -z \"$"+name+"\" ] || printf '%s\\n' \"$"+name+"\"\nexit \"${"+name+"_RC:-0}\"\n")
	}
	return f
}

func (f *checkFixture) write(name, body string) string {
	f.t.Helper()
	path := filepath.Join(f.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0700); err != nil {
		f.t.Fatal(err)
	}
	return path
}

func (f *checkFixture) run() (checkResult, string, string) {
	f.t.Helper()
	cmd := exec.Command(f.bin, "outpost", "check", "--json")
	cmd.Env = append(os.Environ(), "PATH="+f.path, "BASHY_HOME="+f.dir, "HOME="+f.dir,
		"XDG_CACHE_HOME="+f.dir, "XDG_CONFIG_HOME="+f.dir, "BASHY_RELEASE_BASE=", "BASHY_HINTS=off",
		"BASHY_ADAPTERS_ROOT="+moduleRoot(f.t), "OUTPOST_ADMIN_ADDR=", "SYSTEMROOT=", "SystemRoot=")
	for name, value := range f.env {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	// The agent session banner is a diagnostic. Decode only the JSON on stdout.
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		f.t.Fatalf("%v\nstdout: %s\nstderr: %s", err, raw, &stderr)
	}
	var result checkResult
	if err := json.Unmarshal(raw, &result); err != nil {
		f.t.Fatalf("bad JSON: %v\nstdout: %s\nstderr: %s", err, raw, &stderr)
	}
	if result.Schema != "bashy-outpost-check-v1" || len(result.Rows) != 9 || strings.Contains(string(raw), "fixture-secret") {
		f.t.Fatalf("unexpected result: %s", raw)
	}
	return result, string(raw), stderr.String()
}

func currentUser(t *testing.T) string {
	t.Helper()
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	if me.Username == "bob" {
		t.Skip("the fixture's other user is named bob")
	}
	return me.Username
}

func TestOutpostCheck(t *testing.T) {
	const service = "sudo -- \"$(command -v outpost)\" service install --system"
	const pairing = "outpost register"
	for _, tc := range []struct {
		name, build, doctor, config, reach, wantNext, wantRelease, wantDaemon string
	}{
		{name: "missing", wantNext: checkInstall, wantRelease: "blocked", wantDaemon: "blocked"},
		{name: "older promotion stamp", build: "older-dev", doctor: "ready", wantNext: checkInstall, wantRelease: "add", wantDaemon: "ok"},
		{name: "release API rate limited", build: "limited", doctor: "ready", wantNext: checkInstall, wantRelease: "add", wantDaemon: "ok"},
		{name: "unstamped older build", build: "old", doctor: "old", wantNext: checkInstall, wantRelease: "add", wantDaemon: "ok"},
		{name: "boot before pairing", build: "current", doctor: "stopped", wantNext: service, wantRelease: "ok", wantDaemon: "add"},
		// A build without doctor --json is too old whatever its stamp says: the
		// upgrade comes before its daemon, which is still read from the text.
		{name: "old build daemon down", build: "current", doctor: "not responding", wantNext: checkInstall, wantRelease: "add", wantDaemon: "add"},
		{name: "pair", build: "current", doctor: "ready", wantNext: pairing, wantRelease: "ok", wantDaemon: "ok"},
		{name: "satellite unreachable", build: "current", doctor: "ready", config: checkAttached, reach: "false", wantNext: "outpost reach fixture-host", wantRelease: "ok", wantDaemon: "ok"},
		{name: "satellite online", build: "current", doctor: "ready", config: checkAttached, reach: "true", wantRelease: "ok", wantDaemon: "ok"},
		{name: "master online", build: "current", doctor: "ready", config: checkMaster, reach: "true", wantRelease: "ok", wantDaemon: "ok"},
		{name: "newer release", build: "newer", doctor: "ready", config: checkAttached, reach: "true", wantRelease: "ok", wantDaemon: "ok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCheckFixture(t)
			if tc.build != "" {
				f.write("outpost", fakeOutpost)
			}
			if tc.config != "" {
				f.write("matrix/agent.json", tc.config)
			}
			f.env["FIXTURE_BUILD"], f.env["FIXTURE_DOCTOR"], f.env["FIXTURE_REACH"] = tc.build, tc.doctor, tc.reach
			result, raw, _ := f.run()
			if status, _ := result.row(t, "release"); status != tc.wantRelease {
				t.Errorf("release status should be %q: %s", tc.wantRelease, raw)
			}
			if status, _ := result.row(t, "daemon"); status != tc.wantDaemon {
				t.Errorf("daemon status should be %q: %s", tc.wantDaemon, raw)
			}
			if tc.wantNext == "" {
				if result.Next != nil || result.Have != result.Total {
					t.Fatalf("expected all checks green: %s", raw)
				}
			} else if result.next() != tc.wantNext {
				t.Fatalf("expected next step %q: %s", tc.wantNext, raw)
			}
		})
	}
}

func TestOutpostCheckAgentSessionJSON(t *testing.T) {
	f := newCheckFixture(t)
	// Reproduce an agent started by its vendor CLI with no Bashy identity.
	for _, name := range []string{
		"BASHY_PRINCIPAL", "BASHY_INSTANCE", "BASHY_INSTANCE_UUID", "BASHY_AGENT",
		"BASHY_AGENT_ID", "WEAVE_AGENT", "WEAVE_CONDUCTOR", "BASHY_ADHOC_IDENTITY",
		"BASHY_SESSION_CLAIM",
	} {
		f.env[name] = ""
	}
	f.env["CLAUDECODE"] = "1"
	f.env["CLAUDE_CODE_SESSION_ID"] = "session-one"

	// The agent identity contract names this session on stderr once. Both
	// invocations must return a complete Outpost check JSON document on stdout.
	const banner = `bashy: this claude session is claude-8e84f3ea — others reach it with ` +
		"`bashy mb send claude-8e84f3ea \"...\"`; read with `bashy inbox`\n"
	if _, _, stderr := f.run(); !strings.Contains(stderr, banner) {
		t.Fatalf("expected identity banner on stderr, got %q", stderr)
	}
	if _, _, stderr := f.run(); strings.Contains(stderr, banner) {
		t.Fatalf("identity banner repeated on stderr: %q", stderr)
	}
}

// Case 1: every outpost process is listed with its OS user, version, pairing
// name and admin port; with two users, the next step keeps the paired one that
// serves the admin port and stops and removes the other.
func TestOutpostCheckTwoUsers(t *testing.T) {
	for _, target := range checkOSes {
		t.Run(target.name, func(t *testing.T) {
			me := currentUser(t)
			f := newCheckFixture(t)
			keep := f.write("outpost", fakeOutpost)
			other := f.write("stray/outpost", "#!/bin/sh\necho 'a32ccba (go1.27.4) built 2026-11-22'\n")
			f.write("matrix/agent.json", checkAttached)
			f.env["FIXTURE_UNAME"], f.env["FIXTURE_REACH"] = target.uname, "true"
			want := "sudo kill 200 && sudo rm -f -- '" + other + "'"
			switch target.name {
			case "linux":
				f.env["FIXTURE_PS"] = "root 1 /sbin/init\n" + me + " 100 " + keep + " supervisord\nbob 200 " + other + " start"
				f.env["FIXTURE_SS"] = `LISTEN 0 4096 127.0.0.1:17777 0.0.0.0:* users:(("outpost",pid=100,fd=7))`
			case "macos":
				f.env["FIXTURE_PS"] = "root 1 /sbin/launchd\n" + me + " 100 " + keep + " supervisord\nbob 200 " + other + " start"
				f.env["FIXTURE_LSOF"] = "p100\nf7"
			case "windows":
				f.env["FIXTURE_POWERSHELL"] = me + "|100|" + keep + "\r\nbob|200|" + other + "\r"
				f.env["FIXTURE_NETSTAT"] = "  TCP    0.0.0.0:445      0.0.0.0:0    LISTENING    4\r\n  TCP    127.0.0.1:17777  0.0.0.0:0    LISTENING    100\r"
				want = "Stop-Process -Id 200 -Force; Remove-Item -LiteralPath '" + strings.ReplaceAll(other, "/", `\`) + "' -Force"
			}
			result, raw, _ := f.run()
			if len(result.Processes) != 2 {
				t.Fatalf("expected both outpost processes: %s", raw)
			}
			first, second := result.Processes[0], result.Processes[1]
			if first.PID != 100 || first.User != me || first.Version != "v1.0.0-rc.41" || first.Pairing != "fixture-host" ||
				first.AdminPort == nil || *first.AdminPort != 17777 || first.Path != keep {
				t.Errorf("serving process: %+v: %s", first, raw)
			}
			if second.PID != 200 || second.User != "bob" || second.Version != "a32ccba" || second.Pairing != "unknown" ||
				second.AdminPort != nil || second.Path != other {
				t.Errorf("other process: %+v: %s", second, raw)
			}
			status, detail := result.row(t, "processes")
			if status != "add" || !strings.Contains(detail, "keep "+me+"'s (pid 100, paired as fixture-host, holds admin port 17777)") ||
				!strings.Contains(detail, "stop and remove bob (pid 200)") {
				t.Errorf("processes row: %s", raw)
			}
			if result.next() != want {
				t.Fatalf("expected next step %q: %s", want, raw)
			}
		})
	}
}

// Case 2: another outpost before the installed pair on PATH (Windows: in
// System32) is reported with the admin command that removes it.
func TestOutpostCheckShadowingCopy(t *testing.T) {
	for _, target := range checkOSes {
		t.Run(target.name, func(t *testing.T) {
			f := newCheckFixture(t)
			f.write("matrix/agent.json", checkAttached)
			f.env["FIXTURE_UNAME"], f.env["FIXTURE_REACH"] = target.uname, "true"
			var shadow, want string
			if target.name == "windows" {
				f.write("outpost", fakeOutpost)
				f.env["SYSTEMROOT"] = filepath.Join(f.dir, "Windows")
				shadow = f.write("Windows/System32/outpost.exe", fakeOutpost)
				want = "Remove-Item -LiteralPath '" + strings.ReplaceAll(shadow, "/", `\`) + "' -Force"
			} else {
				// The installed pair is the running bashy and the outpost beside it.
				pair := filepath.Join(f.dir, "pair")
				f.write("pair/outpost", fakeOutpost)
				f.bin = filepath.Join(pair, "bashy")
				linkOrCopy(t, bashyBin(t), f.bin)
				shadow = f.write("stale/outpost", fakeOutpost)
				f.path = f.dir + ":" + filepath.Join(f.dir, "stale") + ":" + pair + ":/usr/bin:/bin"
				want = "sudo rm -f -- '" + shadow + "'"
			}
			result, raw, _ := f.run()
			if status, detail := result.row(t, "path"); status != "add" || !strings.Contains(detail, "runs before the installed copy") {
				t.Errorf("path row: %s", raw)
			}
			if result.next() != want {
				t.Fatalf("expected next step %q: %s", want, raw)
			}
			// Without the shadowing copy the same computer is all green.
			if err := os.Remove(shadow); err != nil {
				t.Fatal(err)
			}
			if result, raw, _ = f.run(); result.Next != nil || result.Have != result.Total {
				t.Fatalf("expected all checks green: %s", raw)
			}
		})
	}
}

func linkOrCopy(t *testing.T, from, to string) {
	t.Helper()
	if os.Link(from, to) == nil {
		return
	}
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY, 0700)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

// Case 3: a build that rejects --json is never passed a flag; the check reads
// its plain status, doctor and version text and puts the upgrade first.
func TestOutpostCheckOldBuildRejectsJSON(t *testing.T) {
	for _, target := range checkOSes {
		t.Run(target.name, func(t *testing.T) {
			f := newCheckFixture(t)
			f.write("outpost", fakeOutpost)
			f.env["FIXTURE_UNAME"], f.env["FIXTURE_BUILD"] = target.uname, "rc15"
			result, raw, _ := f.run()
			want := checkInstall
			if target.name == "windows" {
				want = checkInstallWindows
			}
			if status, detail := result.row(t, "release"); status != "add" || !strings.HasPrefix(detail, "too old: upgrade") {
				t.Errorf("release row: %s", raw)
			}
			if status, _ := result.row(t, "daemon"); status != "ok" {
				t.Errorf("the daemon should be read from the plain text: %s", raw)
			}
			if result.next() != want {
				t.Fatalf("expected next step %q: %s", want, raw)
			}
			calls, err := os.ReadFile(f.env["FIXTURE_LOG"])
			if err != nil {
				t.Fatal(err)
			}
			for call := range strings.SplitSeq(strings.TrimSpace(string(calls)), "\n") {
				if strings.Contains(call, "-") {
					t.Errorf("old build was passed a flag: outpost %s", call)
				}
			}
			for _, call := range []string{"help doctor", "doctor", "version", "status"} {
				if !strings.Contains("\n"+string(calls), "\n"+call+"\n") {
					t.Errorf("expected a plain `outpost %s` call, got:\n%s", call, calls)
				}
			}
		})
	}
}

// Case 4: an owned host record offline for over 7 days is reported with the
// date it was last seen and the removal step.
func TestOutpostCheckStaleHostRecord(t *testing.T) {
	for _, target := range checkOSes {
		t.Run(target.name, func(t *testing.T) {
			f := newCheckFixture(t)
			f.write("outpost", fakeOutpost)
			f.write("matrix/agent.json", checkAttached)
			recent := time.Now().UTC().Add(-24 * time.Hour).Format(time.RFC3339)
			f.env["FIXTURE_UNAME"] = target.uname
			f.env["FIXTURE_PEERS"] = `{"peers":[
				{"host":"fixture-host","owned":true,"online":true,"last_seen":"` + recent + `"},
				{"host":"recent-box","owned":true,"online":false,"last_seen":"` + recent + `"},
				{"host":"shared-box","owned":false,"shared":true,"online":false,"last_seen":"2026-01-02T08:00:00Z"},
				{"host":"old-laptop","owned":true,"online":false,"last_seen":"2026-01-05T08:00:00.5Z"}]}`
			result, raw, _ := f.run()
			if status, detail := result.row(t, "hosts"); status != "check" || detail != "old-laptop not seen since 2026-01-05, probably uninstalled" {
				t.Errorf("hosts row: %s", raw)
			}
			const want = "open https://satellite.example.invalid/ signed in to your account and remove host old-laptop"
			if result.next() != want {
				t.Fatalf("expected next step %q: %s", want, raw)
			}
		})
	}
}

// Case 5: a boot service that runs as another OS user, or whose registration
// answers access denied, is installed as that user and not as the current one.
func TestOutpostCheckServiceOfAnotherUser(t *testing.T) {
	const runAs = "sudo -- \"$(command -v outpost)\" service install --system --run-as bob"
	const windowsRunAs = `runas /user:bob "outpost service install --system"`
	for _, tc := range []struct {
		name, uname, doctor, tool, output, exit, wantNext string
	}{
		{name: "linux unit user", uname: "Linux", doctor: "stopped", tool: "SYSTEMCTL", output: "User=bob", wantNext: runAs},
		{name: "macos daemon user", uname: "Darwin", doctor: "stopped", tool: "LAUNCHCTL", output: "system/io.dhnt.outpost = {\n\tusername = bob\n\tstate = not running\n}", wantNext: runAs},
		{name: "windows task owner", uname: "MINGW64_NT-10.0-26100", doctor: "stopped", tool: "SCHTASKS", output: "TaskName:      \\outpost\r\nRun As User:   FIXTURE\\bob\r\nStatus:        Ready\r", wantNext: windowsRunAs},
		{name: "windows access denied", uname: "MINGW64_NT-10.0-26100", doctor: "hidden", tool: "SCHTASKS", output: "ERROR: Access is denied.\r", exit: "1", wantNext: windowsRunAs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			me := currentUser(t)
			f := newCheckFixture(t)
			keep := f.write("outpost", fakeOutpost)
			f.env["FIXTURE_UNAME"], f.env["FIXTURE_DOCTOR"] = tc.uname, tc.doctor
			f.env["FIXTURE_"+tc.tool] = tc.output
			if tc.exit != "" {
				// A denied task names no owner; the outpost process of the other user does.
				f.env["FIXTURE_"+tc.tool+"_RC"] = tc.exit
				f.env["FIXTURE_POWERSHELL"] = "bob|200|" + keep + "\r"
			}
			result, raw, _ := f.run()
			status, detail := result.row(t, "boot service")
			if status != "add" || !strings.Contains(detail, "run `outpost service install` as bob") {
				t.Errorf("boot service row: %s", raw)
			}
			if tc.exit != "" && !strings.Contains(detail, "access denied") {
				t.Errorf("boot service row should name the denial: %s", raw)
			}
			if result.next() != tc.wantNext || strings.Contains(result.next(), me) {
				t.Fatalf("expected next step %q: %s", tc.wantNext, raw)
			}
		})
	}
}
