// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"slices"
	"testing"

	"github.com/qiangli/yoke/pkg/atlas"
)

func TestAwkEffectsReadTheProgram(t *testing.T) {
	read, write := []string{atlas.EffRead}, []string{atlas.EffRead, atlas.EffWrite}
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"{print $1}", "f"}, read},
		{[]string{"-F", ":", "-vx=1", "-v", "y=2", "--", "$1 > 5 || $2 == \"system\" {n++} END {print n}"}, read},
		{[]string{"BEGIN {while ((getline l < \"f\") > 0) print l}"}, read},
		{[]string{"function f(a) {return a} {print f($1), \"a | b > c\"}"}, read},
		{[]string{"{print > \"o\"}"}, write},
		{[]string{"{printf \"%s\", $1 >> \"o\"}"}, write},
		{[]string{"BEGIN {system(\"touch n\")}"}, nil},
		{[]string{"BEGIN {if (0) x = system (\"touch n\")}"}, nil},
		{[]string{"function f() {system(\"touch n\")} BEGIN {f()}"}, nil},
		{[]string{"{print | \"sh\"}"}, nil},
		{[]string{"{printf(\"%s\", $1) | \"sh\"}"}, nil},
		{[]string{"BEGIN {\"touch n\" | getline}"}, nil},
		{[]string{"BEGIN {\"touch n\" | getline x}"}, nil},
		{[]string{"BEGIN {\"touch n\" | getline $1}"}, nil},
		{[]string{"BEGIN {\"touch n\" | getline a[1]}"}, nil},
		{[]string{"BEGIN {\"touch n\" | getline NF}"}, nil},
		{[]string{"function f(l) {\"touch n\" | getline l} BEGIN {f()}"}, nil},
		{[]string{"/x/ {system(\"y\")}"}, nil},
		{[]string{"system(\"y\"), /z/"}, nil},
		{[]string{"-f", "p.awk", "{print}"}, nil},
		{[]string{"-vf=1", "-f", "p.awk"}, nil},
		{[]string{"--file=p.awk", "{print}"}, nil},
		{[]string{"{print"}, read},                   // awk says so itself
		{[]string{"/[^/]+/ {print > \"o\"}"}, write}, // the slash in brackets does not end the pattern
		{[]string{"/a{1/ {system(\"y\")}"}, nil},     // awk may take what this reader's own rules refuse
		{[]string{"/(/ {print > \"o\"}"}, write},
		{nil, nil},
	} {
		if got := awkEffects(tc.args); !slices.Equal(got, tc.want) {
			t.Errorf("awk %q: %v, want %v", tc.args, got, tc.want)
		}
	}
}

func TestSedEffectsOnlyKnowsPlainScripts(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		reads bool
	}{
		{[]string{"-n", "1p", "f"}, true},
		{[]string{"-n", "2,$p;$=", "f"}, true},
		{[]string{"s/a/b/g", "f"}, true},
		{[]string{"-E", "s|(w) e|\\1 w x|2p", "f"}, true},
		{[]string{"-e", "s/a\\/w/b/", "-e", "/x/,/y/!d"}, true},
		{[]string{"-n", "/^[a-z]*$/{p;q}", "f"}, true},
		{[]string{"-i", "s/a/b/", "f"}, false},
		{[]string{"-ni", "s/a/b/", "f"}, false},
		{[]string{"s/a/b/", "f", "-i"}, false},
		{[]string{"s/a/b/w o", "f"}, false},
		{[]string{"s/a/b/gw o", "f"}, false},
		{[]string{"s/a/b/e", "f"}, false},
		{[]string{"w o", "f"}, false},
		{[]string{"1w o", "f"}, false},
		{[]string{"p;w o", "f"}, false},
		{[]string{"1!w o", "f"}, false},
		{[]string{"/x/w o", "f"}, false},
		{[]string{"{w o\n}", "f"}, false},
		{[]string{"-e", "p", "-e", "w o", "f"}, false},
		{[]string{"p\nw o", "f"}, false},
		{[]string{"e touch n", "f"}, false},
		{[]string{"s/[/]/x/w o", "f"}, false},
		{[]string{"s/[]/]/x/;w o", "f"}, false},
		{[]string{"s/[]ab/]/;s,/w o,x,", "f"}, false},
		{[]string{"s/[[:alpha:]/]/;s,/w o,x,", "f"}, false},
		{[]string{"s/[a\\]/]/;s,/w o,x,", "f"}, false},
		{[]string{"s/[^]x[:space:]]*$/;w o/", "f"}, true},
		{[]string{"s,a,b,w o", "f"}, false},
		{[]string{"sxaxbxw o", "f"}, false},
		{[]string{"\\,x,w o", "f"}, false},
		{[]string{"a\\\nw o", "f"}, false},
		{[]string{"y/a/b/;w o", "f"}, false},
		{[]string{"# x\nw o", "f"}, false},
		{[]string{"-f", "s.sed", "f"}, false},
		{[]string{"--in-place", "p", "f"}, false},
		{[]string{"-n"}, false},
		{nil, false},
	} {
		if got := sedEffects(tc.args) != nil; got != tc.reads {
			t.Errorf("sed %q: reads %v, want %v", tc.args, got, tc.reads)
		}
	}
}

// What the arguments do not show stays unknown, also through a launcher.
func TestLimitReaderKeepsHiddenArgumentsUnknown(t *testing.T) {
	r := effectReader{limit: true, uncapped: true}
	for _, argv := range [][]string{
		{"sh", "-c", `/usr/bin/find d "$1"`, "_", "-delete"},
		{"sh", "-c", `/usr/bin/sort f "$1"`, "_", "-on"},
		{"find", "d", "-execdir", "/usr/bin/find", "x", "{}", ";"},
		{"find", "d", "-execdir", "sort", "f", "{}", ";"},
		{"env", "PERL5OPT=-Mx", "shasum", "f"},
		{"sh", "-c", "PERL5OPT=-Mx shasum f"},
	} {
		if got := r.effects(argv, 0, false); got != nil {
			t.Errorf("%q: %v, want unknown", argv, got)
		}
	}
	for _, argv := range [][]string{
		{"find", "d", "-type", "f"},
		{"find", "d", "-execdir", "cat", "{}", ";"},
		{"sh", "-c", "shasum f"},
		{"env", "X=1", "shasum", "f"},
	} {
		if got := r.effects(argv, 0, false); !onlyReads(got) {
			t.Errorf("%q: %v, want a reader", argv, got)
		}
	}
}
