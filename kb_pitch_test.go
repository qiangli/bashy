package bashy

import (
	"os"
	"strings"
	"testing"
)

// bashy kb rewrites kb/defaults/index.md when a page is added and drops the
// pitch, so this check runs with the normal tests.
func TestDefaultKBLeadsWithApprovedPitch(t *testing.T) {
	const pitch = "**Bashy: your tools, apps and team, the same in every AI assistant.**"
	for _, path := range []string{
		"kb/defaults/index.md",
		"kb/defaults/pages/start-here.md",
		"kb/defaults/pages/what-is-dhnt-and-bashy.md",
	} {
		t.Run(path, func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			body := strings.TrimSpace(string(raw))
			if strings.HasPrefix(body, "---\n") {
				parts := strings.SplitN(body, "\n---\n", 2)
				if len(parts) != 2 {
					t.Fatal("invalid frontmatter: close it with --- before the page body")
				}
				body = strings.TrimSpace(parts[1])
			} else if strings.HasPrefix(body, "# kb index\n") {
				body = strings.TrimSpace(strings.TrimPrefix(body, "# kb index\n"))
			}
			if !strings.HasPrefix(body, pitch) {
				t.Errorf("page does not lead with the approved pitch; put %q first in %s", pitch, path)
			}
		})
	}
}
