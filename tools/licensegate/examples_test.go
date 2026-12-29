// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEveryExampleNameHasALicenceMark(t *testing.T) {
	day := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	found, err := checkExamples(filepath.Join("..", ".."), day)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range found {
		t.Errorf("%s: %s", f.File, f.Error)
	}
}

func TestExampleFindings(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	day := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	if found, err := checkExamples(root, day); err != nil || len(found) != 0 {
		t.Fatalf("a tree without examples: %v, %v", found, err)
	}
	write("internal/agentos/adapterembed/examples-index.txt", "# x\na|examples/a/register.sh\nb|examples/b/register.sh\n")
	write(defaultCommands, "x=1\nDEFAULT_COMMANDS=\"a|examples/a.bsh|read\nb|examples/b.bsh|read\"\n\n")
	write("rec.md", "Read again by 2026-12-29.\n`a` `c`\n")
	for _, tc := range []struct{ scope, want string }{
		{"a|record|rec.md\nb|none|own code\n", ""},
		{"a|record|rec.md\nb|out|a service\n", "b: marked out"},
		{"a|record|rec.md\n", "b: no line"},
		{"a|record|gone.md\nb|none|x\n", "a: cannot read its record"},
		{"a|none|x\nb|record|rec.md\n", "b: rec.md does not name it"},
		{"a|none|\nb|none|x\n", "a: want one line"},
		{"a|fine|x\nb|none|x\n", "a: unknown mark"},
	} {
		write(exampleScope, tc.scope)
		found, err := checkExamples(root, day)
		if err != nil {
			t.Fatal(err)
		}
		if tc.want == "" && len(found) != 0 || tc.want != "" && (len(found) == 0 || !strings.HasPrefix(found[0].File+": "+found[0].Error, tc.want)) {
			t.Errorf("%q: got %+v, want %q", tc.scope, found, tc.want)
		}
	}
	for _, tc := range []struct{ rows, want string }{
		{"a|p|read\n+b|p|read", "b: marked none"},
		{"a|p|read\nnew|p|read,net", "new: no line"},
		{"a|p|read\n+new|p|read,net", "new: no line"},
		{"a|p|read\nb|p|read", ""},
	} {
		write(defaultCommands, "DEFAULT_COMMANDS=\""+tc.rows+"\"\n")
		write(exampleScope, "a|record|rec.md\nb|none|x\n")
		found, err := checkExamples(root, day)
		if err != nil {
			t.Fatal(err)
		}
		if tc.want == "" && len(found) != 0 || tc.want != "" && (len(found) != 1 || !strings.HasPrefix(found[0].File+": "+found[0].Error, tc.want)) {
			t.Errorf("rows %q: got %+v, want %q", tc.rows, found, tc.want)
		}
	}
	write(defaultCommands, "nothing\n")
	if _, err := checkExamples(root, day); err == nil {
		t.Error("a defaults script without its list passed")
	}
	write(defaultCommands, "DEFAULT_COMMANDS=\"a|p|read\"\n")
	if found, _ := checkExamples(root, day.AddDate(0, 0, 2)); len(found) != 1 || !strings.Contains(found[0].Error, "out of date") {
		t.Errorf("a record past its date: %+v", found)
	}
}
