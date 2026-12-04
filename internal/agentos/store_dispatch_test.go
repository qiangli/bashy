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

// Story 47152899bfdf: the embedded todo/sprint wrappers carry the in-process
// fallback, so a binary-only install never self-clones the release source to
// build them.
func TestStoreAdaptersSkipSourceFetch(t *testing.T) {
	for _, rel := range []string{"yoke/todo/todo.bsh", "yoke/sprint/sprint.bsh"} {
		if embeddedAdapterBuildsGo(rel) {
			t.Errorf("%s: embedded wrapper must carry # bashy-inproc-fallback (no self-clone, no go)", rel)
		}
	}
}

func TestTodoInprocWritesOnlyTheTodoStore(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	t.Setenv("BASHY_TODO_DIR", "")
	t.Chdir(t.TempDir())
	if code := runTodoInproc([]string{"add", "fresh-home-item", "--user"}); code != 0 {
		t.Fatalf("todo add exit = %d", code)
	}
	entries, err := os.ReadDir(filepath.Join(home, ".bashy"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "todo" {
			t.Errorf("todo add touched ~/.bashy/%s; want only ~/.bashy/todo", e.Name())
		}
	}
}

// An installed (-trimpath, -buildvcs=false) bashy on a fresh HOME, outside any
// checkout, with a poison `go` first on PATH: todo and sprint store operations
// must neither clone ~/.bashy/src/bashy nor invoke go, online or offline.
func TestTodoSprintFreshHomeTrimmedBinaryRunsWithoutGo(t *testing.T) {
	root, ok := findBashySourceRoot(".")
	if !ok {
		t.Fatal("cannot locate bashy source root")
	}
	bin := filepath.Join(t.TempDir(), "bashy")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-buildvcs=false", "-trimpath", "-o", bin, "./cmd/bashy")
	build.Dir = root
	build.Env = append(os.Environ(), "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build trimmed cmd/bashy: %v\n%s", err, out)
	}
	poisonBin := t.TempDir()
	writePoisonGo(t, poisonBin)

	for _, offline := range []bool{true, false} {
		name := "online"
		if offline {
			name = "offline"
		}
		t.Run(name, func(t *testing.T) {
			freshHome := filepath.Join(t.TempDir(), "h")
			if err := os.MkdirAll(freshHome, 0o755); err != nil {
				t.Fatal(err)
			}
			env := cleanEnvForFreshHome(freshHome, poisonBin)
			if !offline {
				env = stripEnvKey(env, "BASHY_OFFLINE")
			}
			workDir := t.TempDir()
			run := func(args ...string) string {
				t.Helper()
				cmd := exec.Command(bin, args...)
				cmd.Dir = workDir
				cmd.Env = env
				var stdout, stderr bytes.Buffer
				cmd.Stdout, cmd.Stderr = &stdout, &stderr
				err := cmd.Run()
				combined := stdout.String() + stderr.String()
				if err != nil {
					t.Fatalf("bashy %s: %v\nstdout:\n%s\nstderr:\n%s", strings.Join(args, " "), err, stdout.String(), stderr.String())
				}
				for _, bad := range []string{"UNEXPECTED GO INVOCATION", "go.mod file not found", "go: downloading"} {
					if strings.Contains(combined, bad) {
						t.Fatalf("bashy %s invoked go on a fresh HOME:\n%s", strings.Join(args, " "), combined)
					}
				}
				return stdout.String()
			}
			run("todo", "add", "fresh-home-item", "--user")
			if out := run("todo", "list", "--user", "--json"); !strings.Contains(out, "fresh-home-item") {
				t.Fatalf("todo list did not show the new item:\n%s", out)
			}
			run("sprint", "add", "fresh-home-sprint")
			if out := run("sprint", "show", "1"); !strings.Contains(out, "fresh-home-sprint") {
				t.Fatalf("sprint show did not show the new card:\n%s", out)
			}
			if _, err := os.Stat(filepath.Join(freshHome, ".bashy", "src", "bashy")); err == nil {
				t.Fatal("todo/sprint cloned bashy source into ~/.bashy/src/bashy on a fresh HOME")
			}
		})
	}
}
