package agentos

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/team"
)

func TestContextIncludesChain(t *testing.T) {
	report := collectContext()
	if report.Chain == nil {
		t.Fatal("collectContext has no chain section")
	}
	if report.Chain.BlockingQuestion != team.BlockingQuestionLine {
		t.Fatalf("blocking question = %q, want constant %q", report.Chain.BlockingQuestion, team.BlockingQuestionLine)
	}
	b, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"chain"`) || !strings.Contains(string(b), team.BlockingQuestionLine) {
		t.Fatalf("context JSON missing chain/blocking line: %s", b)
	}
	// Never fail because of the chain: either links or an error line is present.
	if len(report.Chain.Links) == 0 && report.Chain.Error == "" {
		t.Fatalf("chain has neither links nor error: %+v", report.Chain)
	}
}

func TestSkillFilesContainBlockingQuestionLine(t *testing.T) {
	for _, rel := range []string{"skills/bashy/SKILL.md", "skills/bashy/commands/team.md"} {
		body := readRepoFile(t, rel)
		if !strings.Contains(body, team.BlockingQuestionLine) {
			t.Errorf("%s does not contain the verbatim blocking-question line", rel)
		}
	}
}
