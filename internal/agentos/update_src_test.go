package agentos

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
)

// The installed fixture delegates only the src command to the real dispatcher.
// The fixture scripts handle build and install without compiling bashy.
func TestUpdateSrcUpgradeChild(t *testing.T) {
	if os.Getenv("BASHY_UPDATE_TEST_CHILD") != "1" {
		return
	}
	i := slices.Index(os.Args, "--")
	if i < 0 || len(os.Args[i+1:]) < 3 || os.Args[i+1] != "src" || os.Args[i+3] != "bashy" {
		t.Fatalf("unexpected update child arguments: %q", os.Args)
	}
	os.Exit(runSrc(os.Args[i+2:]))
}

func TestUpdateRefreshesHostSource(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("update fixture uses Unix shell executables")
	}
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is required for the local fixtures")
	}
	update, err := fs.ReadFile(adapterembed.FS, "examples/update/update.bsh")
	if err != nil {
		t.Fatal(err)
	}
	testBin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"clean", "dirty", "dry-run", "missing", "managed-build-source"} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			bin := filepath.Join(home, "bin")
			installDir := filepath.Join(home, "installed bin")
			seed := filepath.Join(home, "seed", "bashy")
			host := filepath.Join(home, "src", "bashy")
			managed := filepath.Join(home, "src", "github.com", "qiangli", "bashy")
			build := filepath.Join(home, "update", "build")
			t.Setenv("HOME", home)
			t.Setenv("BASHY_HOME", home)
			t.Setenv("BASHY_OFFLINE", "1")
			t.Setenv("BASHY_UPDATE_ALLOW_AGENT", "1")
			t.Setenv("BASHY_UPDATE_REPO", seed)
			t.Setenv("BASHY_UPDATE_TEST_BIN", testBin)
			t.Setenv("DHNT_BIN_DIR", " "+installDir+" ")
			t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
			t.Setenv("GIT_ALLOW_PROTOCOL", "file")
			t.Setenv("PATH", strings.Join([]string{bin, filepath.Dir(gitPath), "/usr/bin", "/bin"}, string(os.PathListSeparator)))

			write := func(path, contents string, mode os.FileMode) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(contents), mode); err != nil {
					t.Fatal(err)
				}
			}
			git := func(args ...string) string {
				t.Helper()
				out, err := exec.Command(gitPath, args...).CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
				return strings.TrimSpace(string(out))
			}
			git("init", "-b", "main", seed)
			commit := func(body string) string {
				t.Helper()
				write(filepath.Join(seed, "README.md"), body, 0o644)
				git("-C", seed, "add", "README.md")
				git("-C", seed, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", body)
				return git("-C", seed, "rev-parse", "HEAD")
			}
			old := commit("old source")
			if name != "missing" {
				git("clone", seed, host)
				git("-C", host, "checkout", "-b", "pristine")
			}
			target := commit("installed source")
			commit("newer than the installed ref")
			if name == "dirty" {
				write(filepath.Join(host, "README.md"), "local work", 0o644)
			}

			write(filepath.Join(bin, "bashy"), `#!/bin/sh
set -eu
case "$1" in
--version) echo old-fixture ;;
src) export BASHY_UPDATE_TEST_CHILD=1; exec "$BASHY_UPDATE_TEST_BIN" -test.run='^TestUpdateSrcUpgradeChild$' -- "$@" ;;
dag) test "$2" = build; mkdir -p bin; cp "$HOME/new-bashy" bin/bashy ;;
go)
	test "$2 $3 $4 $5 $6 $7 $8" = "run ./tools/installbashy -bash bin/bash -bashy bin/bashy -dir"
	mkdir -p "$9"
	cp bin/bashy "$9/bashy"
	;;
*) exit 99 ;;
esac
`, 0o755)
			write(filepath.Join(home, "new-bashy"), `#!/bin/sh
set -eu
if [ "$1" = --version ]; then
	echo new-fixture
	exit 0
fi
export BASHY_UPDATE_TEST_CHILD=1
exec "$BASHY_UPDATE_TEST_BIN" -test.run='^TestUpdateSrcUpgradeChild$' -- "$@"
`, 0o755)
			script := filepath.Join(home, "update.bsh")
			write(script, string(update), 0o644)
			args := []string{"--bashsharp", script, "--ref", target}
			if name == "dry-run" {
				args = append(args, "--dry-run")
			}
			if name == "managed-build-source" {
				args = append(args, "--src", host)
			}
			cmd := exec.Command(testBin, args...)
			cmd.Dir = home
			cmd.Env = append(os.Environ(), adapterExecEnv+"=1")
			out, err := cmd.CombinedOutput()
			if name == "managed-build-source" {
				if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 4 ||
					!strings.Contains(string(out), "is the host source checkout") {
					t.Fatalf("update: %v\n%s", err, out)
				}
				if isDirPath(host) || isDirPath(build) || isDirPath(installDir) {
					t.Fatal("update built or installed from the managed source")
				}
				if got := git("-C", managed, "rev-parse", "HEAD"); got != old {
					t.Fatalf("managed HEAD = %s, want %s", got, old)
				}
				return
			}
			if err != nil {
				t.Fatalf("update: %v\n%s", err, out)
			}
			requireOutput := func(want string) {
				t.Helper()
				if !strings.Contains(string(out), want) {
					t.Errorf("update output missing %q:\n%s", want, out)
				}
			}
			absent := func(path string) {
				t.Helper()
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Errorf("%s should be absent, stat error = %v", path, err)
				}
			}
			if name == "dry-run" {
				requireOutput("would refresh the managed Bashy checkout")
				absent(managed)
				requireOutput(target)
				absent(installDir)
				absent(build)
				absent(filepath.Join(home, "log"))
				backups, err := filepath.Glob(filepath.Join(bin, "bashy.bak-*"))
				if err != nil || len(backups) != 0 {
					t.Errorf("dry-run backups = %v, %v", backups, err)
				}
			} else {
				requireOutput("now  new-fixture")
				if got := git("-C", build, "rev-parse", "HEAD"); got != target {
					t.Errorf("build HEAD = %s, want %s", got, target)
				}
			}
			if name == "missing" {
				requireOutput("no host source checkout at " + managed)
				absent(host)
				return
			}

			wantSHA, wantBody := old, "old source"
			switch name {
			case "clean":
				wantSHA, wantBody = target, "installed source"
				absent(host)
				host = managed
				requireOutput("upgraded bashy")
			case "dirty":
				wantBody = "local work"
				absent(managed)
				requireOutput("working tree is not clean (uncommitted changes: README.md)")
				requireOutput("bashy src upgrade bashy " + target)
			}
			for _, ref := range []string{"HEAD", "pristine"} {
				if got := git("-C", host, "rev-parse", ref); got != wantSHA {
					t.Errorf("host %s = %s, want %s", ref, got, wantSHA)
				}
			}
			if body, err := os.ReadFile(filepath.Join(host, "README.md")); err != nil || string(body) != wantBody {
				t.Errorf("host README.md = %q, %v, want %q", body, err, wantBody)
			}
			if name != "clean" {
				out, err := exec.Command(gitPath, "-C", host, "cat-file", "-e", target+"^{commit}").CombinedOutput()
				if err == nil {
					t.Errorf("host fetched the target commit: %s", out)
				}
			}
		})
	}
}
