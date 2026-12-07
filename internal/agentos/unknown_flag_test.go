package agentos

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/flagwish"
	"github.com/spf13/cobra"
)

func unknownFlagTree(ran *bool) *cobra.Command {
	root := &cobra.Command{Use: "todo", SilenceErrors: true, SilenceUsage: true}
	done := &cobra.Command{Use: "done ID", RunE: func(*cobra.Command, []string) error { *ran = true; return nil }}
	done.Flags().String("workaround", "", "")
	done.Flags().Bool("dry-run", false, "")
	root.AddCommand(done)
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	return root
}

// An unknown flag on a bashy verb runs nothing; the error names the nearest
// flag with the corrected command, or --help, and the wish is recorded.
func TestBashyVerbUnknownFlagIsRefusedWithTheFix(t *testing.T) {
	t.Setenv("BASHY_HOME", t.TempDir())
	ran := false
	root := unknownFlagTree(&ran)
	setCobraArgs(root, []string{"done", "abc123", "--workarround", "use x"})
	err := root.Execute()
	if err == nil || ran {
		t.Fatalf("a mistyped flag ran the verb (err %v)", err)
	}
	for _, want := range []string{
		"unknown flag: --workarround",
		"nearest flag is --workaround; run: bashy todo done abc123 --workaround 'use x'",
		"nothing ran. The wish for --workarround is recorded in ",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}

	ran = false
	root = unknownFlagTree(&ran)
	setCobraArgs(root, []string{"done", "abc123", "--note", "secret words"})
	err = root.Execute()
	if err == nil || ran || !strings.Contains(err.Error(), "no flag of this command is close to --note; list them with: bashy todo --help") {
		t.Fatalf("no near flag: ran=%v err=%v", ran, err)
	}
	b, rerr := os.ReadFile(flagwish.File())
	if rerr != nil || !strings.Contains(string(b), `"flag":"--note"`) || strings.Contains(string(b), "secret") {
		t.Fatalf("wish log: %v\n%s", rerr, b)
	}
}

// A verb that reports its own flag errors keeps its message.
func TestBashyVerbOwnFlagErrorIsKept(t *testing.T) {
	t.Setenv("BASHY_HOME", t.TempDir())
	ran := false
	root := unknownFlagTree(&ran)
	own := errors.New("my own words")
	root.SetFlagErrorFunc(func(*cobra.Command, error) error { return own })
	setCobraArgs(root, []string{"done", "--nope"})
	if err := root.Execute(); !errors.Is(err, own) || strings.Contains(err.Error(), "nearest") {
		t.Fatalf("own flag error replaced: %v", err)
	}
}
