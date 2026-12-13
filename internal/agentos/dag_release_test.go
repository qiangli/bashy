package agentos

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDagMdReleaseTargets(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("manager uses Unix test transports")
	}
	_, doc := readRepoDagMd(t)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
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
	for _, name := range []string{"release-manager.sh", "release-dist-remote.sh", "release-qa-unix.sh", "release-qa-windows.ps1", "release-signing-status.py"} {
		data, err := os.ReadFile(filepath.Join(root, "scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		write("scripts/"+name, string(data))
	}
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
printf '%s' "${0##*/}" >> "$CALLS.${0##*/}.$$"
for arg do printf '|%s' "$arg" >> "$CALLS.${0##*/}.$$"; done
printf '\n' >> "$CALLS.${0##*/}.$$"
case "${0##*/}:$1" in
  git:clone) mkdir "$3"; if [ "$3" = bashy ]; then cp "$FIXTURE/go.mod" bashy/go.mod; fi;;
  git:-C) if [ "$3" = rev-parse ]; then echo "$COMMIT"; fi;;
  git:rev-parse) echo "$COMMIT";;
  bashy:dag) printf '%s\n' "$*" >> "$FIXTURE/stages"
    case "$*" in *"go mod verify"*) [ -z "${FAIL_VERIFY:-}" ];; esac;;
  git:notes) [ "$3" != show ];;
  git:update-ref) cat >> "$CALLS.${0##*/}.$$";;
  ssh:*) if [ "$2" = role-g ]; then
      /bin/bash -s -- "$TAG" "$COMMIT" github.com/example/bashy
    else
      cat >> "$CALLS.${0##*/}.$$"
      [ "$2" != "${FAIL_HOST:-}" ]
    fi;;
esac
`
	for _, name := range []string{"fakebin/bashy", "fakebin/ssh", "fakebin/git", "fakebin/gh", "fakebin/curl", "scripts/go-tool.sh", "scripts/verify-release-asset-set.sh"} {
		write(name, shim)
	}
	t.Chdir(dir)
	t.Setenv("PATH", filepath.Join(dir, "fakebin")+":"+os.Getenv("PATH"))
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
		write("dag.md", "## Tasks\n\n"+extractDagTargetSection(t, doc, target))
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
			"ssh|--|role-g|wsl -d test-distro -u root -- bashy -s -- " + tag + " " + sha,
			"git|-C|bash|checkout|--detach|111111111111",
			"git|-C|outpost|checkout|--detach|v0.1.0",
			"git|-C|yoke|checkout|--detach|333333333333",
			"go mod verify",
			"dag receipt",
		}},
		{"release-publish", "draft", []string{
			"git|notes|--ref=refs/notes/bashy-local-gates|add|-F|receipt|" + sha,
			"git|push|--atomic|origin|" + sha + ":refs/notes/bashy-local-gates|" + sha + ":refs/tags/" + tag,
			"gh|release|create|" + tag + "|--verify-tag|--draft|--prerelease",
			"dist/assets/checksums.txt",
			"gh|workflow|run|release.yml|--ref|" + tag + "|-f|evidence_commit=" + sha,
		}},
		{"release-qa", "Linux bridge", []string{
			"ssh|--|role-l|bash -s -- linux " + tag,
			"ssh|--|role-m|bash -s -- darwin " + tag,
			"ssh|--|role-w|powershell.exe|-NoProfile|-NonInteractive|-EncodedCommand",
			"git|update-ref|--stdin",
			"update refs/qa/v2.3.4-rc.7/windows " + sha,
		}},
		{"release-promote", "tier verdict", []string{
			"releaseeligibility|--tier-verdict",
			"git|push|--atomic|origin|" + sha + ":refs/qa/v2.3.4-rc.7/linux",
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
	order := []string{"go mod download", "go build", "go mod verify", "dag dist", "go mod verify", "dag receipt"}
	if len(lines) != len(order) {
		t.Fatalf("unexpected stages: %s", stages)
	}
	for i, step := range order {
		if !strings.Contains(lines[i], step) {
			t.Fatalf("stage %d: want %s, got %s", i, step, lines[i])
		}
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
*) exit 1;;
esac
`)
	write("powershell.exe", `#!/bin/sh
case "$*" in *"Expand-Archive -ErrorAction Stop -LiteralPath 'bashy-windows-amd64.zip' -DestinationPath ."*) ;; *) exit 1;; esac
cat > bashy.exe <<'BIN'
#!/bin/sh
case "$1" in
--version) echo 'bashy-v2.3.4';;
-c) echo runtime-ok;;
curl) echo 'curl fixture';;
*) exit 1;;
esac
BIN
chmod +x bashy.exe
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
	body, err := os.ReadFile("../../scripts/release-qa-unix.sh")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	write("lane", strings.ReplaceAll(string(body), "/etc/containers", `"$FIXTURE/etc"`))
	write("uname", "#!/bin/sh\necho Linux\n")
	write("sudo", "#!/bin/sh\nshift\nexec \"$@\"\n")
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
src:fetch) mkdir "$HOME/checkout";;
src:path) echo "$HOME/checkout";;
git:rev-parse) echo "$COMMIT";;
dag:qa) test "$3" = BASHY_TEST_VERSION=v2.3.4-dev;;
oci:run) case "$*" in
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
			if out, err := exec.Command("bash", filepath.Join(dir, "lane"), "linux", "v2.3.4-dev", commit).CombinedOutput(); (err == nil) != (test.status == "0") {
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
