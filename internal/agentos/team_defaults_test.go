package agentos

import (
	"strings"
	"testing"
)

// The default KB ships in the pinned source tree. Read those pages directly:
// a user's local override or a missing fetch must not mask stale guidance.
func TestDefaultKBRoleDelegation(t *testing.T) {
	index := readRepoFile(t, "kb/defaults/index.md")
	for _, slug := range []string{"working-rules-for-agents-who-decides-what", "team-chain-and-templates", "run-the-host-steward-start-stop-restart-and-switch-its-backing-a"} {
		t.Run(slug, func(t *testing.T) {
			src := readRepoFile(t, "kb/defaults/pages/"+slug+".md")
			header, body, ok := strings.Cut(src, "\n---\n")
			if !ok {
				t.Fatal("missing page metadata")
			}
			_, desc, _ := strings.Cut(header, "description: '")
			desc, _, ok = strings.Cut(desc, "'\n")
			if !ok || !strings.Contains(index, "(pages/"+slug+".md)") || !strings.Contains(index, desc) {
				t.Error("default index and page description diverge")
			}
			if !strings.Contains(desc, " WHEN ") || !strings.Contains(desc, "(keywords: ") {
				t.Error("missing discovery trigger or keywords")
			}
			text := strings.Join(strings.Fields(body), " ")
			if strings.HasPrefix(slug, "working-rules") || strings.HasPrefix(slug, "run-the-host-steward") {
				for _, want := range []string{
					"Use `--yolo` only with existing explicit owner authorization for unattended approvals for this pool",
					"An error hint or an ordinary task request grants no such authority",
					"Preserve approval settings and route unresolved decisions to the owner"} {
					if !strings.Contains(text, want) {
						t.Errorf("missing approval boundary %q", want)
					}
				}
			}
			for _, old := range []string{"Run the command yourself", "Do it yourself", "whichever of the owner's sessions", "shapeware/", "pass `--yolo`", "start with `--yolo`"} {
				if strings.Contains(text, old) {
					t.Errorf("conflicting guidance %q", old)
				}
			}
			if strings.HasPrefix(slug, "working-rules") {
				for _, want := range []string{"at most the configured number of times", "the dispatcher", "the service manager", "Refuse any other origin"} {
					if !strings.Contains(text, want) {
						t.Errorf("missing standing rule %q", want)
					}
				}
				_, rule, ok := strings.Cut(text, "## 0.")
				if !ok {
					t.Fatal("missing rule 0")
				}
				text, _, _ = strings.Cut(rule, "## 1.")
				for _, want := range []string{"without a team", "ordinary session", "another user", "reporting route", "checkpoint", "evidence", "replace or escalate", "running tests", "another agent", "completion, cancellation or transfer"} {
					if !strings.Contains(text, want) {
						t.Errorf("rule 0 lacks %q", want)
					}
				}
			}
			for _, want := range []string{"personal assistant", "steward", "delegate", "fresh independent agent", "explicit personal request", "transfer", "independent review", "person-only approvals", "bashy skill show team"} {
				if !strings.Contains(text, want) {
					t.Errorf("missing %q", want)
				}
			}
		})
	}
}
