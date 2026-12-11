package agentos

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// selfInstallDefaults fetches the source pin, then applies the defaults
// command from it; every failure is a note, never an install error.
func TestSelfInstallDefaults(t *testing.T) {
	type call struct{ args string }
	setup := func(t *testing.T, fetchErr, applyErr error, layScript bool) (string, []string) {
		t.Helper()
		home := t.TempDir()
		t.Setenv("BASHY_HOME", home)
		script := filepath.Join(home, "src", "bashy", filepath.FromSlash(selfDefaultsScript))
		var calls []string
		var out bytes.Buffer
		selfInstallDefaults("/opt/bin/bashy", &out, func(name string, arg ...string) error {
			calls = append(calls, name+" "+strings.Join(arg, " "))
			switch arg[0] {
			case "src":
				if fetchErr == nil && layScript {
					if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(script, nil, 0o644); err != nil {
						t.Fatal(err)
					}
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
	bin := filepath.Join(t.TempDir(), "bashy")
	build := exec.Command("go", "build", "-o", bin, "./cmd/bashy")
	build.Dir = filepath.Join("..", "..")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build bashy: %v: %s", err, output)
	}
	var out bytes.Buffer
	selfInstallDefaults(bin, &out, func(name string, args ...string) error {
		if len(args) > 0 && args[0] == "src" {
			return errors.New("offline")
		}
		cmd := exec.Command(name, args...)
		cmd.Env = selfDefaultsEnv(os.Environ(), bin)
		output, err := cmd.CombinedOutput()
		out.Write(output)
		return err
	})
	show := exec.Command(bin, "commands", "show", "club", "--json")
	js, err := show.CombinedOutput()
	if err != nil || !bytes.Contains(js, []byte("club.bsh")) || !bytes.Contains(js, []byte(filepath.Join(home, "cache", "embedded-adapters"))) {
		t.Fatalf("offline defaults: %v; show club: %v %s", out.String(), err, js)
	}
	guide := exec.Command(bin, "club", "--help")
	guide.Env = selfDefaultsEnv(os.Environ(), bin)
	help, err := guide.CombinedOutput()
	if err != nil || !bytes.Contains(help, []byte("club")) {
		t.Fatalf("club after installer exit: %v %s", err, help)
	}
}

func TestEmbeddedDefaultsFrontDoorOffline(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_FLEET_DIR", filepath.Join(home, "fleet"))
	bin := filepath.Join(t.TempDir(), "bashy")
	build := exec.Command("go", "build", "-o", bin, "./cmd/bashy")
	build.Dir = filepath.Join("..", "..")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build bashy: %v: %s", err, output)
	}
	// Only the fetch is stubbed. The initial dispatch and all registry calls
	// execute the built binary, with no checkout or registered defaults.
	stub := filepath.Join(t.TempDir(), "offline-bashy")
	body := "#!/bin/sh\nif [ \"$1 $2 $3\" = 'src fetch bashy' ]; then exit 1; fi\nexec '" + bin + "' \"$@\"\n"
	if err := os.WriteFile(stub, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_DEFAULTS_BASHY_BIN", stub)
	apply := exec.Command(bin, "bashy-defaults", "apply")
	out, err := apply.CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("using the defaults embedded")) {
		t.Fatalf("embedded apply: %v %s", err, out)
	}
	show := exec.Command(bin, "commands", "show", "club", "--json")
	js, err := show.CombinedOutput()
	if err != nil || !bytes.Contains(js, []byte("club.bsh")) || !bytes.Contains(js, []byte(filepath.Join(home, "cache", "embedded-adapters"))) {
		t.Fatalf("show club: %v %s", err, js)
	}
	help := exec.Command(bin, "club", "--help")
	guide, err := help.CombinedOutput()
	if err != nil || !bytes.Contains(guide, []byte("club")) {
		t.Fatalf("club help: %v %s", err, guide)
	}
}

// An upgrade or reinstall (source pin already present) skips the step: the
// only command it runs moves the checkout to the installed release.
func TestSelfInstallDefaultsSkipsWhenAlreadySetUp(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	if err := os.MkdirAll(filepath.Join(home, "src", "bashy"), 0o755); err != nil {
		t.Fatal(err)
	}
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
	got := selfDefaultsEnv([]string{"PATH=/usr/bin"}, "/home/u/.local/bin/bashy")
	if want := "BASHY_DEFAULTS_BASHY_BIN=/home/u/.local/bin/bashy"; got[len(got)-1] != want || len(got) != 2 {
		t.Fatalf("selfDefaultsEnv added %v, want %q appended", got, want)
	}
	kept := []string{"BASHY_DEFAULTS_BASHY_BIN=/opt/mine/bashy", "PATH=/usr/bin"}
	if got := selfDefaultsEnv(kept, "/home/u/.local/bin/bashy"); len(got) != 2 || got[0] != kept[0] {
		t.Fatalf("selfDefaultsEnv overrode the caller's choice: %v", got)
	}
	if got := selfDefaultsEnv([]string{"BASHY_DEFAULTS_BASHY_BIN="}, "/b/bashy"); got[len(got)-1] != "BASHY_DEFAULTS_BASHY_BIN=/b/bashy" {
		t.Fatalf("an empty BASHY_DEFAULTS_BASHY_BIN must not block the installed path: %v", got)
	}
}
