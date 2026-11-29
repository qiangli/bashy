package agentos

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bashsharp/bashsharp/cli"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/spf13/cobra"
)

// captureHelp runs dispatchHelp with stdout captured.
func captureHelp(t *testing.T, args ...string) (string, int) {
	t.Helper()
	prev := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	var sb bytes.Buffer
	done := make(chan struct{})
	go func() { io.Copy(&sb, r); close(done) }()
	code := dispatchHelp(args)
	w.Close()
	os.Stdout = prev
	<-done
	return sb.String(), code
}

// coreTreeDigest hashes every file under the nearest yoke/pkg/core, so the
// ratchet can prove registering a command never needs a core-source edit.
func coreTreeDigest(t *testing.T) (string, bool) {
	t.Helper()
	dir, _ := os.Getwd()
	for ; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		root := filepath.Join(dir, "yoke", "pkg", "core")
		if fi, err := os.Stat(root); err == nil && fi.IsDir() {
			h := sha256.New()
			err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				b, err := os.ReadFile(p)
				h.Write([]byte(p))
				h.Write(b)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			return string(h.Sum(nil)), true
		}
	}
	return "", false
}

// Sprint #749 M2 ratchet: a brand-new command registered in a temporary ring
// appears in `commands --json` AND `help commands`, with no source change.
func TestRegisteredCommandAppearsInCommandsAndHelp(t *testing.T) {
	t.Setenv("BASHY_AGENTIC", "")
	ringDir(t)
	before, haveCore := coreTreeDigest(t)

	const name = "m2-ratchet-cmd"
	writeRecord(t, fleet.Command{Name: name, Kind: "command", Synopsis: "m2 ratchet probe", Exec: []string{shPath(t)}, Effects: []string{"read"}})

	out, code := captureCommands(t, "--json")
	if code != 0 {
		t.Fatalf("commands --json exit %d", code)
	}
	var doc struct {
		Registered []string `json:"registered"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("commands --json: %v\n%s", err, out)
	}
	if !containsString(doc.Registered, name) {
		t.Errorf("commands --json registered = %v, want %q", doc.Registered, name)
	}

	for _, env := range []string{"", "1"} {
		t.Setenv("BASHY_AGENTIC", env)
		for _, a := range []string{"commands", name} {
			if _, handled := dispatchFormattedHelp([]string{"help", a}); handled {
				t.Errorf("BASHY_AGENTIC=%q: dispatchFormattedHelp(help %s) intercepted; dispatchHelp must own it", env, a)
			}
		}
	}
	t.Setenv("BASHY_AGENTIC", "")

	for _, args := range [][]string{{"commands"}, {}, {name}} {
		help, hcode := captureHelp(t, args...)
		if hcode != 0 || !strings.Contains(help, name) {
			t.Errorf("help %v: exit %d, missing %q:\n%s", args, hcode, name, help)
		}
		if !strings.Contains(help, "bashy commands --json") {
			t.Errorf("help %v does not name the discovery entry", args)
		}
	}

	if _, code := captureHelp(t, "no-such-topic-xyz"); code != 2 {
		t.Errorf("unknown topic exit = %d, want 2", code)
	}
	for _, topic := range []string{"dryrun", "confirm", "output"} {
		if _, code := captureHelp(t, topic); code != 0 {
			t.Errorf("help %s exit = %d", topic, code)
		}
	}

	if haveCore {
		if after, _ := coreTreeDigest(t); after != before {
			t.Error("yoke/pkg/core changed while registering a command")
		}
	}
}

func TestCommandsVersionFlag(t *testing.T) {
	out, code := captureCommands(t, "--version")
	if want := cli.VersionBanner() + "\n"; code != 0 || out != want {
		t.Errorf("commands --version: exit %d, out %q, want %q", code, out, want)
	}
}

// agent/model/tool --version print the exact banner; person and whois are
// left untouched.
func TestFleetVersionParity(t *testing.T) {
	want := cli.VersionBanner() + "\n"
	for _, noun := range []string{"agent", "model", "tool"} {
		cmd := &cobra.Command{Use: noun, Run: func(*cobra.Command, []string) {}}
		applyFleetVersion(noun, cmd)
		var buf bytes.Buffer
		cmd.SetOut(&buf)
		cmd.SetArgs([]string{"--version"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("%s --version: %v", noun, err)
		}
		if buf.String() != want {
			t.Errorf("%s --version = %q, want %q", noun, buf.String(), want)
		}
	}
	for _, noun := range []string{"person", "whois"} {
		cmd := &cobra.Command{Use: noun}
		applyFleetVersion(noun, cmd)
		if cmd.Version != "" {
			t.Errorf("%s must not get a version", noun)
		}
	}
}
