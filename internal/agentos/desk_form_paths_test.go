//go:build !windows

// The stand-in program is a shell script, so this runs off Windows only.
package agentos

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/qiangli/bash/pathconv"
)

// form reads its pin file and its folder from the environment. What the
// launcher really hands over is taken from a stand-in for the built program
// and put through the shell's own conversion for a Windows child.
func TestDeskFormHandsNativePaths(t *testing.T) {
	bin := buildTestBashyBinary(t)
	home := t.TempDir()
	cache := filepath.Join(home, ".cache", "bashy", "form")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	form, err := filepath.Abs("../../bundled/desk/form")
	if err != nil {
		t.Fatal(err)
	}
	var pin struct {
		Server struct {
			Digest string `json:"digest"`
		} `json:"server"`
	}
	raw, err := os.ReadFile(filepath.Join(form, "shaped.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &pin); err != nil {
		t.Fatal(err)
	}
	// A stand-in with the right stamp counts as built, so nothing is compiled.
	if err := os.WriteFile(filepath.Join(cache, "form.digest"), []byte(pin.Server.Digest+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "form"), []byte("#!/bin/sh\nenv\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "--bashsharp", filepath.Join(form, "form.bsh"), "list")
	cmd.Env = append(os.Environ(), "HOME="+home, "BASHY_HOME="+filepath.Join(home, "b"), "XDG_CACHE_HOME="+filepath.Join(home, ".cache"), "BASHYENV=OTHER/l")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("form list: %v\n%s", err, out)
	}
	got := map[string]string{}
	for _, kv := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			got[k] = v
		}
	}
	if got["FORM_APP_ROOT"] != form || got["FORM_PIN_MANIFEST"] != filepath.Join(form, "shaped.json") {
		t.Fatalf("paths changed off Windows: %q, %q", got["FORM_APP_ROOT"], got["FORM_PIN_MANIFEST"])
	}
	if !strings.HasPrefix(got["BASHYENV"], "OTHER/l:") {
		t.Errorf("BASHYENV of the caller is lost: %q", got["BASHYENV"])
	}
	env := pathconv.NativeExecEnvMountsMode(nil, []string{"BASHYENV=" + got["BASHYENV"],
		"FORM_APP_ROOT=/c/Users/x/form", "FORM_PIN_MANIFEST=/c/Users/x/form/shaped.json"}, true)
	for _, want := range []string{`FORM_APP_ROOT=C:\Users\x\form`, `FORM_PIN_MANIFEST=C:\Users\x\form\shaped.json`} {
		if !slices.Contains(env, want) {
			t.Errorf("Windows child gets %q, want %s", env, want)
		}
	}
}
