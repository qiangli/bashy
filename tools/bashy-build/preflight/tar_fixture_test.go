package main

import (
	"os/exec"
	"strings"
	"testing"
)

// A release recipe may unpack into the working directory (tar -xzf FILE) or
// into another one (tar -C DIR -xzf FILE). The smoke must look for the
// member where that recipe puts it, and must fail if nothing was extracted.
func TestTarFixtureChecksWhereTheRecipeUnpacks(t *testing.T) {
	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{"into the working directory", []string{"-xzf", "go.tar.gz"}, "cat ./member"},
		{"into another directory", []string{"-C", "/usr/local", "-xzf", "go.tar.gz"}, "cat unpack/member"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			label, body := tarFixture(tt.args)
			if label == "" || !strings.Contains(body, tt.want) {
				t.Fatalf("label %q, body %q: want a check with %q", label, body, tt.want)
			}
			if !strings.Contains(body, "\nrm member\n") {
				t.Fatalf("body %q keeps the source member, so the check passes with no extraction", body)
			}
			cmd := exec.Command("sh", "-ec", body)
			cmd.Dir = t.TempDir()
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("fixture failed with a real tar: %v\n%s\n%s", err, out, body)
			}
		})
	}
}
