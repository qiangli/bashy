package agentos

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/resources"
)

// setDefaultsRegistered answers the registry question for one test.
func setDefaultsRegistered(t *testing.T, answer func() bool) {
	t.Helper()
	old := selfDefaultsRegistered
	selfDefaultsRegistered = answer
	t.Cleanup(func() { selfDefaultsRegistered = old })
}

// selfInstallDefaults fetches the source pin, then applies the defaults
// command from it; every failure is a note, never an install error.
func TestSelfInstallDefaults(t *testing.T) {
	type call struct{ args string }
	setup := func(t *testing.T, fetchErr, applyErr error, layScript bool) (string, []string) {
		t.Helper()
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)

		var calls []string
		var out bytes.Buffer
		setDefaultsRegistered(t, func() bool { return len(calls) == 2 && applyErr == nil })
		selfInstallDefaults("/opt/bin/bashy", &out, func(name string, arg ...string) error {
			calls = append(calls, name+" "+strings.Join(arg, " "))
			switch arg[0] {
			case "src":
				if fetchErr == nil {
					files := map[string]string{"README.md": "release"}
					if layScript {
						files[selfDefaultsScript] = ""
					}
					seedSrcRepo(t, home, "github.com/qiangli/bashy", files)
				}
				return fetchErr
			default:
				return applyErr
			}
		})
		return out.String(), calls
	}

	out, calls := setup(t, nil, nil, true)
	if len(calls) != 2 || calls[0] != "/opt/bin/bashy src fetch bashy" ||
		!strings.HasPrefix(calls[1], "/opt/bin/bashy --bashsharp ") || !strings.HasSuffix(calls[1], "bashy-defaults.bsh apply") {
		t.Fatalf("calls = %q", calls)
	}
	if out != "" {
		t.Errorf("success printed a note: %q", out)
	}

	out, calls = setup(t, errors.New("offline"), nil, true)
	if len(calls) != 2 || !strings.Contains(calls[1], "--bashsharp ") || !strings.HasSuffix(calls[1], "bashy-defaults.bsh apply") || out != "" {
		t.Fatalf("fetch failure: calls=%q out=%q", calls, out)
	}

	out, calls = setup(t, nil, nil, false)
	if len(calls) != 1 || !strings.Contains(out, "no defaults command") {
		t.Fatalf("older release: calls=%q out=%q", calls, out)
	}

	out, calls = setup(t, nil, errors.New("exit status 1"), true)
	if len(calls) != 2 || !strings.Contains(out, "not applied (exit status 1)") {
		t.Fatalf("apply failure: calls=%q out=%q", calls, out)
	}
}

func TestSelfInstallDefaultsOfflineRegistersEmbeddedClub(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_FLEET_DIR", filepath.Join(home, "fleet"))
	t.Setenv("BASHY_COMMANDS_DIR", filepath.Join(home, "commands"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("BASHY_ADAPTER_CACHE", filepath.Join(home, "adapter-cache"))
	bin := filepath.Join(t.TempDir(), "bashy")
	build := exec.Command("go", "build", "-o", bin, "./cmd/bashy")
	build.Dir = filepath.Join("..", "..")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build bashy: %v: %s", err, output)
	}
	t.Setenv("HOME", home)
	var out bytes.Buffer
	selfInstallDefaults(bin, &out, func(name string, args ...string) error {
		if len(args) > 0 && args[0] == "src" {
			return errors.New("offline")
		}
		cmd := exec.Command(name, args...)
		// The script fetches the source pin itself; on a host with network
		// that would succeed and hide the embedded path, so the child's
		// network is pointed at a closed port.
		cmd.Env = append(selfDefaultsEnv(os.Environ(), bin),
			"https_proxy=http://127.0.0.1:9", "http_proxy=http://127.0.0.1:9",
			"HTTPS_PROXY=http://127.0.0.1:9", "HTTP_PROXY=http://127.0.0.1:9", "GIT_CONFIG_GLOBAL="+os.DevNull)
		output, err := cmd.CombinedOutput()
		out.Write(output)
		return err
	})
	show := exec.Command(bin, "commands", "show", "today", "--json")
	js, err := show.CombinedOutput()
	if err != nil || !bytes.Contains(js, []byte("today.bsh")) || !bytes.Contains(js, []byte(filepath.Join(home, "cache", "embedded-adapters"))) {
		t.Fatalf("offline defaults: %v; show today: %v %s", out.String(), err, js)
	}
	// What the install itself asks afterwards. Offline, the Today app may lack its Go
	// toolchain: then the setup is not complete, and the output says so.
	resetRegisteredIndex()
	if partial := strings.Contains(out.String(), "not complete, "); selfDefaultsRegistered() == partial {
		t.Errorf("partial=%v, but the record says the opposite:\n%s", partial, out.String())
	}
	guide := exec.Command(bin, "today", "--help")
	guide.Env = selfDefaultsEnv(os.Environ(), bin)
	help, err := guide.CombinedOutput()
	if err != nil || !bytes.Contains(help, []byte("today")) {
		t.Fatalf("today after installer exit: %v %s", err, help)
	}
}

func TestEmbeddedDefaultsFrontDoorOffline(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_FLEET_DIR", filepath.Join(home, "fleet"))
	t.Setenv("BASHY_COMMANDS_DIR", filepath.Join(home, "commands"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("BASHY_ADAPTER_CACHE", filepath.Join(home, "adapter-cache"))
	bin := filepath.Join(t.TempDir(), testExeName("renamed-binary"))
	build := exec.Command("go", "build", "-o", bin, "./cmd/bashy")
	build.Dir = filepath.Join("..", "..")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build bashy: %v: %s", err, output)
	}
	t.Setenv("HOME", home)
	// Only the fetch is stubbed. The initial dispatch and all registry calls
	// execute the built binary, with no checkout or registered defaults.
	stub := filepath.Join(t.TempDir(), "offline-bashy")
	body := "#!/bin/sh\nif [ \"$1 $2 $3\" = 'src fetch bashy' ]; then exit 1; fi\nexec '" + bin + "' \"$@\"\n"
	if runtime.GOOS == "windows" {
		stub += ".cmd"
		body = "@echo off\r\nif \"%1 %2 %3\"==\"src fetch bashy\" exit /b 1\r\n\"" + bin + "\" %*\r\n"
	}
	if err := os.WriteFile(stub, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_DEFAULTS_BASHY_BIN", stub)
	t.Setenv("PATH", "/usr/bin:/bin")
	apply := exec.Command(bin, "bashy-defaults", "apply")
	apply.Dir = t.TempDir()
	out, err := apply.CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("using the defaults embedded")) {
		t.Fatalf("embedded apply: %v %s", err, out)
	}
	// The registry stores script paths with forward slashes on every system.
	embedded := []byte(filepath.ToSlash(filepath.Join(home, "cache", "embedded-adapters")))
	defaults := exec.Command(bin, "commands", "show", "bashy-defaults", "--json")
	defaultsJSON, err := defaults.CombinedOutput()
	if err != nil || !bytes.Contains(defaultsJSON, embedded) {
		t.Fatalf("defaults script was not registered from embedded cache: %v %s", err, defaultsJSON)
	}
	show := exec.Command(bin, "commands", "show", "today", "--json")
	js, err := show.CombinedOutput()
	if err != nil || !bytes.Contains(js, []byte("today.bsh")) || !bytes.Contains(js, embedded) {
		t.Fatalf("show today: %v %s", err, js)
	}
	help := exec.Command(bin, "today", "--help")
	guide, err := help.CombinedOutput()
	if err != nil || !bytes.Contains(guide, []byte("today")) {
		t.Fatalf("today help: %v %s", err, guide)
	}
}

// An upgrade or reinstall (source pin already present) skips the step: the
// only command it runs moves the checkout to the installed release.
func TestSelfInstallDefaultsSkipsWhenAlreadySetUp(t *testing.T) {
	setDefaultsRegistered(t, func() bool { return true })
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	seedSrcRepo(t, home, "github.com/qiangli/bashy", map[string]string{"README.md": "release"})
	var out bytes.Buffer
	called := false
	selfInstallDefaults("/opt/bin/bashy", &out, func(_ string, arg ...string) error {
		if strings.Join(arg, " ") != "self refresh-src" {
			called = true
		}
		return nil
	})
	if called {
		t.Fatal("an existing setup was fetched or applied again")
	}
	if !strings.Contains(out.String(), "already set up") || !strings.Contains(out.String(), "merge --upgrade") {
		t.Fatalf("out = %q", out.String())
	}
}

// The source pin alone is no setup: an install whose apply failed, or a person's
// own `bashy src fetch bashy`, leaves one. The next install applies the
// defaults, and says they are there only when they are.
func TestSelfInstallDefaultsAppliesAgainWhenNotRegistered(t *testing.T) {
	for _, works := range []bool{true, false} {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)
		seedSrcRepo(t, home, "github.com/qiangli/bashy", map[string]string{selfDefaultsScript: ""})
		registered := false
		setDefaultsRegistered(t, func() bool { return registered })
		var out bytes.Buffer
		applied := 0
		selfInstallDefaultsOrWarn("/opt/bin/bashy", &out, func(_ string, arg ...string) error {
			if arg[len(arg)-1] == "apply" {
				applied++
				registered = works
			}
			return nil
		})
		if applied != 1 || strings.Contains(out.String(), "already set up") {
			t.Errorf("works=%v: applied %d times, out %q", works, applied, out.String())
		}
		if strings.Contains(out.String(), "WARNING defaults: missing.") == works {
			t.Errorf("works=%v: out %q", works, out.String())
		}
	}
}

// Set up means registered, by whatever release, unless a failed part left its
// file: an existing user's setup is not applied again.
func TestSelfDefaultsRegistered(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BASHY_HOME", dir)
	t.Setenv("BASHY_COMMANDS_DIR", filepath.Join(dir, "commands"))
	if selfDefaultsRegistered() {
		t.Fatal("registered in an empty registry")
	}
	rec := fleet.Command{Name: "bashy-defaults", Kind: "command", Exec: []string{"bashy", "--bashsharp", filepath.Join(dir, "bashy-defaults.bsh")}}
	if err := registeredCatalog().SaveCommand(rec); err != nil {
		t.Fatal(err)
	}
	if !selfDefaultsRegistered() {
		t.Fatal("a registered setup was not found")
	}
	// Without a source checkout too, nothing is fetched or applied.
	var out bytes.Buffer
	if err := selfInstallDefaults("/opt/bin/bashy", &out, func(_ string, arg ...string) error {
		t.Errorf("an existing setup ran %q", arg)
		return nil
	}); err != nil || !strings.Contains(out.String(), "already set up") {
		t.Errorf("err %v, out %q", err, out.String())
	}
	if err := os.WriteFile(filepath.Join(dir, "defaults-incomplete"), []byte("today (app setup)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if selfDefaultsRegistered() {
		t.Fatal("a partial setup counts as set up")
	}
}

func TestSelfInstallHasNoDefaultsFlag(t *testing.T) {
	cmd := selfInstallCmd()
	if cmd.Flags().Lookup("no-defaults") == nil {
		t.Fatal("self install has no --no-defaults flag")
	}
	if !strings.Contains(cmd.Long, "BASHY_SELF_NO_DEFAULTS=1") {
		t.Fatal("self install help does not document the opt-out")
	}
}

// selfDefaultsEnv points bashy-defaults at the bashy just installed unless the
// caller chose one (rc.43: the defaults step used the PATH bashy).
func TestSelfDefaultsEnv(t *testing.T) {
	got := selfDefaultsEnv([]string{"PATH=/usr/bin"}, "/opt/fixture/.local/bin/bashy")
	if want := "BASHY_DEFAULTS_BASHY_BIN=/opt/fixture/.local/bin/bashy"; got[len(got)-1] != want || len(got) != 2 {
		t.Fatalf("selfDefaultsEnv added %v, want %q appended", got, want)
	}
	kept := []string{"BASHY_DEFAULTS_BASHY_BIN=/opt/mine/bashy", "PATH=/usr/bin"}
	if got := selfDefaultsEnv(kept, "/opt/fixture/.local/bin/bashy"); len(got) != 2 || got[0] != kept[0] {
		t.Fatalf("selfDefaultsEnv overrode the caller's choice: %v", got)
	}
	if got := selfDefaultsEnv([]string{"BASHY_DEFAULTS_BASHY_BIN="}, "/b/bashy"); got[len(got)-1] != "BASHY_DEFAULTS_BASHY_BIN=/b/bashy" {
		t.Fatalf("an empty BASHY_DEFAULTS_BASHY_BIN must not block the installed path: %v", got)
	}
	// A caller's script path (an adapter, `bashy dag`) is not bashy-defaults.
	if got := selfDefaultsEnv([]string{"BASHY_SCRIPT_PATH=/x/dag.bsh", "PATH=/usr/bin"}, "/b/bashy"); len(got) != 2 || got[0] != "PATH=/usr/bin" {
		t.Fatalf("an inherited BASHY_SCRIPT_PATH must be dropped: %v", got)
	}
}

// Missing defaults never fail an install whose bashy works: one warning a
// program can find, with one way to repeat the step.
func TestSelfInstallDefaultsFailureIsAWarning(t *testing.T) {
	for name, fail := range map[string]string{"apply": "--bashsharp", "fetch and apply": ""} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("BASHY_HOME", home)
			t.Setenv("BASHY_ADAPTER_CACHE", filepath.Join(home, "adapter-cache"))
			setDefaultsRegistered(t, func() bool { return false })
			var out bytes.Buffer
			selfInstallDefaultsOrWarn("/opt/my bin/bashy", &out, func(_ string, arg ...string) error {
				if arg[0] == "src" && fail != "" {
					seedSrcRepo(t, home, "github.com/qiangli/bashy", map[string]string{selfDefaultsScript: ""})
					return nil
				}
				return errors.New("exit status 1")
			})
			got := out.String()
			if strings.Count(got, "WARNING defaults: missing.") != 1 || !strings.Contains(got, "bashy is installed and works") ||
				!strings.HasSuffix(got, "bashy-defaults apply\n") || strings.Count(got, "bashy-defaults apply") != 1 {
				t.Fatalf("warning = %q", got)
			}
			if !strings.Contains(got, "(exit status 1)") {
				t.Fatalf("the cause is missing: %q", got)
			}
		})
	}
	applied := false
	setDefaultsRegistered(t, func() bool { return applied })
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	var out bytes.Buffer
	selfInstallDefaultsOrWarn("/opt/bin/bashy", &out, func(_ string, arg ...string) error {
		applied = applied || arg[len(arg)-1] == "apply"
		if arg[0] == "src" {
			seedSrcRepo(t, home, "github.com/qiangli/bashy", map[string]string{selfDefaultsScript: ""})
		}
		return nil
	})
	if out.String() != "" {
		t.Fatalf("a good run warned: %q", out.String())
	}
}

// A step stopped by its time limit names the limit, not only an exit status; it
// starts with the line that says it can take long.
func TestSelfDefaultsStepNamesItsTimeLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in bashy is a POSIX shell script")
	}
	beat := filepath.Join(t.TempDir(), "beat")
	// A descendant that keeps writing and ignores a polite stop, as git and go
	// run below bashy, and holds the output open.
	writer := "sh -c 'trap \"\" TERM; while :; do echo x >>\"" + beat + "\"; sleep 0.1; done' & wait"
	for body, limited := range map[string]bool{"exec sleep 60": true, writer: true, "exit 1": false} {
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)
		seedSrcRepo(t, home, "github.com/qiangli/bashy", map[string]string{selfDefaultsScript: ""})
		setDefaultsRegistered(t, func() bool { return false })
		bin := filepath.Join(t.TempDir(), "bashy")
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n[ \"$1\" = --bashsharp ] || exit 0\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		limit := time.Minute
		if limited {
			limit = time.Second
		}
		var out bytes.Buffer
		start := time.Now()
		selfDefaultsStep(t.Context(), bin, &out, &out, limit)
		if took := time.Since(start); took > 30*time.Second {
			t.Errorf("%s: the step took %s", body, took)
		}
		got := out.String()
		if !strings.HasPrefix(got, "defaults: setting up") || !strings.Contains(strings.SplitN(got, "\n", 2)[0], "this can take several minutes on a slow connection") {
			t.Errorf("%s: the first line is not the notice: %q", body, got)
		}
		if strings.Contains(got, "not applied (stopped after the time limit of 1s)") != limited || !strings.Contains(got, "WARNING defaults: missing.") {
			t.Errorf("%s: out = %q", body, got)
		}
	}
	size := func() int64 {
		fi, err := os.Stat(beat)
		if err != nil {
			t.Fatalf("the descendant never ran: %v", err)
		}
		return fi.Size()
	}
	before := size()
	time.Sleep(time.Second)
	if after := size(); after != before {
		t.Errorf("a descendant still writes after the time limit (%d, then %d bytes)", before, after)
	}
}

// Without a process list the direct child still ends, and the output says what
// may be left.
func TestSelfDefaultsStepWithoutProcessTree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in bashy is a POSIX shell script")
	}
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	seedSrcRepo(t, home, "github.com/qiangli/bashy", map[string]string{selfDefaultsScript: ""})
	setDefaultsRegistered(t, func() bool { return false })
	old := selfProcessTree
	selfProcessTree = func(context.Context, int) (resources.TreeUsage, error) {
		return resources.TreeUsage{}, errors.New("no process list")
	}
	t.Cleanup(func() { selfProcessTree = old })
	bin, pid := filepath.Join(t.TempDir(), "bashy"), filepath.Join(t.TempDir(), "pid")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n[ \"$1\" = --bashsharp ] || exit 0\necho $$ >'"+pid+"'\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	selfDefaultsStep(t.Context(), bin, &out, &out, time.Second)
	if !strings.Contains(out.String(), "stopped after the time limit of 1s; parts of the setup may still run") {
		t.Errorf("out = %q", out.String())
	}
	b, err := os.ReadFile(pid)
	if err != nil {
		t.Fatal(err)
	}
	if exec.Command("kill", "-0", strings.TrimSpace(string(b))).Run() == nil {
		t.Error("the direct child still runs")
	}
}

func TestSelfDefaultsRetryCommand(t *testing.T) {
	if got, want := selfDefaultsRetry(`C:\Users\it's me\bashy.exe`, "windows"), `& 'C:\Users\it''s me\bashy.exe' bashy-defaults apply`; got != want {
		t.Errorf("windows: %s, want %s", got, want)
	}
	if got, want := selfDefaultsRetry("/home/it's me/bashy", "linux"), `'/home/it'\''s me/bashy' bashy-defaults apply`; got != want {
		t.Errorf("linux: %s, want %s", got, want)
	}
}
