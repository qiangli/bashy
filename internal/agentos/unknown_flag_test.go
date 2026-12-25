package agentos

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/feedback"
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

// A wish from bashy reaches feedback through the front-door hook, keeps the
// repeat count across invocations with different flags, and never records an
// option value or operand.
func TestBashyUnknownFlagWishReachesFeedback(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_FEEDBACK", "")
	t.Setenv("BASHY_TODO_DIR", filepath.Join(home, "todo"))

	for _, argv := range [][]string{
		{"done", "abc123", "--note", "s3cret-text", "--workaround=edge-secret"},
		{"done", "abc123", "--note", "again-secret"},
	} {
		ran := false
		root := unknownFlagTree(&ran)
		setCobraArgs(root, argv)
		if err := root.Execute(); err == nil || ran {
			t.Fatalf("argv %v: ran=%v err=%v", argv, ran, err)
		}
	}

	var output bytes.Buffer
	cmd := feedback.NewFeedbackCmd()
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"ls", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if s := output.String(); strings.Contains(s, "s3cret") || strings.Contains(s, "edge-secret") || strings.Contains(s, "again-secret") || strings.Contains(s, "abc123") {
		t.Fatalf("feedback holds a value or operand:\n%s", s)
	}
	var defects []feedback.Record
	if err := json.Unmarshal(output.Bytes(), &defects); err != nil || len(defects) != 1 {
		t.Fatalf("defects = %+v, %v\nraw: %s", defects, err, output.String())
	}
	d := defects[0]
	if d.Verb != "bashy todo" || d.Class != "flag-wish" || d.Count != 2 || d.Code != 2 ||
		!reflect.DeepEqual(d.Flags, []string{"--note"}) {
		t.Fatalf("flag-wish defect = %+v", d)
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
