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

// A refusal by a limit must reach the status of the limited function and of
// the script, whatever the script does after it.
func TestLimitStopIsNotSuccess(t *testing.T) {
	const w = "@guard(\"read\")\nf() { echo x > n; echo after; }\n"
	for _, tc := range []struct {
		name, src string
		status    string
		stops     bool
	}{
		{"body goes on", w + "f; echo \"status=$?\"", "126", true},
		{"or true", w + "f || true; echo \"status=$?\"", "0", true},
		{"pipeline", w + "f | cat; echo \"status=$?\"", "0", true},
		{"background", w + "f & wait; echo \"status=$?\"", "0", true},
		{"substitution", w + "x=$(f); echo \"status=$?\"", "126", true},
		{"command refused", "@guard(\"read\")\nf() { touch n || true; }\nf; echo \"status=$?\"", "126", true},
		{"declared effects refused", "@effects(\"write\")\nw() { echo x > n; }\n@guard(\"read\")\nf() { w || true; }\nf; echo \"status=$?\"", "126", true},
		{"outer limit hears an inner one", "@effects(\"read\")\nw() { echo x > n; }\n@guard(\"read\")\nf() { w || true; }\nf; echo \"status=$?\"", "126", true},
		{"own failure kept", "@guard(\"read\")\nf() { cat f; return 7; }\nf; echo \"status=$?\"", "7", false},
		{"nothing refused", "@guard(\"read\")\nf() { cat f; }\nf; echo \"status=$?\"", "0", false},
		{"next call starts clean", w + "@guard(\"read\")\ng() { cat f; }\nf; g; echo \"status=$?\"", "0", true},
		{"no limit", "cat none; echo \"status=$?\"", "1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "f"), []byte("keep\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			file, err := syntax.NewParser(syntax.Variant(syntax.LangBashPP)).Parse(strings.NewReader(tc.src), "t.bsh")
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir}
			opts := wireExec([]interp.RunnerOption{interp.Lang(syntax.LangBashPP), interp.Dir(dir)}, false, env, nil, &out, &out, false)
			r, err := interp.New(opts...)
			if err != nil {
				t.Fatal(err)
			}
			ctx, stops := withLimitRoot(context.Background())
			_ = r.Run(ctx, file)
			if !strings.Contains(out.String(), "status="+tc.status+"\n") {
				t.Errorf("want status=%s; output %q", tc.status, out.String())
			}
			if got := stops.scriptStatus(0) == capDeniedStatus; got != tc.stops {
				t.Errorf("script stopped = %v, want %v", got, tc.stops)
			}
			if _, err := os.Stat(filepath.Join(dir, "n")); err == nil {
				t.Error("the refused write happened")
			}
		})
	}
}

// A saved skill runs behind dag's own limit handler as well.
func TestLimitStopFailsSkill(t *testing.T) {
	for _, step := range []string{"echo x > n", "touch n || true", "touch n; return 7"} {
		var out bytes.Buffer
		dir := t.TempDir()
		body := "@guard(\"read\")\nf() { " + step + "; echo fine; }\nf\necho end\n"
		code, err := runSkillBashSharp(context.Background(), dir, []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir}, body, &out, &out)
		if err != nil || code != capDeniedStatus {
			t.Errorf("%s: code %d err %v, want %d; output %q", step, code, err, capDeniedStatus, out.String())
		}
	}
}
