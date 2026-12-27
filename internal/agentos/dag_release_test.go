package agentos

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/dag"
)

func TestDagMdReleaseTargets(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("manager uses Unix test transports")
	}
	_, doc := readRepoDagMd(t)
	dir := t.TempDir()
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, sub := range []string{"scripts", "dist/assets", "fakebin"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0755); err != nil {
			t.Fatal(err)
		}
	}
	helper, err := os.ReadFile("../../scripts/release-ssh.sh")
	if err != nil {
		t.Fatal(err)
	}
	write("scripts/release-ssh.sh", string(helper))
	timeoutBin, err := exec.LookPath("bashy")
	if err != nil {
		t.Fatal(err)
	}
	// The host's bashy can be another release. It stores its own source under
	// BASHY_HOME, and later tests would build their adapters from it, so the
	// shim below gives it a home of its own.
	t.Setenv("TIMEOUT_BINARY", timeoutBin)
	t.Setenv("BASHY_RELEASE_SSH", "")
	t.Setenv("BASHY_RELEASE_FROM", "")
	t.Setenv("BASHY_RELEASE_LANE_TIMEOUT", "")
	write("fakebin/ssh", "#!/bin/sh\nexec \"$FIXTURE/fakebin/bashy\" ssh \"$@\"\n")
	write("go.mod", `module github.com/example/bashy
require (
	github.com/example/bash v0.0.0-20000101000000-111111111111
	github.com/example/outpost v0.1.0
	github.com/example/yoke v0.0.0-20000101000000-333333333333
)
`)
	write("notes", "Signing: darwin.signed=false windows.signed=false\n")
	write("dist/assets/checksums.txt", "")
	shim := `#!/bin/sh
verb=$1
shift
log="$CALLS.${verb##*/}.$$"
printf '%s' "$verb" >> "$log"
for arg do printf '|%s' "$arg" >> "$log"; done
printf '\n' >> "$log"
case "$verb:$1" in
  git:clone) mkdir "$3"; if [ "$3" = bashy ]; then cp "$FIXTURE/go.mod" bashy/go.mod; fi;;
  git:-C) if [ "$3" = rev-parse ]; then echo "$COMMIT"; fi;;
  git:rev-parse) echo "$COMMIT";;
  git:remote) echo git@github.com:example/bashy.git;;
  dag:*) printf '%s\n' "dag $*" >> "$FIXTURE/stages"
    case "$*" in *"go mod verify"*) [ -z "${FAIL_VERIFY:-}" ];; esac;;
  scripts/go-tool.sh:release) if [ "$2" = evidence-note ]; then echo "$COMMIT"; fi;;
  timeout:*) BASHY_HOME="$FIXTURE/installed-home" exec "$TIMEOUT_BINARY" timeout "$@";;
  gh:release) if [ "$2" = view ]; then echo v2.3.3; fi;;
  ssh:-o|outpost:ssh)
    if [ "$verb" = ssh ]; then host=$4; else host=$2; fi
    if [ "$host" = "${HANG_HOST:-}" ]; then exec sleep 30; fi
    if [ "$host" = role-g ]; then
      exec "$TEST_BINARY" -test.run '^TestReleaseRemoteInterpreter$' -- "$TAG" "$COMMIT" github.com/example/bashy
    else
      cat >> "$log"
      [ "$host" != "${FAIL_HOST:-}" ]
    fi;;
esac
`
	fakeBashy := filepath.Join(dir, "fakebin", "bashy")
	write("fakebin/bashy", shim)
	setReleaseTestBinary(t, fakeBashy)

	t.Chdir(dir)
	t.Setenv("PATH", filepath.Join(dir, "fakebin")+":"+os.Getenv("PATH"))
	t.Setenv("GH_REPO", "")
	t.Setenv("CALLS", filepath.Join(dir, "call"))
	t.Setenv("TMPDIR", dir)
	t.Setenv("FIXTURE", dir)
	tag := "v2.3.4-rc.7-dev"
	sha := strings.Repeat("b", 40)
	url := "https://example.invalid/verdict/" + strings.Repeat("c", 40) + "/tier.json"
	for key, val := range map[string]string{
		"TAG":                       tag,
		"COMMIT":                    sha,
		"DIST":                      "dist",
		"RECEIPT":                   "receipt",
		"NOTES":                     "notes",
		"TIER_VERDICT":              url,
		"BASHY_RELEASE_GATE_PREFIX": "wsl -d test-distro -u root --",
		"BASHY_RELEASE_GATE_HOST":   "role-g",
		"BASHY_QA_LINUX":            "role-l",
		"BASHY_QA_MACOS":            "role-m",
		"BASHY_QA_WINDOWS":          "role-w",
	} {
		t.Setenv(key, val)
	}
	run := func(target string, dry, success bool) string {
		t.Helper()
		section := extractDagTargetSection(t, doc, target)
		if !strings.Contains(section, "\n```bsh\n") {
			t.Fatalf("%s must run as Bash#", target)
		}
		write("dag.md", "## Tasks\n\n"+section)
		args := []string{"--force", "--no-journal"}
		if dry {
			args = append(args, "--dry-run")
		}
		var out, stderr bytes.Buffer
		rc := runDagDispatch(append(args, target), &out, &stderr)
		if (rc == 0) != success {
			t.Fatalf("%s rc=%d\n%s%s", target, rc, out.String(), stderr.String())
		}
		return out.String() + stderr.String()
	}
	calls := func() string {
		var all strings.Builder
		files, err := filepath.Glob("call.*")
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			all.Write(data)
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
		}
		return all.String()
	}
	for _, tc := range []struct {
		target, plan string
		want         []string
	}{
		{"release-dist", "preload", []string{
			"ssh|-o|BatchMode=yes|--|role-g|wsl -d test-distro -u root -- bashy --bashsharp -s -- " + tag + " " + sha,
			"git|-C|bash|checkout|--detach|111111111111",
			"git|-C|outpost|checkout|--detach|v0.1.0",
			"git|-C|yoke|checkout|--detach|333333333333",
			"go mod verify",
			"dag receipt",
		}},
		{"release-publish", "draft", []string{
			"release|evidence-note|" + sha + "|receipt",
			"release|push-atomic|" + sha + ":refs/notes/bashy-local-gates|" + sha + ":refs/tags/" + tag,
			"gh|release|create|" + tag + "|--verify-tag|--draft|--prerelease",
			"dist/assets/checksums.txt",
			"gh|workflow|run|release.yml|--ref|" + tag + "|-f|evidence_commit=" + sha,
		}},
		{"release-qa", "Linux bridge", []string{
			"ssh|-o|BatchMode=yes|--|role-l|bashy --bashsharp -s -- linux " + tag,
			"ssh|-o|BatchMode=yes|--|role-m|bashy --bashsharp -s -- darwin " + tag,
			"ssh|-o|BatchMode=yes|--|role-w|bashy --bashsharp -s -- windows " + tag,
			"git|update-ref|refs/qa/v2.3.4-rc.7/windows|" + sha,
		}},
		{"release-promote", "tier verdict", []string{
			"releaseeligibility|--tier-verdict",
			"release|push-atomic|" + sha + ":refs/qa/v2.3.4-rc.7/linux",
			sha + ":refs/tags/v2.3.4-rc.7",
			"gh|workflow|run|promote.yml|--ref|v2.3.4-rc.7|-f|version=v2.3.4-rc.7|-f|required_os=linux darwin windows|-f|tier_verdict=" + url,
		}},
	} {
		if plan := run(tc.target, true, true); !strings.Contains(plan, tc.plan) || calls() != "" {
			t.Fatalf("unexpected dry run %s", plan)
		}
		run(tc.target, false, true)
		got := calls()
		for _, want := range tc.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s missing %q in %s", tc.target, want, got)
			}
		}
	}
	stages, err := os.ReadFile("stages")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(stages)), "\n")
	order := []string{"go mod download", "release closure preload", "release closure verify", "go mod verify", "dag dist", "go mod verify", "dag receipt"}
	if len(lines) != len(order) {
		t.Fatalf("unexpected stages: %s", stages)
	}
	for i, step := range order {
		if !strings.Contains(lines[i], step) {
			t.Fatalf("stage %d: want %s, got %s", i, step, lines[i])
		}
	}
	if !strings.Contains(lines[2], "go build") {
		t.Fatalf("preflight stage lost its build: %s", lines[2])
	}
	for _, closure := range []string{"release closure preload", "release closure verify", "release closure receipt"} {
		if !strings.Contains(string(stages), closure) {
			t.Fatalf("missing closure step %q in stages: %s", closure, stages)
		}
	}
	write("notes", "Signing: darwin.signed=true windows.signed=false\nSigning: darwin.signed=false windows.signed=false\n")
	run("release-publish", false, false)
	if got := calls(); strings.Contains(got, "evidence-note") || strings.Contains(got, "gh|") {
		t.Fatalf("ambiguous notes caused publication: %s", got)
	}
	t.Setenv("FAIL_VERIFY", "1")
	run("release-dist", false, false)
	if got := calls(); strings.Contains(got, "|dag|dist|") || strings.Contains(got, "dag receipt") {
		t.Fatal("failed verification continued: " + got)
	}
	t.Setenv("TIER_VERDICT", "https://example.invalid/main/verdict.json")
	run("release-promote", false, false)
	if calls() != "" {
		t.Fatal("unpinned verdict caused external actions")
	}
	t.Setenv("FAIL_HOST", "role-l")
	run("release-qa", false, false)
	if strings.Contains(calls(), "update-ref") {
		t.Fatal("failed QA authored refs")
	}
	t.Run("opt-in outpost and timeout", func(t *testing.T) {
		t.Setenv("BASHY_RELEASE_SSH", "bashy outpost ssh")
		t.Setenv("BASHY_RELEASE_FROM", "v2.3.2")
		t.Setenv("BASHY_RELEASE_LANE_TIMEOUT", "1s")
		t.Setenv("HANG_HOST", "role-w")
		if out := run("release-qa", false, false); !strings.Contains(out, "windows timed out after 1s") {
			t.Fatal(out)
		}
		got := calls()
		if !strings.Contains(got, "outpost|ssh|role-w|--|") || !strings.Contains(got, sha+" v2.3.2") || strings.Contains(got, "gh|release|view") || strings.Contains(got, "update-ref") {
			t.Fatal(got)
		}
	})
	for _, key := range []string{"BASHY_QA_LINUX", "BASHY_QA_MACOS", "BASHY_QA_WINDOWS", "BASHY_RELEASE_GATE_HOST"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "")
			target := "release-qa"
			if key == "BASHY_RELEASE_GATE_HOST" {
				target = "release-dist"
			}
			if out := run(target, false, false); !strings.Contains(out, "set "+key) || calls() != "" {
				t.Fatal(out)
			}
		})
	}
}

func TestDagMdReleaseUpgradeFixture(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture installers")
	}
	cmd := exec.Command("sh", "../../scripts/test-release-qa-lane.sh")
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "test-release-qa-lane: PASS") {
		t.Fatalf("upgrade fixtures: %v\n%s", err, out)
	}
}

// uname on native Windows reports Windows_NT. Exercise the real target through
// its checksum lookup and smoke, substituting only the platform and transport.
func TestDagMdReleaseQAWindowsArchive(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixtures")
	}
	_, doc := readRepoDagMd(t)
	dir := t.TempDir()
	t.Chdir(dir)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	write("dag.md", "## Tasks\n\n"+extractDagTargetSection(t, doc, "qa"))
	write("bashy", `#!/bin/sh
case "$1:$2" in
uname:-s) echo Windows_NT;;
uname:-m) echo x86_64;;
curl:-fsSL)
  case "$4" in
    bashy-windows-amd64.zip) echo fixture > "$4";;
    checksums.txt) echo 'fixture-hash  bashy-windows-amd64.zip' > "$4";;
    *) exit 1;;
  esac;;
sha256sum:*) echo "fixture-hash  $2";;
*/scripts/go-tool.sh:release)
test "$3 $4" = "windows-qa-binary bashy-windows-amd64.zip" || exit 1
cat <<'BIN'
#!/bin/sh
case "$1" in
--version) echo 'bashy-v2.3.4';;
-c) echo runtime-ok;;
curl) echo 'curl fixture';;
*) exit 1;;
esac
BIN
;;
*) exit 1;;
esac
`)
	original := os.Args[0]
	os.Args[0] = filepath.Join(dir, "bashy")
	t.Cleanup(func() { os.Args[0] = original })
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	var out, stderr bytes.Buffer
	code := runDagDispatch([]string{"--no-journal", "--force", "qa", "BASHY_TEST_VERSION=v2.3.4-dev"}, &out, &stderr)
	if code != 0 || !strings.Contains(out.String()+stderr.String(), "PASS qa v2.3.4-dev bashy-windows-amd64.zip") {
		t.Fatalf("qa rc=%d: %s%s", code, out.String(), stderr.String())
	}
}

// Redirect the single privileged directory to a fixture. Every network and OCI
// action is a stub; real file operations exercise ownership and EXIT cleanup.
func TestDagMdReleaseQABridgeCleanup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix lane")
	}
	_, doc := readRepoDagMd(t)
	_, body, ok := strings.Cut(extractDagTargetSection(t, doc, "release-qa"), "<<'QA_LANE'\n")
	body, _, end := strings.Cut(body, "\nQA_LANE\n")
	if !ok || !end {
		t.Fatal("missing remote QA body")
	}
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	body = strings.ReplaceAll(body, "/etc/containers", `"$FIXTURE/etc"`)
	write("bashy", "#!/bin/sh\nexec \"$@\"\n")
	testBinary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("QA_KERNEL", "Linux")
	write("uname", "#!/bin/sh\necho \"$QA_KERNEL\"\n")
	write("powershell.exe", `#!/bin/sh
test "$1 $2 $3 $4 $5 $6" = "-NoProfile -NonInteractive -ExecutionPolicy Bypass -File $HOME/install.ps1" || exit 1
test "$7 $8 $9" = "-Version v2.3.4-dev -Dir" && test "${11}" = "-NoService" || exit 1
mkdir -p "${10}" && cp "$FIXTURE/candidate" "${10}/bashy.exe"
`)
	write("curl", `#!/bin/sh
cp "$FIXTURE/installer" "$4"
`)
	write("installer", `#!/bin/sh
mkdir -p "$HOME/bin"
cp "$FIXTURE/candidate" "$HOME/bin/bashy"
`)
	write("candidate", `#!/bin/sh
case "$1:$2" in
--version:) echo bashy-v2.3.4;;
-c:*) echo 42;;
src:fetch) if [ -n "${QA_LEGACY_PATH:-}" ]; then mkdir -p "$BASHY_HOME/src/$QA_LEGACY_PATH"; else mkdir "$HOME/checkout"; fi;;
src:path) [ -z "${QA_LEGACY_PATH:-}" ] || exit 1; echo "$HOME/checkout";;
git:rev-parse) echo "$COMMIT";;
self:image) test "$BASHY_SCRATCH_BIN" = "$0" && test "$3 $4" = "--version v2.3.4-dev" && echo localhost/bashy:fixture;;
script/bashy-release-qa-lane.sh:--upgrade) test "$3" = "v2.3.3:v2.3.4-dev" && test "$QA_COMMIT" = "$COMMIT" && test -f "$5";;
dag:qa) test "$3" = BASHY_TEST_VERSION=v2.3.4-dev;;
oci:run) test "$4" = --pull=never && test "$6" = localhost/bashy:fixture || exit 1
  case "$*" in
  *network=bridge*) cat "$FIXTURE/etc/containers.conf" > "$FIXTURE/observed"; exit "$BRIDGE_STATUS";;
  *network=none*) exit 0;;
  *) exit 1;; esac;;
*) exit 1;;
esac
`)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("TMPDIR", dir)
	t.Setenv("FIXTURE", dir)
	commit := strings.Repeat("d", 40)
	t.Setenv("COMMIT", commit)
	for osName, kernel := range map[string]string{"windows": "Windows_NT", "darwin": "Darwin"} {
		t.Run(osName, func(t *testing.T) {
			t.Setenv("QA_KERNEL", kernel)
			if osName == "windows" {
				t.Setenv("QA_LEGACY_PATH", "bashy")
			} else {
				t.Setenv("QA_LEGACY_PATH", "github.com/qiangli/bashy")
			}
			cmd := exec.Command(testBinary, "-test.run", "^TestReleaseRemoteInterpreter$", "--", osName, "v2.3.4-dev", commit, "v2.3.3")
			cmd.Stdin = strings.NewReader(body)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		})
	}
	for _, test := range []struct {
		name   string
		exists bool
		status string
	}{
		{"plant", false, "0"}, {"bridge-fails", false, "1"}, {"preserve", true, "0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("BRIDGE_STATUS", test.status)
			conf := filepath.Join(dir, "etc", "containers.conf")
			want := "[network]\nfirewall_driver = \"iptables\"\n"
			if test.exists {
				want = "# existing configuration\n"
				if err := os.MkdirAll(filepath.Dir(conf), 0755); err != nil {
					t.Fatal(err)
				}
				write("etc/containers.conf", want)
			}
			cmd := exec.Command(testBinary, "-test.run", "^TestReleaseRemoteInterpreter$", "--", "linux", "v2.3.4-dev", commit, "v2.3.3")
			cmd.Stdin = strings.NewReader(body)
			if out, err := cmd.CombinedOutput(); (err == nil) != (test.status == "0") {
				t.Fatalf("%v: %s", err, out)
			}
			if got, err := os.ReadFile(filepath.Join(dir, "observed")); err != nil || string(got) != want {
				t.Fatalf("bridge config %q: %v", got, err)
			}
			got, err := os.ReadFile(conf)
			if test.exists && (err != nil || string(got) != want) || !test.exists && !os.IsNotExist(err) {
				t.Fatalf("after cleanup %q: %v", got, err)
			}
			if err := os.Remove(filepath.Join(dir, "observed")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func setReleaseTestBinary(t *testing.T, fake string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_BINARY", exe)
	original := os.Args[0]
	os.Args[0] = fake
	t.Cleanup(func() { os.Args[0] = original })
}

// Run the bytes delivered over the fixture SSH connection in the same Bash#
// interpreter as the manager. The remote gets its own argv and filesystem cwd.
func TestReleaseRemoteInterpreter(t *testing.T) {
	i := 0
	for i < len(os.Args) && os.Args[i] != "--" {
		i++
	}
	if i == len(os.Args) {
		t.Skip("remote fixture subprocess")
	}
	body, err := io.ReadAll(os.Stdin)
	if err != nil {
		t.Fatal(err)
	}
	var argv []string
	for _, arg := range os.Args[i+1:] {
		argv = append(argv, shellQuote(arg))
	}
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	res := (dagBashPPInterp{}).Run(context.Background(), &dag.Task{Name: "remote", Body: "set -- " + strings.Join(argv, " ") + "\n" + string(body)}, dag.TaskIO{Dir: dir, Env: os.Environ(), Stdout: os.Stdout, Stderr: os.Stderr, Stdin: os.Stdin})
	if res.ExitCode != 0 {
		t.Fatalf("remote rc=%d: %v", res.ExitCode, res.Err)
	}
}
