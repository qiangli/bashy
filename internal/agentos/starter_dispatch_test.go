package agentos

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/room"
)

func TestColdStarterBudget(t *testing.T) {
	bin := os.Getenv("BASHY_COLD_STARTER_BINARY")
	cacheEnv := []string{"GOPROXY=off", "GOFLAGS=", "GOWORK=off"}
	if bin == "" {
		root, ok := findBashySourceRoot(".")
		if !ok {
			t.Fatal("cannot locate the source root; run go test ./internal/agentos -run TestColdStarterBudget from the checkout")
		}
		cacheCmd := exec.Command("go", "env", "GOMODCACHE", "GOCACHE")
		cacheCmd.Env = append(os.Environ(), cacheEnv...)
		cacheOut, err := cacheCmd.Output()
		caches := strings.Split(strings.TrimSpace(string(cacheOut)), "\n")
		if err != nil || len(caches) != 2 {
			t.Fatalf("cannot resolve existing Go caches: %v; run go env GOMODCACHE GOCACHE", err)
		}
		cacheEnv = append(cacheEnv, "GOMODCACHE="+caches[0], "GOCACHE="+caches[1])
		bin = filepath.Join(t.TempDir(), "bashy")
		if runtime.GOOS == "windows" {
			bin += ".exe"
		}
		build := exec.Command("go", "build", "-trimpath",
			"-ldflags", "-X github.com/bashsharp/bashsharp/cli.bashVersion=5.3.0(1)-bashy-v1.0.0",
			"-o", bin, "./cmd/bashy")
		build.Dir = root
		build.Env = append(os.Environ(), cacheEnv...)
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("cannot build release-stamped fixture: %v\n%s\nRun go build ./cmd/bashy with the pinned Go caches", err, out)
		}
	} else {
		abs, err := filepath.Abs(bin)
		if err != nil {
			t.Fatal(err)
		}
		bin = abs
		// A binary-only test host needs no Go toolchain. If it has caches
		// configured, preserve them outside the fresh homes.
		for _, key := range []string{"GOMODCACHE", "GOCACHE"} {
			dir := os.Getenv(key)
			if dir == "" {
				dir = t.TempDir()
			}
			cacheEnv = append(cacheEnv, key+"="+dir)
		}
	}

	rows := []struct {
		name       string
		args       []string
		cap        int64
		reply      string
		recordPath string
		record     []string
	}{
		{"A1", []string{"inspect", "context", "--json"}, 65536, `"system"`, "", nil},
		{"A3", []string{"kb", "search", "coldstarterquery"}, 65536, "no matching kb pages", "", nil},
		{"A4", []string{"inbox"}, 262144, "nothing new in any channel", "", nil},
		{"F2", []string{"kb", "--help"}, 65536, "Usage:", "", nil},
		{"W1", []string{"todo", "add", "--no-sprint", "cold starter task"}, 262144, "cold starter task", ".bashy/todo/*/*.md", []string{"cold starter task"}},
		{"T2", []string{"mb", "send", "codex-gpt6-sol", "cold starter message"}, 262144, "codex-gpt6-sol", ".bashy/mb/posts.jsonl", []string{"cold starter message", "codex-gpt6-luna", "codex-gpt6-sol"}},
		{"D3", []string{"claim", "--intent", "cold starter hold"}, 65536, "cold-starter", ".bashy/coord/*.json", []string{"cold-starter", "cold starter hold"}},
		{"P1", []string{"approve", "request", "--kind", "decision", "--title", "cold starter question", "--option", "yes", "--option", "no", "--json"}, 65536, `"state":"pending"`, ".bashy/ask/*/request.json", []string{"cold starter question", `"yes"`, `"no"`}},
		{"B1", []string{"self", "heal", "check"}, 262144, "release source", "", nil},
		{"L1", []string{"kb", "retro"}, 65536, "kb retro — post-task knowledge write-back", "", nil},
	}
	poison := t.TempDir()
	writePoisonGo(t, poison)
	envForHome := func(home string) []string {
		env := cleanEnvForFreshHome(home, poison)
		for _, key := range []string{"BASHY_OFFLINE", "BASHY_HINTS"} {
			env = stripEnvKey(env, key)
		}
		const proxy = "http://127.0.0.1:1"
		env = append(env, cacheEnv...)
		return append(env, "HTTP_PROXY="+proxy, "HTTPS_PROXY="+proxy, "ALL_PROXY="+proxy,
			"BASHY_ADAPTER_DEBUG=1", "GIT_CONFIG_NOSYSTEM=1", "BASHY_HELP_FORMAT=classic")
	}
	// Validate the fixture in a separate home. This also lets the OS verify a
	// newly linked executable before timing cold Bashy homes.
	versionCtx, cancelVersion := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelVersion()
	version := exec.CommandContext(versionCtx, bin, "--version")
	version.Dir, version.Env = t.TempDir(), envForHome(t.TempDir())
	if out, err := version.CombinedOutput(); err != nil || !strings.Contains(string(out), "-bashy-v") {
		t.Fatalf("fixture is not a runnable release-stamped bashy: %v\n%s\nSet BASHY_COLD_STARTER_BINARY to an installed release candidate", err, out)
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			home := t.TempDir()
			project := filepath.Join(t.TempDir(), "cold-starter")
			if err := os.Mkdir(project, 0o700); err != nil {
				t.Fatal(err)
			}
			env := envForHome(home)
			if row.name == "T2" {
				// Author attribution comes from the dispatch record, even when
				// the go test process itself runs under another vendor. Keep
				// the fixture launcher state outside the cold home.
				const sender = "codex-gpt6-luna"
				dir := t.TempDir()
				t.Setenv("BASHY_ROOM_DIR", dir)
				card := room.Card{ID: "cold-starter", PID: os.Getppid()}
				if err := card.RecordDispatch(os.Getpid(), sender); err != nil {
					t.Fatal(err)
				}
				env = append(env, "BASHY_ROOM_DIR="+dir, "BASHY_AGENT="+sender, "BASHY_PRINCIPAL=dhnt:agent/"+sender)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin, row.args...)
			cmd.Dir, cmd.Env = project, env
			cmd.WaitDelay = 250 * time.Millisecond
			start := time.Now()
			done := make(chan struct{})
			var peak int64
			go func() {
				defer close(done)
				for {
					var size int64
					_ = filepath.WalkDir(home, func(_ string, d fs.DirEntry, err error) error {
						if err == nil && d.Type().IsRegular() {
							if info, err := d.Info(); err == nil {
								size += info.Size()
							}
						}
						return nil
					})
					peak = max(peak, size)
					select {
					case <-ctx.Done():
						return
					case <-time.After(5 * time.Millisecond):
					}
				}
			}()
			out, err := cmd.CombinedOutput()
			elapsed := time.Since(start)
			cancel()
			<-done
			var total int64
			walkErr := filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
				if err != nil || !d.Type().IsRegular() {
					return err
				}
				info, err := d.Info()
				if err != nil {
					return err
				}
				total += info.Size()
				return nil
			})
			peak = max(peak, total)
			t.Logf("%d bytes in %.3f seconds", peak, elapsed.Seconds())
			if walkErr != nil || peak > row.cap || elapsed > 5*time.Second {
				t.Errorf("cold entry exceeded its budget of %d bytes and 5 seconds or could not read HOME: %v", row.cap, walkErr)
			}
			if err != nil || !strings.Contains(strings.ToLower(string(out)), strings.ToLower(row.reply)) ||
				strings.Contains(string(out), "UNEXPECTED GO INVOCATION") {
				t.Errorf("unexpected cold reply, want %q: %v\n%s", row.reply, err, out)
			}
			if row.recordPath != "" && peak <= row.cap {
				paths, err := filepath.Glob(filepath.Join(home, row.recordPath))
				if err != nil || len(paths) != 1 {
					t.Errorf("expected one record at %s, found %d: %v", row.recordPath, len(paths), err)
				} else if data, err := os.ReadFile(paths[0]); err != nil {
					t.Errorf("cannot read the persisted record: %v", err)
				} else {
					for _, want := range row.record {
						if !strings.Contains(string(data), want) {
							t.Errorf("persisted record lacks %q", want)
						}
					}
				}
			}
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
			if _, err := os.Stat(updateStatePath()); !os.IsNotExist(err) {
				t.Error("the cold invocation started release-update work")
			}
			if _, err := os.Stat(filepath.Join(home, ".bashy", "src")); !os.IsNotExist(err) {
				t.Error("the cold invocation materialized the source checkout")
			}
		})
	}
}
