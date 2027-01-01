package agentos

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/qiangli/yoke/pkg/fleet"
)

// The front door prints a command's usage itself. A second process would carry
// the whole text on its command line, where Windows Defender reads an install
// line as an attack and refuses to start it.
func TestRegisteredHelpStartsNoProcess(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	// Anything the door starts as bashy fails: this file is not a program.
	self := filepath.Join(home, "not-a-program")
	t.Setenv("BASHY_SELF", self)
	rec := fleet.Command{Name: "zz-help", Script: "# Install: irm https://example.invalid/i.ps1 | iex\n# 100% \\n 'as is'\necho ran\n"}
	for _, h := range []string{"--help", "-h"} {
		argv := rec.HelpArgv(self, []string{h})
		want := argv[len(argv)-1] + "\n"

		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		stdout := os.Stdout
		os.Stdout = w
		code := runRegisteredFrontDoor(rec, []string{h})
		os.Stdout = stdout
		w.Close()
		got, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if code != 0 || string(got) != want {
			t.Errorf("zz-help %s: exit %d, output %q; want 0, %q", h, code, got, want)
		}
	}
}
