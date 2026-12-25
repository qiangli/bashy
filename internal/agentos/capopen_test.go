// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/syntax"
)

// An effect cap governs what the shell does itself, not only the commands it
// dispatches, through the wiring every agentic runner uses. The engine's cases
// are in bash/interp; these check the policy and that it is wired.
func TestCapGovernsShellOwnEffects(t *testing.T) {
	const fs = "import \"os\"\n"
	for _, tc := range []struct {
		name, pre, cap, body string
		changes              bool
		status               string
	}{
		{"redirect", "", "read", "echo x > n", false, "126"},
		{"substitution", "", "read", "x=$(touch n)", false, "126"},
		{"exit trap", "", "read", "trap 'touch n' EXIT", false, "0"},
		{"sort -o", "", "read", "sort -o n f", false, "126"},
		{"uniq IN OUT", "", "read", "uniq f n", false, "126"},
		{"go call", fs, "read", "err := os.Remove(\"f\")", false, "126"},
		{"go statement", fs, "read", "os.Remove(\"f\")", false, "126"},
		{"network path", "", "read", "echo x > /dev/tcp/127.0.0.1/9", false, "126"},
		{"nested guard cannot widen", "@guard(\"read,write\")\nw() { echo x > n; }\n", "read", "w", false, "126"},
		{"null device and streams", "", "read", "echo x > /dev/null; echo y >&2; echo z > /dev/stderr", false, "0"},
		{"plain filters", "", "read", "sort f; uniq f; x=$(cat f)", false, "0"},
		{"pure go call", "import \"strings\"\n", "read", "s := strings.ToUpper(\"a\"); echo $s", false, "0"},
		{"write allowed", "", "read,write", "echo x > n", true, "0"},
		{"sort -o allowed", "", "read,write", "sort -o n f", true, "0"},
		{"go call vouched", fs + "@effects(\"read,write\")\nw() { err := os.Remove(\"f\"); echo $err; }\n", "read,write", "w", true, "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "f"), []byte("keep\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			src := tc.pre + "@guard(\"" + tc.cap + "\")\ngo() {\n" + tc.body + "\n}\ngo\necho \"status=$?\"\n"
			file, err := syntax.NewParser(syntax.Variant(syntax.LangBashPP)).Parse(strings.NewReader(src), "t.bsh")
			if err != nil {
				t.Fatal(err)
			}
			var out, errOut bytes.Buffer
			env := append(os.Environ(), "BASHY_HINTS=off")
			opts := wireExec([]interp.RunnerOption{interp.Lang(syntax.LangBashPP), interp.Dir(dir)}, false, env, nil, &out, &errOut, false)
			r, err := interp.New(opts...)
			if err != nil {
				t.Fatal(err)
			}
			_ = r.Run(context.Background(), file)
			_, statN := os.Stat(filepath.Join(dir, "n"))
			_, statF := os.Stat(filepath.Join(dir, "f"))
			if changed := statN == nil || statF != nil; changed != tc.changes {
				t.Errorf("changed = %v, want %v\n%s", changed, tc.changes, errOut.String())
			}
			if !strings.Contains(out.String(), "status="+tc.status+"\n") {
				t.Errorf("want status %s, got %q\n%s", tc.status, out.String(), errOut.String())
			}
		})
	}
}
