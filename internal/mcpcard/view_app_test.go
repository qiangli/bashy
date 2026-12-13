package mcpcard

import (
	"strings"
	"testing"
)

func TestViewAppHTML(t *testing.T) {
	html := AppHTML()
	for _, forbidden := range []string{"http://", "https://", "innerHTML", "fetch(", "tools/call", "<button"} {
		if strings.Contains(html, forbidden) {
			t.Fatalf("embedded view contains %q", forbidden)
		}
	}
	for _, required := range []string{viewCSS, "ui/initialize", "ui/notifications/initialized", "ui/notifications/tool-result", "dhnt.view/v1", "textContent", "case 'actions'", "case 'diff'"} {
		if !strings.Contains(html, required) {
			t.Fatalf("missing %q", required)
		}
	}
}

func TestViewRecordSectionTitle(t *testing.T) {
	for _, tc := range []struct{ record, want string }{
		{`"app":"fallback","id":"id","name":"name","title":"title"`, "title"},
		{`"app":"fallback","id":"id","name":"name"`, "name"},
		{`"app":"fallback","id":12`, "12"},
		{`"count":2,"app":"first","other":"second"`, "first"},
		{`"count":2`, "1"},
	} {
		view, err := FromJSON("", []byte("[{"+tc.record+`,"children":[{"x":1}]}]`))
		if err != nil {
			t.Fatal(err)
		}
		if view.Blocks[0].Title != tc.want {
			t.Fatalf("%s: %q", tc.record, view.Blocks[0].Title)
		}
	}
}
