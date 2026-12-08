package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const at = "2026-12-08T10:40:00Z"

func fake(args ...string) ([]byte, error) {
	var out string
	if len(args) >= 3 && strings.Join(args[:3], " ") == "feed read --json" {
		return []byte(`[{"id":"42","time":"` + at + `","title":"Road bikes","summary":"In stock","command":"bashy feed read 42"}]`), nil
	}
	switch strings.Join(args, " ") {
	case "approve list --json":
		out = `{"approvals":[{"id":"req-1","created":"` + at + `","need":{"title":"Order a tube","recommend":"yes"}}]}`
	case "meet list --json":
		out = `{"t":"node","type":"meet/room","attrs":{"id":"family","name":"Family","participants":["owner"]}}`
	case "meet brief family --as owner --all --json":
		out = `{"changes":{"items":[{"ts":"` + at + `","text":"Dinner moved to Saturday."}]}}`
	case "chat read --json":
		out = `[{"id":"dm-1","contact":"Mom","events":[{"ts":"` + at + `","text":"Bring dessert"}]}]`
	case "inbox --json":
		out = `{"source":"mb","seq":1,"at":"` + at + `","topic":"Deploy complete","body":"Done"}`
	case "todo list --json":
		out = `{"t":"header"}
{"t":"node","kind":"todo","attrs":{"id":"5f2a","created":"` + at + `","title":"Site is blocked","state":"blocked"}}`
	case "profile show --json":
		out = `{"profile":{"id":"p-fixture-owner"}}`
	case "apps list --json":
		out = `{"connected":[{"name":"storefront","added_at":"` + at + `","level":"A1"}]}`
	default:
		return nil, fmt.Errorf("unexpected fake call %v", args)
	}
	return []byte(out), nil
}

func sameShape(t *testing.T, actual, fixture any) {
	t.Helper()
	switch sample := fixture.(type) {
	case map[string]any:
		row, ok := actual.(map[string]any)
		if !ok || len(row) != len(sample) {
			t.Fatalf("shape mismatch\nactual: %v\nfixture: %v", actual, sample)
		}
		for key, value := range sample {
			sameShape(t, row[key], value)
		}
	case []any:
		rows, ok := actual.([]any)
		if !ok || len(rows) == 0 {
			t.Fatalf("expected populated array, got %v", actual)
		}
		for i, row := range rows {
			sameShape(t, row, sample[min(i, len(sample)-1)])
		}
	default:
		if reflect.TypeOf(actual) != reflect.TypeOf(fixture) {
			t.Fatalf("expected %T, got %T", fixture, actual)
		}
	}
}

func TestContract(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BASHY_HOME", "")
	t.Setenv("BASHY_AGENT", "owner")
	now, _ := time.Parse(time.RFC3339, "2026-12-08T16:00:00Z")
	var out bytes.Buffer
	if err := run([]string{"--json"}, &out, fake, now); err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile("today.json")
	if err != nil {
		t.Fatal(err)
	}
	var actual, sample any
	if err := json.Unmarshal(out.Bytes(), &actual); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(fixture, &sample); err != nil {
		t.Fatal(err)
	}
	sameShape(t, actual, sample)
	var doc document
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Schema != "dhnt.today/v1" || doc.Owner != "p-fixture-owner" || doc.Limited || len(doc.Sections) != 5 {
		t.Fatalf("unexpected document: %+v", doc)
	}
	out.Reset()
	if err := run(nil, &out, fake, now); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for i, section := range doc.Sections {
		want := sample.(map[string]any)["sections"].([]any)[i].(map[string]any)["id"]
		if section.ID != want {
			t.Fatalf("section %d = %s, want %s", i, section.ID, want)
		}
		for j, item := range section.Items {
			before, after, found := strings.Cut(text, item.Title)
			if !found || !strings.Contains(before, section.Title) && j == 0 {
				t.Fatalf("missing %q in render", item.Title)
			}
			text = after
		}
	}
	if !strings.HasSuffix(out.String(), doc.CaughtUp+"\n") ||
		!strings.Contains(out.String(), "[1] Yes  [2] No") ||
		!strings.Contains(out.String(), "[2] bashy approve deny req-1") {
		t.Fatalf("missing answers or closing line: %s", &out)
	}
	out.Reset()
	if err := run([]string{"seen"}, &out, fake, now); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(home, ".bashy", "apps", "today", "last_seen"))
	if err != nil || strings.TrimSpace(string(data)) != now.Format(time.RFC3339Nano) {
		t.Fatalf("mark = %q, error = %v", data, err)
	}
	out.Reset()
	if err := run([]string{"--json"}, &out, fake, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if !doc.LastSeen.Equal(now) || len(doc.Sections) != 0 {
		t.Fatalf("mark did not filter older items: %+v", doc)
	}
}

func TestMissingFeedJSON(t *testing.T) {
	composer := composer{since: time.Unix(0, 0), run: func(args ...string) ([]byte, error) {
		if args[0] == "feed" {
			return nil, fmt.Errorf("unknown flag --json")
		}
		return fake(args...)
	}}
	doc := composer.compose(time.Now(), "owner", "owner", "")
	if !doc.Limited || !strings.Contains(doc.LimitedReason, "feed read --json") || len(doc.Sections) != 4 {
		t.Fatalf("unexpected limited result: %+v", doc)
	}
}

func TestGroupUsesOnlyGroupSources(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("BASHY_HOME", "")
	t.Setenv("BASHY_AGENT", "owner")
	t.Setenv("BASHY_TODAY_HOST", "host")
	groupCalls := func(args ...string) ([]byte, error) {
		var out string
		switch strings.Join(args, " ") {
		case "profile show --json":
			return fake(args...)
		case "approve list --json":
			out = `{"approvals":[
				{"id":"group-approval","created":"` + at + `","need":{"title":"Shared decision","refs":["group:crew"]}},
				{"id":"personal-approval","created":"` + at + `","need":{"title":"Private question"}}
			]}`
		case "meet list --json":
			out = `{"t":"node","type":"meet/room","attrs":{"id":"crew-room","topic":"crew","shared":true}}
{"t":"node","type":"meet/room","attrs":{"id":"personal-room","topic":"crew","shared":false}}`
		case "meet brief crew-room --as owner --all --json":
			out = `{"changes":{"items":[
				{"ts":"` + at + `","text":"Shared note"},
				{"ts":"` + at + `","text":"Private note","to":"owner","directed":true}
			]}}`
		case "share ls host --json":
			out = `{"shares":[
				{"app":"shared-app","groups":["crew"],"created":"` + at + `"},
				{"app":"unrelated-app","groups":["another-team"],"created":"` + at + `"}
			]}`
		default:
			t.Fatalf("unexpected team call: %v", args)
		}
		return []byte(out), nil
	}
	var buf bytes.Buffer
	now := time.Now().UTC()
	if err := run([]string{"--group", "crew", "--json"}, &buf, groupCalls, now); err != nil {
		t.Fatal(err)
	}
	var doc document
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	want := []string{"approve:group-approval", "room:crew-room", "app:host/shared-app"}
	if len(doc.Sections) != len(want) || doc.Limited {
		t.Fatalf("team result = %s", &buf)
	}
	for i, section := range doc.Sections {
		if len(section.Items) != 1 || section.Items[0].ID != want[i] {
			t.Fatalf("section %d = %+v, want %s", i, section, want[i])
		}
	}
	if strings.Contains(buf.String(), "Private") {
		t.Fatalf("team result contains personal material: %s", &buf)
	}
	if err := run([]string{"seen"}, &buf, groupCalls, now); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := run([]string{"--group", "crew", "--json"}, &buf, groupCalls, now); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Shared note") {
		t.Fatalf("personal seen advanced the team mark: %s", &buf)
	}
}

func TestTodayAnswer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("BASHY_AGENT", "owner")
	now, _ := time.Parse(time.RFC3339, at)
	var applied [][]string
	calls := func(args ...string) ([]byte, error) {
		if len(args) == 3 && args[0] == "approve" && args[1] != "list" {
			applied = append(applied, args)
			return []byte("Approval recorded"), nil
		}
		return fake(args...)
	}

	var out bytes.Buffer
	err := run([]string{"answer", "missing", "deny", "--json"}, &out, calls, now)
	if err == nil || !strings.Contains(err.Error(), "not on the current page") || !strings.Contains(err.Error(), "bashy today") || len(applied) != 0 {
		t.Fatalf("missing approval: err=%v, applied=%v", err, applied)
	}
	if err := run([]string{"answer", "req-1", "allow", "--json"}, &out, calls, now); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(applied, [][]string{{"approve", "allow", "req-1"}}) || !json.Valid(out.Bytes()) {
		t.Fatalf("applied=%v, output=%q", applied, out.String())
	}

	out.Reset()
	if err := run([]string{"seen"}, &out, calls, now); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"answer", "req-1", "deny"}, &out, calls, now); err == nil || len(applied) != 1 {
		t.Fatalf("approval before last-seen mark: err=%v, applied=%v", err, applied)
	}
}
