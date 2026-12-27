package agentos

import "testing"

func TestFindReadExecException(t *testing.T) {
	r := effectReader{limit: true, uncapped: true}
	for _, tc := range []struct {
		argv []string
		want bool
	}{
		{[]string{"find", "items", "-type", "f", "-exec", "awk", "NF != 3 { exit 1 }", "{}", "+"}, true},
		{[]string{"find", "items", "-execdir", "awk", "{print $1}", "{}", ";"}, true},
		{[]string{"find", "items", "-exec", "cat", "{}", ";", "-exec", "wc", "-l", "{}", ";"}, true},
		{[]string{"find", "items", "-exec", "test", "{}/a.txt", "=", "x", ";"}, true},
		{[]string{"find", "items", "-exec", "awk", "{print > \"records/zz\"}", "{}", ";"}, false},
		{[]string{"find", "items", "-exec", "awk", "BEGIN {system(\"touch records/zz\")}", "{}", ";"}, false},
		{[]string{"find", "items", "-exec", "awk", "BEGIN {print > ARGV[1]}", "{}", ";"}, false},
		{[]string{"find", "items", "-exec", "awk", "-f", "p.awk", "{}", ";"}, false},
		{[]string{"find", "items", "-exec", "env", "base64", "-o", "records/zz", "{}", ";"}, false},
		{[]string{"find", "items", "-exec", "sort", "-o", "records/zz", "{}", ";"}, false},
		{[]string{"find", "items", "-exec", "sed", "-i", "s/x/y/", "{}", ";"}, false},
		{[]string{"find", "items", "-exec", "/usr/bin/cat", "{}", ";"}, false},
		{[]string{"find", "items", "-exec", "cat", "{}", ";", "-delete"}, false},
		{[]string{"find", "items", "-exec", "cat", "{}", ";", "-files0-from", "in"}, false},
		{[]string{"find", "items", "-exec", "cat", "{}", ";", "-fprint", "records/zz"}, false},
	} {
		if got := findReadExec(tc.argv, r); got != tc.want {
			t.Errorf("findReadExec(%q) = %v, want %v", tc.argv, got, tc.want)
		}
	}
}
