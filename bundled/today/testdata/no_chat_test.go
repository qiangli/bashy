package main

import (
	"bytes"
	"encoding/json"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A-10: bashy today --json (dhnt.today/v1) and the hosted copy contain no chat
// text, even when the sandbox home holds assistant chat transcripts.
func TestRecordCarriesNoChat(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	t.Setenv("BASHY_AGENT", "owner")

	const sentinel = "SECRET_CHAT_SENTINEL_976_B2"
	// Place realistic chat transcripts under the sandbox home where meet/chat
	// stores live. The real Today record builder must never leak them.
	for _, rel := range []string{
		filepath.Join(".bashy", "meet", "dm-assistant.jsonl"),
		filepath.Join(".bashy", "chat", "messages.jsonl"),
	} {
		full := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(`{"from":"owner","body":"`+sentinel+`"}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	now, _ := time.Parse(time.RFC3339, "2026-12-08T16:00:00Z")
	var out bytes.Buffer
	if err := run([]string{"--json"}, &out, fake, now); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), sentinel) {
		t.Fatalf("dhnt.today/v1 record leaked chat text %q", sentinel)
	}
	var root map[string]any
	if err := json.Unmarshal(out.Bytes(), &root); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"chat", "chat_messages", "assistant_chat", "today_chat"} {
		if _, ok := root[forbidden]; ok {
			t.Fatalf("dhnt.today/v1 record must not carry key %q", forbidden)
		}
	}

	// Render the real hosted page.html template against the same document and
	// verify neither the template nor the rendered hosted copy carries chat.
	pagePath := filepath.Join(os.Getenv("BASHY_TODAY_TEMPLATE_DIR"), "page.html")
	tmplBytes, err := os.ReadFile(pagePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"today-chat", "chat-slot", "assistant-chat", sentinel} {
		if strings.Contains(strings.ToLower(string(tmplBytes)), strings.ToLower(marker)) {
			t.Fatalf("hosted page.html template must not contain %q", marker)
		}
	}
	var doc document
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	tmpl, err := template.New("page").Parse(string(tmplBytes))
	if err != nil {
		t.Fatal(err)
	}
	var htmlOut bytes.Buffer
	if err := tmpl.Execute(&htmlOut, doc); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(htmlOut.String(), sentinel) {
		t.Fatalf("rendered hosted copy leaked chat text %q", sentinel)
	}
}
