package main

import (
	"bytes"
	"slices"
	"testing"

	"github.com/qiangli/bashy/custom/adapter"
	"github.com/qiangli/yoke/external/gh"
	"github.com/spf13/cobra"
)

func TestStandaloneExplainAndDeps(t *testing.T) {
	cmd := gh.NewGhCmd()
	var out, errBuf bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	code := adapter.RunCobraArgs(cmd, []string{"--explain"}, "", nil)
	if code != 0 || out.Len() == 0 {
		t.Fatalf("gh --explain exited %d: out=%q err=%q", code, out.String(), errBuf.String())
	}
	adapter.AssertStandaloneDeps(t, "gh", "github.com/qiangli/yoke/external/gh")
}

// TestGHNativeJSONFlagsReachGHUnchanged pins stories dd6f0eb5/77bb44ae on
// the standalone adapter path (custom/internal/adapter.RunCobra, the code
// optional/gh/main.go runs): a stub gh (recording cobra command, no network)
// must receive its documented --json/--jq/--template vectors unchanged.
func TestGHNativeJSONFlagsReachGHUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"repo view --json name", []string{"repo", "view", "OWNER/REPO", "--json", "name"}},
		{"repo view --json visibility", []string{"repo", "view", "OWNER/REPO", "--json", "visibility"}},
		{"repo view --json=nameWithOwner", []string{"repo", "view", "OWNER/REPO", "--json=nameWithOwner"}},
		{"pr list --json --jq", []string{"pr", "list", "--json", "number", "--jq", ".[0]"}},
		{"pr list --json --template", []string{"pr", "list", "--json", "number", "--template", "{{.number}}"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			stub := &cobra.Command{
				Use: "gh", DisableFlagParsing: true, SilenceUsage: true, SilenceErrors: true,
				RunE: func(_ *cobra.Command, a []string) error { got = a; return nil },
			}
			var out, errBuf bytes.Buffer
			stub.SetOut(&out)
			stub.SetErr(&errBuf)
			if code := adapter.RunCobraArgs(stub, tc.args, "", nil); code != 0 {
				t.Fatalf("RunCobraArgs(%v) = %d, want 0 (err=%q)", tc.args, code, errBuf.String())
			}
			if !slices.Equal(got, tc.args) {
				t.Fatalf("stub gh received %v, want %v unchanged", got, tc.args)
			}
		})
	}
}
