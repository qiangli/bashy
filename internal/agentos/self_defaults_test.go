package agentos

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/resources"
	"github.com/qiangli/yoke/pkg/src"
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
	if partial := strings.Contains(out.String(), "not complete, "); len(selfDefaultsIncomplete(home)) > 0 != partial {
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

// An upgrade or reinstall with nothing missing runs no command at all: it does
// not wait for the source checkout either (adapters move that on first use).
func TestSelfInstallDefaultsSkipsWhenAlreadySetUp(t *testing.T) {
	t.Setenv("BASHY_FLEET_DIR", t.TempDir())
	setDefaultsRegistered(t, func() bool { return true })
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	seedSrcRepo(t, home, "github.com/qiangli/bashy", map[string]string{"README.md": "release"})
	var out bytes.Buffer
	called := false
	selfInstallDefaults("/opt/bin/bashy", &out, func(string, ...string) error {
		called = true
		return nil
	})
	if called {
		t.Fatal("an existing setup was refreshed, fetched or applied again")
	}
	if !strings.Contains(out.String(), "already set up") || !strings.Contains(out.String(), "bashy bashy-defaults merge --upgrade") {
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
		selfInstallDefaultsOrWarn("/opt/bin/bashy", &out, &out, func(_ string, arg ...string) error {
			if arg[len(arg)-1] == "apply" {
				applied++
				registered = works
			}
			return nil
		})
		if applied != 1 || strings.Contains(out.String(), "already set up") {
			t.Errorf("works=%v: applied %d times, out %q", works, applied, out.String())
		}
		if strings.Contains(out.String(), "WARNING defaults: missing: the default commands and apps. bashy is installed and works") == works {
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
	if err := os.WriteFile(filepath.Join(dir, "defaults-incomplete"), []byte("today (app setup), media (registration)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := selfDefaultsMissing(dir, filepath.Join(dir, "pin")); strings.Join(got, " ") != "media today" {
		t.Fatalf("parts noted as failed: %q", got)
	}
}

// rc.63 on Windows (qiangli/bashy#27): every command is registered, the Today
// app was never set up, and nothing notes it. The next install sets up Today
// alone and says so; the one after it does nothing.
func TestSelfInstallRepairsOnlyWhatIsMissing(t *testing.T) {
	setup := func(t *testing.T) (home, pin string) {
		home = t.TempDir()
		t.Setenv("BASHY_HOME", home)
		t.Setenv("BASHY_FLEET_DIR", filepath.Join(home, "fleet"))
		// The apps are the ones written below this fleet folder, not the host's.
		t.Setenv("BASHY_APPS_DIR", "")
		t.Setenv("BASHY_SCHEDULE_STATE", "")
		files := map[string]string{selfDefaultsScript: "old"}
		for _, name := range []string{"bashy-defaults", "today", "tasks", "media", "club"} {
			files[embeddedDefaultCommands()[name]] = "script"
		}
		seedSrcRepo(t, home, "github.com/qiangli/bashy", files)
		pin, err := src.CheckoutDestination(home, "bashy")
		if err != nil {
			t.Fatal(err)
		}
		register := func(name, script string) {
			if err := registeredCatalog().SaveCommand(fleet.Command{Name: name, Kind: "command", Exec: []string{"bashy", "--bashsharp", script}}); err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range []string{"bashy-defaults", "today", "tasks", "media"} {
			register(name, filepath.ToSlash(filepath.Join(pin, embeddedDefaultCommands()[name])))
		}
		register("club", filepath.ToSlash(filepath.Join(home, "my-own-club.bsh"))) // the person's, and gone
		writeApp(t, home, "tasks")
		return home, pin
	}
	refreshed := false
	install := func(repair func()) (string, []string) {
		refreshed = false
		var out bytes.Buffer
		var calls []string
		selfInstallDefaultsOrWarn("/opt/bin/bashy", &out, &out, func(_ string, arg ...string) error {
			if arg[1] == "refresh-src" {
				refreshed = true
				return nil
			}
			calls = append(calls, strings.Join(arg, " "))
			if repair != nil {
				repair()
			}
			return nil
		})
		return out.String(), calls
	}

	t.Setenv("BASHY_ADAPTER_CACHE", t.TempDir())
	home, pin := setup(t)
	out, calls := install(nil) // what is told to run is what was run
	if len(calls) != 1 || !strings.HasSuffix(out, "bashy-defaults.bsh' apply --embedded --only today\n") {
		t.Errorf("a repair from the embedded copy that fails: calls %q, out %q", calls, out)
	}
	out, calls = install(func() { writeApp(t, home, "today") })
	if len(calls) != 1 || !strings.HasPrefix(calls[0], "--bashsharp ") || !strings.HasSuffix(calls[0], "/"+selfDefaultsScript+" apply --embedded --only today") || out != "Brief was missing and is set up now.\n" {
		t.Errorf("repair: calls %q, out %q", calls, out)
	}
	if !refreshed {
		t.Error("a repair did not move the source checkout first")
	}
	if out, calls = install(nil); len(calls) != 0 || refreshed || !strings.Contains(out, "already set up") {
		t.Errorf("nothing missing: calls %q, out %q", calls, out)
	}

	// The checkout is at this release: the repair uses it. It fails again.
	home, pin = setup(t)
	shipped, err := fs.ReadFile(adapterembed.FS, selfDefaultsScript)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pin, filepath.FromSlash(selfDefaultsScript)), shipped, 0o600); err != nil {
		t.Fatal(err)
	}
	out, calls = install(nil)
	if len(calls) != 1 || calls[0] != "bashy-defaults apply --only today" ||
		strings.Count(out, "\n") != 1 || !strings.HasPrefix(out, "WARNING defaults: missing: Brief. bashy is installed and works; this is not set up yet. To try again: ") || !strings.HasSuffix(out, "bashy-defaults apply --only today\n") {
		t.Errorf("a repair that fails: calls %q, out %q", calls, out)
	}

	// The person removed the app: its checkout is still there. Leave it so.
	home, _ = setup(t)
	if err := os.MkdirAll(filepath.Join(home, "src", "local", "today"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, calls = install(nil); len(calls) != 0 {
		t.Errorf("a removed app: calls %q, out %q", calls, out)
	}

	// The app is there, its scheduled jobs are not: the schedule step failed.
	home, _ = setup(t)
	writeApp(t, home, "today")
	if err := os.Remove(filepath.Join(home, "schedule.json")); err != nil {
		t.Fatal(err)
	}
	if out, calls = install(func() { writeApp(t, home, "today") }); len(calls) != 1 || !strings.HasSuffix(calls[0], " --only today") || out != "Brief was missing and is set up now.\n" {
		t.Errorf("no scheduled jobs: calls %q, out %q", calls, out)
	}
	// An app named today that is the person's own has no such jobs.
	if err := os.WriteFile(filepath.Join(home, "src", "local", "today", "go.mod"), []byte("module mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(home, "schedule.json")); err != nil {
		t.Fatal(err)
	}
	if out, calls = install(nil); len(calls) != 0 {
		t.Errorf("an app of the person: calls %q, out %q", calls, out)
	}

	// An earlier setup noted Today as failed; since then the person pointed the
	// command at a script of their own.
	home, _ = setup(t)
	mine := filepath.Join(home, "mine.bsh")
	for file, text := range map[string]string{mine: "mine", filepath.Join(home, "defaults-incomplete"): "today (app setup)\n"} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := registeredCatalog().SaveCommand(fleet.Command{Name: "today", Kind: "command", Exec: []string{"bashy", "--bashsharp", filepath.ToSlash(mine)}}); err != nil {
		t.Fatal(err)
	}
	if out, calls = install(nil); len(calls) != 0 || !strings.Contains(out, "already set up") {
		t.Errorf("a command of the person: calls %q, out %q", calls, out)
	}

	// A shipped script that is gone.
	_, pin = setup(t)
	writeApp(t, os.Getenv("BASHY_HOME"), "today")
	if err := os.Remove(filepath.Join(pin, filepath.FromSlash(embeddedDefaultCommands()["media"]))); err != nil {
		t.Fatal(err)
	}
	if _, calls = install(nil); len(calls) != 1 || !strings.HasSuffix(calls[0], " apply --embedded --only media") {
		t.Errorf("a script that is gone: calls %q", calls)
	}
}

// An update brings the scheduled push up to date and turns its service on,
// where an install of Today would.
func TestSelfTodayScheduled(t *testing.T) {
	const push = `{"id":"1","name":"today-push","enabled":true,"command":["bashy","today","push","--scheduled"]}`
	for _, tc := range []struct {
		name, jobs, unit string
		want             bool
	}{
		{"service never chosen", push, "", false},
		{"service on", push, "enabled: true\n", true},
		{"service off by the person", push, "enabled: false\n", true},
		{"another job would start too", push + `,{"id":"7","name":"night-agent","enabled":true}`, "", true},
		{"job of an old release", `{"id":"1","name":"today-push","enabled":true,"command":["bashy","today","push"]}`, "enabled: true\n", false},
		{"no job", `{"id":"7","name":"x","enabled":false}`, "enabled: true\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user := t.TempDir()
			home := filepath.Join(user, ".bashy")
			t.Setenv("HOME", user)
			t.Setenv("USERPROFILE", user)
			t.Setenv("BASHY_HOME", home)
			t.Setenv("BASHY_FLEET_DIR", filepath.Join(home, "fleet"))
			t.Setenv("BASHY_SERVICES_DIR", filepath.Join(home, "services"))
			t.Setenv("BASHY_SCHEDULE_STATE", "")
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(user, ".config"))
			t.Setenv("AppData", filepath.Join(user, "AppData"))
			writeApp(t, home, "today")
			config, err := os.UserConfigDir()
			if err != nil || !strings.HasPrefix(config, user) {
				t.Skipf("no configuration folder in the test's home: %s, %v", config, err)
			}
			store := filepath.Join(config, "bashy", "schedule.json")
			files := map[string]string{store: `{"jobs":[` + tc.jobs + `]}`}
			if tc.unit != "" {
				files[filepath.Join(home, "services", "schedule.yaml")] = tc.unit
			}
			for file, text := range files {
				if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if got := selfTodayScheduled(home, filepath.Join(home, "src", "local", "today")); got != tc.want {
				t.Errorf("in order: %v, want %v", got, tc.want)
			}
		})
	}
}

// writeApp registers a shaped app by its file, as `bashy app add` leaves it.
func writeApp(t *testing.T, home, name string) {
	t.Helper()
	source := filepath.Join(home, "src", "local", name)
	for file, text := range map[string]string{
		filepath.Join(home, "fleet", "apps", name+".yaml"): "name: " + name + "\nkind: app\ntype: shaped\nsource: " + filepath.ToSlash(source) + "\n",
		filepath.Join(source, "go.mod"):                    "module github.com/qiangli/bashy/examples/" + name + "/app\n",
		filepath.Join(home, "schedule.json"):               `{"jobs":[{"id":"1","name":"today-push","command":["bashy","today","push","--scheduled"]}]}`,
	} {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSelfInstallHasNoDefaultsFlag(t *testing.T) {
	cmd := selfInstallCmd()
	if cmd.Flags().Lookup("no-defaults") == nil {
		t.Fatal("self install has no --no-defaults flag")
	}
	if strings.Contains(strings.ToLower(cmd.Long), "elevated") {
		t.Error("self install help recommends administrator rights")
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
			selfInstallDefaultsOrWarn("/opt/my bin/bashy", &out, &out, func(_ string, arg ...string) error {
				if arg[0] == "src" && fail != "" {
					seedSrcRepo(t, home, "github.com/qiangli/bashy", map[string]string{selfDefaultsScript: ""})
					return nil
				}
				return errors.New("exit status 1")
			})
			got := out.String()
			if strings.Count(got, "WARNING defaults: missing: the default commands and apps. bashy is installed and works") != 1 || !strings.Contains(got, "bashy is installed and works") ||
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
	selfInstallDefaultsOrWarn("/opt/bin/bashy", &out, &out, func(_ string, arg ...string) error {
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
		if strings.Contains(got, "not applied (stopped after the time limit of 1s)") != limited || !strings.Contains(got, "WARNING defaults: missing: the default commands and apps. bashy is installed and works") {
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
	var childPIDs []int
	selfProcessTree = func(_ context.Context, pid int) (resources.TreeUsage, error) {
		childPIDs = append(childPIDs, pid)
		return resources.TreeUsage{}, errors.New("no process list")
	}
	t.Cleanup(func() { selfProcessTree = old })
	bin := filepath.Join(t.TempDir(), "bashy")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n[ \"$1\" = --bashsharp ] || exit 0\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	selfDefaultsStep(t.Context(), bin, &out, &out, time.Second)
	if !strings.Contains(out.String(), "stopped after the time limit of 1s; parts of the setup may still run") {
		t.Errorf("out = %q", out.String())
	}
	if len(childPIDs) == 0 {
		t.Fatal("process-tree stub was not called")
	}
	for _, pid := range childPIDs {
		if pid <= 0 {
			t.Fatalf("process-tree stub received invalid PID %d", pid)
		}
		if exec.Command("kill", "-0", strconv.Itoa(pid)).Run() == nil {
			t.Errorf("direct child %d still runs", pid)
		}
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
