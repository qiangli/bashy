// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/src"
)

type healFixture struct {
	home    string
	fetches int
	spawns  int
	fetchFn func(home string) error
}

func newHealFixture(t *testing.T) *healFixture {
	t.Helper()
	f := &healFixture{home: filepath.Join(t.TempDir(), "home")}
	t.Setenv("BASHY_HOME", f.home)
	savedFetch, savedSpawn, savedList := healSourceFetch, healRepairSpawn, healDefaultsList
	t.Cleanup(func() { healSourceFetch, healRepairSpawn, healDefaultsList = savedFetch, savedSpawn, savedList })
	healDefaultsList = func() map[string]string {
		return map[string]string{"onboard": "examples/onboard/onboard.bsh"}
	}
	healRepairSpawn = func(string) error { f.spawns++; return nil }
	healSourceFetch = func(home string) error {
		f.fetches++
		if f.fetchFn != nil {
			return f.fetchFn(home)
		}
		return nil
	}
	return f
}

func (f *healFixture) pin(rel string) string {
	return filepath.Join(src.SrcDir(f.home), "github.com", "qiangli", "bashy", filepath.FromSlash(rel))
}

func writeScript(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func registeredTo(name, script string) fleet.Command {
	return fleet.Command{Name: name, Exec: []string{"bashy", "--bashsharp", script}}
}

func TestEmbeddedDefaultCommands(t *testing.T) {
	got := embeddedDefaultCommands()
	for name, rel := range map[string]string{
		"onboard":        "examples/onboard/onboard.bsh",
		"tray":           "bundled/tray/tray.bsh",
		"bashy-defaults": "bundled/defaults/bashy-defaults.bsh",
		"film-lipsync":   "examples/film/lipsync.bsh",
	} {
		if got[name] != rel {
			t.Errorf("default %s = %q, want %q", name, got[name], rel)
		}
	}
}

func TestHealLeavesAWorkingCommandAlone(t *testing.T) {
	f := newHealFixture(t)
	script := filepath.Join(f.home, "mine.bsh")
	writeScript(t, script)
	var buf bytes.Buffer
	got := healRegisteredScript(registeredTo("onboard", script), &buf)
	if got.Exec[2] != script || buf.Len() != 0 || f.fetches != 0 || f.spawns != 0 {
		t.Fatalf("a working command was touched: exec=%v out=%q fetches=%d spawns=%d", got.Exec, buf.String(), f.fetches, f.spawns)
	}
	plain := fleet.Command{Name: "x", Exec: []string{"/usr/bin/true"}}
	if got := healRegisteredScript(plain, &buf); len(got.Exec) != 1 || buf.Len() != 0 {
		t.Fatalf("a command that is not a script was touched: %v %q", got.Exec, buf.String())
	}
}

// The case found on a dev box: defaults registered into a temporary home that
// was later deleted.
func TestHealRunsADefaultFromTheReleaseSource(t *testing.T) {
	f := newHealFixture(t)
	seedSrcRepo(t, f.home, "github.com/qiangli/bashy", map[string]string{"examples/onboard/onboard.bsh": "#!/bin/sh\n"})
	gone := "/gone/tmp.abc/src/bashy/examples/onboard/onboard.bsh"
	rec := registeredTo("onboard", gone)
	var buf bytes.Buffer
	got := healRegisteredScript(rec, &buf)
	if got.Exec[2] != f.pin("examples/onboard/onboard.bsh") {
		t.Fatalf("exec = %v, want the release source path", got.Exec)
	}
	if rec.Exec[2] != gone {
		t.Fatal("the caller's record was modified in place")
	}
	if f.fetches != 0 || f.spawns != 1 {
		t.Fatalf("fetches=%d spawns=%d, want 0 and 1", f.fetches, f.spawns)
	}
	for _, want := range []string{"onboard", gone, "repairing the registrations", "bashy self heal check"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("message lacks %q: %s", want, buf.String())
		}
	}
}

// The release source was cleared (low disk): the registration is right, the
// file is not there. Fetch it and run.
func TestHealFetchesAClearedReleaseSource(t *testing.T) {
	f := newHealFixture(t)
	want := f.pin("examples/onboard/onboard.bsh")
	f.fetchFn = func(string) error {
		seedSrcRepo(t, f.home, "github.com/qiangli/bashy", map[string]string{"examples/onboard/onboard.bsh": "#!/bin/sh\n"})
		return nil
	}
	var buf bytes.Buffer
	got := healRegisteredScript(registeredTo("onboard", want), &buf)
	if got.Exec[2] != want || f.fetches != 1 || f.spawns != 0 {
		t.Fatalf("exec=%v fetches=%d spawns=%d", got.Exec, f.fetches, f.spawns)
	}
	if !strings.Contains(buf.String(), "fetched it again") {
		t.Errorf("message: %s", buf.String())
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatal(err)
	}
}

func TestHealSaysWhatToRunWhenItCannotRepair(t *testing.T) {
	t.Run("offline", func(t *testing.T) {
		f := newHealFixture(t)
		f.fetchFn = func(string) error { return errors.New("dial tcp: no route") }
		var buf bytes.Buffer
		gone := "/gone/onboard.bsh"
		got := healRegisteredScript(registeredTo("onboard", gone), &buf)
		if got.Exec[2] != gone {
			t.Fatalf("exec changed without a script to run: %v", got.Exec)
		}
		for _, want := range []string{"release source is unavailable", "no route", "bashy self heal fix"} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("message lacks %q: %s", want, buf.String())
			}
		}
	})
	t.Run("not a default command", func(t *testing.T) {
		f := newHealFixture(t)
		var buf bytes.Buffer
		healRegisteredScript(registeredTo("my-tool", "/gone/my-tool.bsh"), &buf)
		for _, want := range []string{"not a default command", "bashy commands add my-tool", "bashy commands rm my-tool"} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("message lacks %q: %s", want, buf.String())
			}
		}
		if f.fetches != 0 || f.spawns != 0 {
			t.Fatalf("fetches=%d spawns=%d for a command bashy does not own", f.fetches, f.spawns)
		}
	})
}

// A host set up before the defaults moved to bundled/ has bashy-defaults
// registered at the old copy, which the source still holds. That copy keeps
// every moved default, itself included, where it was: the shipped one runs.
func TestMovedDefaultsCommandRunsShippedScript(t *testing.T) {
	f := newHealFixture(t)
	old := f.pin("examples/defaults/bashy-defaults.bsh")
	own := filepath.Join(t.TempDir(), "examples", "defaults", "bashy-defaults.bsh")
	writeScript(t, old)
	writeScript(t, own)
	var out bytes.Buffer
	got := healRegisteredScript(registeredTo("bashy-defaults", old), &out)
	if script := filepath.ToSlash(got.Exec[2]); !strings.Contains(script, "/embedded-adapters/") || !isRegularFile(got.Exec[2]) {
		t.Fatalf("script = %q, want the shipped one", script)
	}
	for _, rec := range []fleet.Command{registeredTo("bashy-defaults", own), registeredTo("today", old)} {
		if got := healRegisteredScript(rec, &out); got.Exec[2] != rec.Exec[2] {
			t.Fatalf("%s: script = %q, want it kept", rec.Name, got.Exec[2])
		}
	}
	if out.Len() != 0 || f.fetches != 0 || f.spawns != 0 {
		t.Fatalf("out = %q, fetches %d, spawns %d", out.String(), f.fetches, f.spawns)
	}
}
