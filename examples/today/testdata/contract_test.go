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
	case "sprint status --json":
		out = `{"result":{"now":"` + at + `","on_clock":[{"id":1}],"overdue":[],"idle":[{"id":2},{"id":3}]}}`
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
	// Only the sprint board's counts remain: they are the board's state, not
	// news, so a dashboard keeps them after seen.
	if !doc.LastSeen.Equal(now) || len(doc.Sections) != 1 || len(doc.Sections[0].Items) != 1 || doc.Sections[0].Items[0].ID != "sprint:status" {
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

// A read that misses the budget (inbox syncs over the network first) must not
// hold the page: today answers within the budget, names the read as updating,
// starts one background refresh, and shows the cached answer once there is one.
func TestSlowReadAnswersWithinBudget(t *testing.T) {
	t.Setenv("BASHY_HOME", t.TempDir())
	budget := readBudget
	readBudget = 300 * time.Millisecond
	defer func() { readBudget = budget }()
	refreshes := 0
	spawn := spawnRefresh
	spawnRefresh = func(string) { refreshes++ }
	defer func() { spawnRefresh = spawn }()
	slow := func(args ...string) ([]byte, error) {
		if strings.Join(args, " ") == "inbox --json" {
			time.Sleep(2 * time.Second)
		}
		return fake(args...)
	}
	now := time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC)
	look := func(calls func(...string) ([]byte, error)) document {
		t.Helper()
		var out bytes.Buffer
		started := time.Now()
		if err := run([]string{"--json"}, &out, calls, now); err != nil {
			t.Fatal(err)
		}
		if took := time.Since(started); took > time.Second {
			t.Fatalf("today took %s with a slow read", took)
		}
		var doc document
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	has := func(doc document, title string) bool {
		for _, s := range doc.Sections {
			for _, it := range s.Items {
				if it.Title == title {
					return true
				}
			}
		}
		return false
	}
	first := look(slow)
	if len(first.Updating) != 1 || first.Updating[0] != "inbox --json" || first.Limited || has(first, "1 new inbox message") || !has(first, "Order a tube") || refreshes != 1 {
		t.Fatalf("first look = %+v (refreshes %d)", first, refreshes)
	}
	var out bytes.Buffer
	if err := run([]string{"refresh"}, &out, fake, now); err != nil || out.Len() != 0 {
		t.Fatalf("refresh: %v %q", err, out.String())
	}
	second := look(slow)
	if len(second.Updating) != 1 || !has(second, "1 new inbox message") {
		t.Fatalf("cached look = %+v", second)
	}
	// A failing read with a cached answer shows the cache, not an error.
	failing := func(args ...string) ([]byte, error) {
		if strings.Join(args, " ") == "inbox --json" {
			return nil, fmt.Errorf("rename: no such file")
		}
		return fake(args...)
	}
	third := look(failing)
	if third.Limited || len(third.Updating) != 1 || !has(third, "1 new inbox message") {
		t.Fatalf("failed read with a cache = %+v", third)
	}
}

// today is a summary: several items in a part fold into one line with the
// count, a hint and the command that opens the full view; Work is stats.
func TestTodayIsASummary(t *testing.T) {
	t.Setenv("BASHY_HOME", t.TempDir())
	many := func(args ...string) ([]byte, error) {
		switch strings.Join(args, " ") {
		case "approve list --json":
			return []byte(`{"approvals":[{"id":"a","created":"` + at + `","need":{"title":"One"}},{"id":"b","created":"` + at + `","need":{"title":"Two"}},{"id":"c","created":"` + at + `","need":{"title":"Three"}},{"id":"d","created":"` + at + `","need":{"title":"Four"}}]}`), nil
		case "inbox --json":
			return []byte(`{"source":"mb","seq":1,"at":"` + at + `","from":"manager","topic":"mb"}
{"source":"mb","seq":2,"at":"` + at + `","from":"manager","topic":"mb"}
{"source":"mb","seq":3,"at":"` + at + `","from":"worker","topic":"mb"}`), nil
		}
		return fake(args...)
	}
	var out bytes.Buffer
	if err := run([]string{"--json"}, &out, many, time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	var doc document
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	byID := map[string][]item{}
	for _, s := range doc.Sections {
		byID[s.ID] = s.Items
	}
	needs := byID["needs_you"]
	if len(needs) != 1 || needs[0].Title != "4 approvals waiting" || needs[0].Next != "bashy approve list" || !strings.Contains(needs[0].Summary, "and 1 more") {
		t.Fatalf("needs you = %+v", needs)
	}
	work := byID["work"]
	if len(work) != 3 || work[0].Title != "3 new inbox messages" || work[0].Summary != "From manager (2), worker (1)." || work[0].Next != "bashy inbox" ||
		work[1].Next != "bashy todo list" || work[2].Summary != "1 on the clock, 0 overdue, 2 idle." || work[2].Next != "bashy sprint board" {
		t.Fatalf("work = %+v", work)
	}
}

// --html renders the app's own page.html with the document: the web view a
// person replaces by shaping, framed by dhnt.io as sent.
func TestTodayHTMLRendersTheAppPage(t *testing.T) {
	t.Setenv("BASHY_HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("BASHY_TODAY_TEMPLATE_DIR", dir)
	now := time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	if err := run([]string{"--html"}, &out, fake, now); err == nil || !strings.Contains(err.Error(), "page.html") {
		t.Fatalf("missing page.html must name the fix: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "page.html"), []byte(`<p>{{range .Sections}}[{{.Title}}]{{end}} {{(index (index .Sections 0).Items 0).Title}}</p>`), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"--html"}, &out, fake, now); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "[Needs you][People][Work][Following][Apps]") || !strings.Contains(got, "Order a tube") {
		t.Fatalf("page = %s", got)
	}
	if err := run([]string{"--html", "--json"}, &out, fake, now); err == nil {
		t.Fatal("--html with --json must be refused")
	}
}

func TestTodayOrdersAndStandingWishesSummary(t *testing.T) {
	home := t.TempDir()
	bashyHome := filepath.Join(home, ".bashy")
	t.Setenv("HOME", home)
	t.Setenv("BASHY_HOME", bashyHome)
	t.Setenv("BASHY_AGENT", "owner")
	t.Setenv("BASHY_TODAY_HOST", "host")

	ordersDir := filepath.Join(bashyHome, "apps", "orders")
	if err := os.MkdirAll(ordersDir, 0700); err != nil {
		t.Fatal(err)
	}
	writeOrder := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(ordersDir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeOrder("ord-1.json", `{"schema":"dhnt.order/v1","id":"ord-1","shop":"Riverside Bikes","status":"open","created_at":"`+at+`","updated_at":"`+at+`","currency":"USD","total_cents":1200}`)
	writeOrder("ord-closed.json", `{"schema":"dhnt.order/v1","id":"ord-closed","shop":"Old Shop","status":"closed","created_at":"`+at+`","updated_at":"`+at+`","currency":"USD","total_cents":900}`)
	writeOrder("ord-team.json", `{"schema":"dhnt.order/v1","id":"ord-team","shop":"Team Supply","group":"crew","status":"open","created_at":"`+at+`","updated_at":"`+at+`","currency":"USD","total_cents":4500}`)

	// Test YAML standing wish fallback first, then JSON standing wishes.
	if err := os.WriteFile(filepath.Join(bashyHome, "apps", "wishes.yaml"), []byte("schema: dhnt.wishes/v1\nwishes:\n  - id: wish-1\n    text: \"road bikes stock\"\n"), 0600); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 8, 16, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	if err := run([]string{"--json"}, &out, fake, now); err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile("today.json")
	if err != nil {
		t.Fatal(err)
	}
	var actual, sample any
	if json.Unmarshal(out.Bytes(), &actual) != nil || json.Unmarshal(fixture, &sample) != nil {
		t.Fatal("unmarshal shape check")
	}
	sameShape(t, actual, sample)

	var doc document
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	byID := map[string][]item{}
	for _, s := range doc.Sections {
		byID[s.ID] = s.Items
	}
	var openOrd *item
	for i := range byID["work"] {
		if byID["work"][i].ID == "order:open" {
			openOrd = &byID["work"][i]
		}
	}
	if openOrd == nil || openOrd.Title != "1 open order" || openOrd.Summary != "Riverside Bikes ($12.00)." || openOrd.Next != "bashy apps orders" {
		t.Fatalf("unexpected open order summary in Work: %+v (work=%+v)", openOrd, byID["work"])
	}
	if strings.Contains(out.String(), "Old Shop") || strings.Contains(out.String(), "Team Supply") {
		t.Fatalf("closed or team order leaked into personal Today: %s", &out)
	}
	following := byID["following"]
	if len(following) != 2 || following[0].ID != "wish:matches" || following[0].Title != "1 standing wish match" ||
		following[0].Next != "bashy apps wish match" || !strings.Contains(following[0].Summary, "road bikes stock: Road bikes") {
		t.Fatalf("unexpected wish match summary in Following: %+v", following)
	}

	// Multiple personal open orders fold into shop counts.
	writeOrder("ord-2.json", `{"schema":"dhnt.order/v1","id":"ord-2","shop":"Hilltop Cycles","status":"open","created_at":"`+at+`","updated_at":"`+at+`","currency":"USD","total_cents":1500}`)
	out.Reset()
	if err := run([]string{"--json"}, &out, fake, now); err != nil || json.Unmarshal(out.Bytes(), &doc) != nil {
		t.Fatal("second today run")
	}
	for _, s := range doc.Sections {
		if s.ID == "work" {
			for _, it := range s.Items {
				if it.ID == "order:open" && (it.Title != "2 open orders" || !strings.HasPrefix(it.Summary, "From ") || it.Next != "bashy apps orders") {
					t.Fatalf("multi-order summary: %+v", it)
				}
			}
		}
	}

	// Team today shows only the team's open order.
	groupCalls := func(args ...string) ([]byte, error) {
		switch strings.Join(args, " ") {
		case "profile show --json":
			return fake(args...)
		case "approve list --json":
			return []byte(`{"approvals":[]}`), nil
		case "meet list --json":
			return []byte(`{"t":"node","type":"meet/room","attrs":{"id":"crew-room","topic":"crew","shared":true}}`), nil
		case "meet brief crew-room --as owner --all --json":
			return []byte(`{"changes":{"items":[]}}`), nil
		case "share ls host --json":
			return []byte(`{"shares":[]}`), nil
		default:
			t.Fatalf("unexpected group call: %v", args)
			return nil, nil
		}
	}
	out.Reset()
	if err := run([]string{"--group", "crew", "--json"}, &out, groupCalls, now); err != nil || json.Unmarshal(out.Bytes(), &doc) != nil {
		t.Fatalf("team today: %v", err)
	}
	if len(doc.Sections) != 1 || doc.Sections[0].ID != "work" || len(doc.Sections[0].Items) != 1 ||
		doc.Sections[0].Items[0].Summary != "Team Supply ($45.00)." || doc.Sections[0].Items[0].Next != "bashy apps orders --group crew" {
		t.Fatalf("team order summary: %+v", doc.Sections)
	}
}
