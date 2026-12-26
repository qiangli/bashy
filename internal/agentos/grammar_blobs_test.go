package agentos

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The release embeds only the grammars named in gotreesitter's
// blob_source_embedded_bashy.go. A language that yoke or gfy starts to load
// must be added there, or it would be missing in the release only.
func TestReleaseEmbedsEveryGrammarInUse(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", "{{.ImportPath}}|{{.Dir}}",
		"github.com/odvcencio/gotreesitter/grammars", "github.com/qiangli/yoke/pkg/treesitter", "github.com/qiangli/gfy/pkg/extract").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	dirs := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		path, dir, _ := strings.Cut(strings.TrimSpace(line), "|")
		dirs[path] = dir
	}
	raw, err := os.ReadFile(filepath.Join(dirs["github.com/odvcencio/gotreesitter/grammars"], "blob_source_embedded_bashy.go"))
	if err != nil {
		t.Fatal(err)
	}
	embedded := map[string]bool{}
	for _, m := range regexp.MustCompile(`grammar_blobs/(\w+)\.bin`).FindAllStringSubmatch(string(raw), -1) {
		embedded[strings.ReplaceAll(m[1], "_", "")] = true
	}
	call := regexp.MustCompile(`grammars\.([A-Z]\w*)Language\b`)
	used := 0
	for _, path := range []string{"github.com/qiangli/yoke/pkg/treesitter", "github.com/qiangli/gfy/pkg/extract"} {
		files, _ := filepath.Glob(filepath.Join(dirs[path], "*.go"))
		for _, file := range files {
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range call.FindAllStringSubmatch(string(src), -1) {
				used++
				if !embedded[strings.ToLower(m[1])] {
					t.Errorf("%s uses %s, which the release does not embed; add it to gotreesitter's grammars/blob_source_embedded_bashy.go", file, m[1])
				}
			}
		}
	}
	if used < 20 {
		t.Fatalf("found only %d uses; the search no longer matches the code", used)
	}
}
