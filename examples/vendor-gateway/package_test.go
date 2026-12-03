package vendorgateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestReviewerPackage(t *testing.T) {
	var manifests []map[string]any
	for _, p := range []string{"plugin/plugin.json", "plugin/.claude-plugin/plugin.json", "plugin/listing.json"} {
		var m map[string]any
		if err := json.Unmarshal([]byte(readFile(t, p)), &m); err != nil {
			t.Fatal(err)
		}
		manifests = append(manifests, m)
	}
	for _, key := range []string{"name", "version", "keywords"} {
		for _, m := range manifests[1:] {
			if !reflect.DeepEqual(m[key], manifests[0][key]) {
				t.Errorf("manifests disagree on %s", key)
			}
		}
	}
	listing := manifests[2]
	for _, key := range []string{"privacy_policy_url", "support_url"} {
		v, _ := listing[key].(string)
		if !strings.HasPrefix(v, "https://ai.dhnt.io/") {
			t.Errorf("missing public %s", key)
		}
	}
	icon, _ := listing["icon"].(string)
	if icon != "assets/icon.svg" {
		t.Fatal("unexpected icon path")
	}
	if !strings.Contains(readFile(t, "plugin/"+icon), "<svg") {
		t.Error("missing icon")
	}
	_, metadata, body := frontmatter(t, readFile(t, skillPath))
	kept := append(append([]string{}, shapeTools...), "apps_list", "app_open", "approve")
	allowed := map[string]bool{}
	for _, tool := range kept {
		allowed[tool] = true
		if !strings.Contains(body, "`"+tool+"`") {
			t.Errorf("missing kept tool %s", tool)
		}
	}
	listed := strings.Fields(strings.Trim(metadata["shape-tools"], "\""))
	if len(listed) != 11 {
		t.Errorf("want 11 declared tools, got %v", listed)
	}
	for _, tool := range listed {
		if !allowed[tool] {
			t.Errorf("unapproved tool %s", tool)
		}
	}
	for _, tool := range regexp.MustCompile(`\b(?:shape|apps?|desktop|room|page)_[a-z_]+\b`).FindAllString(readFile(t, skillPath), -1) {
		if !allowed[tool] {
			t.Errorf("unapproved skill tool %s", tool)
		}
	}
	if regexp.MustCompile("(?i)\\b(run|hosts|task|delegate)\\b|desktop_|room_").MatchString(readFile(t, skillPath)) {
		t.Error("skill references excluded surface")
	}
	// Inspect every shipped file, including hidden manifests and future assets.
	forbidden := regexp.MustCompile(`gateway\.example|<gateway-origin>|\$\{user_config\.gateway_origin\}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|sk-(ant-)?[A-Za-z0-9_-]{20,}|AKIA[0-9A-Z]{16}|-----BEGIN [A-Z ]*PRIVATE KEY-----|(?i:Bearer\s+[A-Za-z0-9._~-]{12,})|eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+|/Users/[A-Za-z0-9._-]+/|/home/[A-Za-z0-9._-]+/`)
	err := filepath.WalkDir("plugin", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		raw := readFile(t, path)
		if forbidden.MatchString(raw) {
			t.Errorf("placeholder or private material in %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
