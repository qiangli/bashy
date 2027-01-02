package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/qiangli/bashy/examples/today/runner/recovery"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const at = "2026-12-08T10:40:00Z"

func fake(args ...string) ([]byte, error) {
	var out string
	if len(args) >= 3 && strings.Join(args[:3], " ") == "feed read --json" {
		return []byte(`[{"id":"42","time":"` + at + `","title":"Road bikes","summary":"In stock","command":"bashy feed read 42"}]`), nil
	}
	if len(args) >= 4 && strings.Join(args[:4], " ") == "apps wish match --json" {
		return []byte(`[]`), nil
	}
	if len(args) >= 4 && strings.Join(args[:4], " ") == "fetch --json --timeout 1s" {
		switch args[4] {
		case "http://127.0.0.1:22749/club/today.json":
			return []byte(`{"status_code":200,"body":"{\"schema\":\"dhnt.today.app/v1\",\"rows\":[{\"id\":\"events\",\"title\":\"2 upcoming events, 3 going\",\"count\":2,\"next\":\"bashy club organizer\"}]}"}`), nil
		case "http://127.0.0.1:22749/viewer/today.json":
			return []byte(`{"status_code":404,"body":"404 page not found"}`), nil
		}
	}
	switch strings.Join(args, " ") {
	case "peer status --json":
		out = `{"t":"header"}
{"t":"node","type":"outpost/peer","attrs":{"host":"a","owned":true,"online":true}}
{"t":"node","type":"outpost/peer","attrs":{"host":"b","owned":true,"online":true}}
{"t":"node","type":"outpost/peer","attrs":{"host":"c","owned":true,"online":true}}
{"t":"node","type":"outpost/peer","attrs":{"host":"d","owned":true,"online":false}}
{"t":"node","type":"outpost/peer","attrs":{"host":"shared","owned":false,"online":true}}`
	case "resource system --json":
		out = `{"cpu":{"usage_percent":12.2},"memory":{"used_percent":60.9},"disks":[{"mount":"/other","used_percent":95},{"mount":"/","used_percent":70}]}`
	case "agent --json":
		out = `{"assignments":[{"agent":"codex","source":"sprint","owner":"codex"},{"agent":"claude","source":"room","owner":"dhnt:agent/1"},{"agent":"claude-1","source":"room","owner":"dhnt:agent/1"},{"agent":"codex-2","source":"room","owner":"dhnt:agent/2"}]}`
	case "app list --json":
		out = `{"apps":[{"name":"files","path":"/files/","source":"builtin"},{"name":"club","path":"/club/","source":"registered"},{"name":"viewer","path":"/viewer/","source":"registered"}]}`
	case "apps orders --json":
		out = `[]`
	case "approve list --json":
		out = `{"approvals":[{"id":"req-1","created":"` + at + `","need":{"title":"Order a tube","recommend":"yes"}}]}`
	case "sprint agenda --json":
		out = `{"result":{"schema":"bashy-sprint-agenda-v1","needs":{"count":1,"severity":"amber","line":"Order a tube"}}}`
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

func TestPushUsesPairedHubDigestAndRetryAfter(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	var requests int
	var sleeps []time.Duration
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodPut || r.URL.Path != "/api/v1/content/today" || r.Header.Get("Authorization") != "Bearer paired-token" {
			t.Fatalf("request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		var in struct {
			ContentType string          `json:"content_type"`
			Body        json.RawMessage `json:"body"`
			Digest      string          `json:"digest"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Fatal(err)
		}
		var body []byte
		if in.ContentType == "application/json" {
			body = in.Body
		} else {
			var text string
			if err := json.Unmarshal(in.Body, &text); err != nil {
				t.Fatal(err)
			}
			body = []byte(text)
		}
		sum := sha256.Sum256(body)
		if in.Digest != hex.EncodeToString(sum[:]) || in.Digest != strings.ToLower(in.Digest) {
			t.Fatalf("digest %q does not match %q", in.Digest, body)
		}
		if requests == 1 {
			w.Header().Set("Retry-After", "2")
			http.Error(w, `{"error":"slow down","fix":"retry"}`, http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"changed":true}`)
	}))
	defer hub.Close()
	config := filepath.Join(home, ".config", "outpost")
	if err := os.MkdirAll(config, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "agent.json"), []byte(fmt.Sprintf(`{"cloudbox":{"portal_url":%q,"token":"paired-token"}}`, hub.URL)), 0o600); err != nil {
		t.Fatal(err)
	}
	oldClient, oldSleep := pushHTTPClient, pushSleep
	pushHTTPClient = hub.Client()
	pushSleep = func(d time.Duration) { sleeps = append(sleeps, d) }
	defer func() { pushHTTPClient, pushSleep = oldClient, oldSleep }()
	render := func(args ...string) ([]byte, error) {
		if strings.Join(args, " ") == "today --json" {
			return []byte(`{"schema":"dhnt.today/v1"}` + "\n"), nil
		}
		return nil, fmt.Errorf("unexpected call: %v", args)
	}
	var out bytes.Buffer
	if err := run([]string{"push"}, &out, render, time.Now()); err != nil {
		t.Fatal(err)
	}
	if requests != 2 || !reflect.DeepEqual(sleeps, []time.Duration{2 * time.Second}) || !strings.HasPrefix(out.String(), "pushed ") {
		t.Fatalf("requests=%d sleeps=%v out=%q", requests, sleeps, out.String())
	}
	out.Reset()
	if err := run([]string{"push"}, &out, render, time.Now()); err != nil {
		t.Fatal(err)
	}
	if requests != 2 || !strings.HasPrefix(out.String(), "unchanged ") {
		t.Fatalf("unchanged contacted hub: requests=%d out=%q", requests, out.String())
	}
	out.Reset()
	if err := run([]string{"push", "--heartbeat"}, &out, render, time.Now()); err != nil {
		t.Fatal(err)
	}
	if requests != 3 {
		t.Fatalf("heartbeat requests=%d", requests)
	}
}

// Sprint 863 N4a: a render that differs only in generated_at is not uploaded
// again; a real change is, and the wire digest still covers the exact body.
func TestPushSkipsTimestampOnlyChange(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	var requests int
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		var in struct {
			Body   json.RawMessage `json:"body"`
			Digest string          `json:"digest"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(in.Body)
		if in.Digest != hex.EncodeToString(sum[:]) {
			t.Fatalf("wire digest %q does not cover the body %s", in.Digest, in.Body)
		}
		fmt.Fprint(w, `{"changed":true}`)
	}))
	defer hub.Close()
	config := filepath.Join(home, ".config", "outpost")
	if err := os.MkdirAll(config, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "agent.json"), []byte(fmt.Sprintf(`{"cloudbox":{"portal_url":%q,"token":"paired-token"}}`, hub.URL)), 0o600); err != nil {
		t.Fatal(err)
	}
	oldClient := pushHTTPClient
	pushHTTPClient = hub.Client()
	defer func() { pushHTTPClient = oldClient }()
	page := `{"schema":"dhnt.today/v1","generated_at":"2026-12-13T10:00:00Z","items":[]}`
	render := func(args ...string) ([]byte, error) {
		if strings.Join(args, " ") == "today --json" {
			return []byte(page), nil
		}
		return nil, fmt.Errorf("unexpected call: %v", args)
	}
	push := func(args ...string) string {
		var out bytes.Buffer
		if err := run(append([]string{"push"}, args...), &out, render, time.Now()); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if out := push(); requests != 1 || !strings.HasPrefix(out, "pushed ") {
		t.Fatalf("first push: requests=%d out=%q", requests, out)
	}
	page = `{"schema":"dhnt.today/v1","generated_at":"2026-12-13T10:01:00Z","items":[]}`
	if out := push(); requests != 1 || !strings.HasPrefix(out, "unchanged ") {
		t.Fatalf("timestamp-only change uploaded: requests=%d out=%q", requests, out)
	}
	page = `{"schema":"dhnt.today/v1","generated_at":"2026-12-13T10:02:00Z","items":[{"id":"new"}]}`
	if out := push(); requests != 2 || !strings.HasPrefix(out, "pushed ") {
		t.Fatalf("real change not uploaded: requests=%d out=%q", requests, out)
	}
	if out := push("--heartbeat"); requests != 3 || !strings.HasPrefix(out, "pushed ") {
		t.Fatalf("heartbeat not forced: requests=%d out=%q", requests, out)
	}
}

// Sprint 863 N1: the sprint status row carries no check-time stamp, so two
// idle renders compare equal and the push stays "unchanged".
func TestSprintStatusRowHasNoCheckTime(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	var out bytes.Buffer
	if err := run([]string{"--json"}, &out, fake, time.Now()); err != nil {
		t.Fatal(err)
	}
	var doc document
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, section := range doc.Sections {
		for _, row := range section.Items {
			if row.ID == "sprint:status" {
				found = true
				if row.Time != "" {
					t.Fatalf("sprint:status carries the check time %q", row.Time)
				}
			}
		}
	}
	if !found {
		t.Fatal("sprint:status row missing")
	}
}

// A token issued before content:write existed is refused with the hub's
// insufficient_scope body; the error names that cause and the owner's fix
// (dev box, 2026-12-09), not a check that reports everything ok.
func TestPushInsufficientScopeNamesRefresh(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"code":"insufficient_scope","error":"insufficient scope","granted_scopes":["host"],"required_scope":"content:write"}`)
	}))
	defer hub.Close()
	config := filepath.Join(home, ".config", "outpost")
	if err := os.MkdirAll(config, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "agent.json"), []byte(fmt.Sprintf(`{"cloudbox":{"portal_url":%q,"token":"paired-token"}}`, hub.URL)), 0o600); err != nil {
		t.Fatal(err)
	}
	oldClient := pushHTTPClient
	pushHTTPClient = hub.Client()
	defer func() { pushHTTPClient = oldClient }()
	render := func(args ...string) ([]byte, error) { return []byte(`{"schema":"dhnt.today/v1"}`), nil }
	var out bytes.Buffer
	err := run([]string{"push"}, &out, render, time.Now())
	if err == nil || !strings.Contains(err.Error(), "content:write") || !strings.Contains(err.Error(), "pair-once host token") || strings.Contains(err.Error(), "outpost check") || strings.Contains(err.Error(), "Refresh scopes") {
		t.Fatalf("insufficient scope error = %v", err)
	}
}

func TestPushHTMLAndMissingPairingNameFix(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	render := func(args ...string) ([]byte, error) { return []byte("<main>Today</main>"), nil }
	var out bytes.Buffer
	if err := run([]string{"push", "--html"}, &out, render, time.Now()); err == nil || !strings.Contains(err.Error(), "bashy outpost check") {
		t.Fatalf("missing pairing error = %v", err)
	}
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

func TestBriefCache(t *testing.T) {
	t.Setenv("USER", "alice")
	t.Setenv("BASHY_PRINCIPAL", "alice")
	t.Setenv("BASHY_AGENT", "owner")
	var doc document
	raw, err := os.ReadFile("today.json")
	if err != nil || json.Unmarshal(raw, &doc) != nil {
		t.Fatal("missing fixture")
	}
	doc.Sections[2].Items = append(doc.Sections[2].Items, item{ID: "sprint:status", Title: "Sprints", Summary: "1 on the clock."})
	dir := filepath.Join(t.TempDir(), "cache")
	path := filepath.Join(dir, "brief.json")
	for _, tc := range []struct{ key, value string }{
		{"BASHY_GATEWAY_CAP", "pure"},
		{"BASHY_APP_BOUNDARY", "today"},
		{"BASHY_GATEWAY_CALLER", "peer:alice"},
		{"BASHY_HOSTED", "1"},
		{"BASHY_PRINCIPAL", "mallory"},
		{"BASHY_PRINCIPAL", "dhnt:agent/worker"},
		{"BASHY_AGENT", "worker"},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			saveBrief(dir, doc)
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Error("restricted save")
				os.Remove(path)
			}
		})
	}
	saveBrief(dir, doc)
	data, err := os.ReadFile(path)
	text := string(data)
	if err != nil || strings.Count(text, "Needs you") != 1 || !strings.Contains(text, "Needs you: 1") || strings.Contains(text, "AMBER") || !strings.Contains(text, "1 on the clock") || !strings.Contains(text, "2 new orders") {
		t.Errorf("saved %s %v", text, err)
	}
	if runtime.GOOS != "windows" {
		for _, target := range []string{path, dir} {
			if err := os.Chmod(target, 0755); err != nil {
				t.Fatal(err)
			}
			saveBrief(dir, document{Stats: "replacement"})
			if data, err := os.ReadFile(path); err != nil || string(data) != text {
				t.Errorf("overwrote in open cache %s", target)
			}
			if err := os.Chmod(target, 0700); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestContract(t *testing.T) {
	t.Setenv("BASHY_PRINCIPAL", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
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
	saved, err := os.ReadFile(filepath.Join(home, ".bashy", "apps", "today", "cache", "brief.json"))
	var lines []string
	if err != nil || json.Unmarshal(saved, &lines) != nil || len(lines) > 7 || !strings.Contains(strings.Join(lines, " "), "Needs you") {
		t.Fatalf("saved brief %s: %v", saved, err)
	}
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
	if !strings.HasPrefix(out.String(), "2 agents live · 1 sprint running · 1 todo open · 3 of 4 machines online · cpu 12% · mem 61% · disk 70%\n") ||
		!strings.HasSuffix(out.String(), doc.CaughtUp+"\nAll apps · dhnt.io · tessaro.sh · niwota.info\n") ||
		!strings.Contains(out.String(), `Say "plan with me" to go through them.`) ||
		strings.Contains(out.String(), "bashy approve deny req-1") {
		t.Fatalf("missing box or closing line: %s", &out)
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
	// Only state remains: the sprint board's counts and each app's Today
	// rows (the app's current counts, not news), so a dashboard keeps them
	// after seen.
	var kept []string
	for _, section := range doc.Sections {
		for _, row := range section.Items {
			kept = append(kept, row.ID)
		}
	}
	if !doc.LastSeen.Equal(now) || strings.Join(kept, ",") != "needs_you:summary,sprint:status,app:club:events" {
		t.Fatalf("mark did not filter older items: %v %+v", kept, doc)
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
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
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
		case "apps orders --json --group crew":
			out = `[]`
		case "todo --app tasks-crew list --json":
			out = `{"result":{"items":[{"id":"crew-task","created":"` + at + `","title":"Private task detail","state":"blocked"}]}}`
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
	want := []string{"approve:group-approval", "room:crew-room", "todo:new", "app:host/shared-app"}
	if len(doc.Sections) != len(want) || doc.Limited {
		t.Fatalf("team result = %s", &buf)
	}
	for i, section := range doc.Sections {
		if len(section.Items) != 1 || section.Items[0].ID != want[i] {
			t.Fatalf("section %d = %+v, want %s", i, section, want[i])
		}
	}
	task := doc.Sections[2].Items[0]
	if task.Title != "1 new todo" || task.Summary != "1 blocked." || task.Next != "bashy todo --app tasks-crew list" {
		t.Fatalf("team task summary = %+v", task)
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
	if !strings.Contains(buf.String(), "crew: 1 new post") {
		t.Fatalf("personal seen advanced the team mark: %s", &buf)
	}
}

func TestTodayAnswer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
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
	if err == nil || !strings.Contains(err.Error(), "not on the current page") || !strings.Contains(err.Error(), "bashy brief") || len(applied) != 0 {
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
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_TODAY_READ_BUDGET", "")
	refreshes := 0
	spawn := spawnRefresh
	claim := ""
	spawnRefresh = func(_, c string) (int, error) { refreshes, claim = refreshes+1, c; return os.Getpid(), nil }
	defer func() { spawnRefresh = spawn }()
	slow := func(args ...string) ([]byte, error) {
		switch strings.Join(args, " ") {
		case "inbox --json", "resource system --json":
			time.Sleep(4 * time.Second)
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
		took := time.Since(started)
		t.Logf("today answered in %s", took)
		if took > 3*time.Second {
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
	// People's chat read waits for the inbox intake pass, so a slow inbox
	// may hold it past the budget too: both are then served as updating.
	late := map[string]bool{}
	for _, u := range first.Updating {
		late[u] = true
	}
	if !late["resource system --json"] || first.Stats != "2 agents live · 1 sprint running · 1 todo open · 3 of 4 machines online" {
		t.Fatalf("cold stats: %q, updating %v", first.Stats, first.Updating)
	}
	if !late["inbox --json"] || first.Limited || has(first, "1 new inbox message") || refreshes != 1 {
		t.Fatalf("first look = %+v (refreshes %d)", first, refreshes)
	}
	t.Setenv(refreshClaimEnv, claim)
	var out bytes.Buffer
	if err := run([]string{"refresh"}, &out, fake, now); err != nil || out.Len() != 0 {
		t.Fatalf("refresh: %v %q", err, out.String())
	}
	second := look(slow)
	if second.Stats != "2 agents live · 1 sprint running · 1 todo open · 3 of 4 machines online · cpu 12% · mem 61% · disk 70%" {
		t.Fatalf("cached stats: %q", second.Stats)
	}
	if len(second.Updating) == 0 || !has(second, "1 new inbox message") {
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
	if third.Limited || len(third.Updating) == 0 || !has(third, "1 new inbox message") {
		t.Fatalf("failed read with a cache = %+v", third)
	}
}

// A refresh is claimed before its process starts, so late reads that come
// together, or while one is still building, start no second one.
func TestLateReadsStartOneRefresh(t *testing.T) {
	dir := t.TempDir()
	var mu sync.Mutex
	var claims []string
	spawn := spawnRefresh
	spawnRefresh = func(_, claim string) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		claims = append(claims, claim)
		return os.Getpid(), nil
	}
	defer func() { spawnRefresh = spawn }()
	together := func() {
		var wg sync.WaitGroup
		for range 32 {
			wg.Go(func() { startRefresh(dir, "") })
		}
		wg.Wait()
	}
	age := func(d time.Duration) {
		t.Helper()
		at := time.Now().Add(-d)
		if err := os.Chtimes(refreshPath(dir, lastRefresh(dir)), at, at); err != nil {
			t.Fatal(err)
		}
	}
	want := func(n int, when string) {
		t.Helper()
		if len(claims) != n {
			t.Fatalf("%s: %d refreshes started, want %d", when, len(claims), n)
		}
	}
	together()
	want(1, "32 late reads together")
	// Slow to build under load, but its process lives: not taken over.
	age(refreshQuiet + time.Minute)
	together()
	want(1, "a slow live refresh")
	// Its pid may belong to another, unrelated program by now (common right
	// after a restart): a live owner is trusted only up to refreshMax.
	age(refreshMax + time.Minute)
	together()
	want(2, "a claim past its limit, held by an unrelated live pid")
	// The process is gone: the next late read takes over at once, not after
	// a lease plays out on an owner that already left.
	if err := os.WriteFile(refreshPath(dir, lastRefresh(dir)), []byte(deadPID(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	together()
	want(3, "a dead refresh")
	// The replaced refreshes give up when they get to run; the last one runs.
	for _, claim := range claims[:2] {
		if _, ok := adoptRefresh(dir, claim); ok {
			t.Fatalf("replaced refresh %s still ran", claim)
		}
	}
	release, ok := adoptRefresh(dir, claims[2])
	if !ok {
		t.Fatal("the claimed refresh did not run")
	}
	together()
	want(3, "a running refresh")
	release()
	if _, ok := adoptRefresh(dir, claims[2]); ok {
		t.Fatal("a finished claim ran again")
	}
	together()
	want(4, "after the refresh ended")
	// One that cannot start does not hold the claim.
	release, _ = adoptRefresh(dir, claims[3])
	release()
	spawnRefresh = func(string, string) (int, error) { return 0, fmt.Errorf("no bashy") }
	startRefresh(dir, "")
	if release, ok = claimRefresh(dir); !ok {
		t.Fatal("a refresh that did not start holds the claim")
	}
	release()
}

// A running refresh keeps its claim fresh, so its age never counts against it.
func TestRunningRefreshKeepsItsClaim(t *testing.T) {
	beat := refreshBeat
	refreshBeat = 5 * time.Millisecond
	defer func() { refreshBeat = beat }()
	dir := t.TempDir()
	release, ok := claimRefresh(dir)
	if !ok {
		t.Fatal("no claim")
	}
	defer release()
	path := refreshPath(dir, lastRefresh(dir))
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) < time.Minute {
			return
		}
		if time.Now().After(end) {
			t.Fatal("the claim of a running refresh was not renewed")
		}
	}
}

func deadPID(t *testing.T) string {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(cmd.Process.Pid)
}

// A stolen claim (see refreshHeld) can leave two processes refreshing the
// same key at once; each must write to its own temp name, named for its own
// pid, not the bare key, so one can never share or clobber the other's
// half-written file before either publishes by its own atomic rename.
func TestFastReadsOwnTempNamePerProcess(t *testing.T) {
	dir := t.TempDir()
	reads := &fastReads{
		run:      func(args ...string) ([]byte, error) { return []byte(`{"ok":true}`), nil },
		dir:      dir,
		deadline: time.Now().Add(time.Second),
		reads:    map[string]*pendingRead{},
	}
	data, err := reads.call("probe")
	if err != nil || string(data) != `{"ok":true}` {
		t.Fatalf("call = %q, %v", data, err)
	}
	key := readKey([]string{"probe"})
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != key+".json" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("files after a successful read = %v, want only %q.json", names, key)
	}
}

// A killed refresh leaves its own uniquely named tmp file (see
// TestFastReadsOwnTempNamePerProcess) behind for good: nothing else will
// ever reuse or replace that exact name. newClaim sweeps one away once it
// is older than refreshMax, the same bound a live claim is trusted for.
func TestNewClaimSweepsStaleTmpFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, "abc123.999999.tmp")
	if err := os.WriteFile(stale, []byte("half-written"), 0o600); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(dir, "def456.999998.tmp")
	if err := os.WriteFile(fresh, []byte("still writing"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-(refreshMax + time.Minute))
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	if _, ok := newClaim(dir); !ok {
		t.Fatal("no claim")
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a stale tmp file past refreshMax was not swept")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("a fresh tmp file was swept too early")
	}
}

// Sprint 938, story 3d2d5050: today's Needs-you line states how many approvals
// wait on the owner and the newest one, ahead of the mixed total, from the
// agenda record the board's box draws; with none open it reads as before.
func TestTodayNeedsYouStatesApprovalsWaiting(t *testing.T) {
	needsOf := func(agenda string) []item {
		t.Helper()
		t.Setenv("BASHY_HOME", t.TempDir())
		runner := func(args ...string) ([]byte, error) {
			if strings.Join(args, " ") == "sprint agenda --json" {
				return []byte(agenda), nil
			}
			return fake(args...)
		}
		var out bytes.Buffer
		if err := run([]string{"--json"}, &out, runner, time.Date(2026, 12, 19, 13, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
		var doc document
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		for _, s := range doc.Sections {
			if s.ID == "needs_you" {
				return s.Items
			}
		}
		return nil
	}
	one := needsOf(`{"result":{"schema":"bashy-sprint-agenda-v1","needs":{"count":226,"severity":"red","line":"Sprint #385 is overdue and 225 more","approvals":1,"newest_approval":{"id":"a317c30c2e5b9f80cf489b8418ae787e","title":"Authorize the handoff?"}}}}`)
	if len(one) != 1 || one[0].Title != "1 approval waits: Authorize the handoff?" ||
		one[0].Next != "bashy approve show a317c30c2e5b9f80cf489b8418ae787e" ||
		one[0].Summary != `Needs you: 226, RED. Sprint #385 is overdue and 225 more. Say "plan with me" to go through them.` {
		t.Fatalf("one approval open: needs you = %+v", one)
	}
	none := needsOf(`{"result":{"schema":"bashy-sprint-agenda-v1","needs":{"count":225,"severity":"red","line":"Sprint #385 is overdue and 224 more","approvals":0}}}`)
	if len(none) != 1 || none[0].Title != "Needs you: 225, RED" || none[0].Next != "bashy planning agenda" ||
		none[0].Summary != `Sprint #385 is overdue and 224 more. Say "plan with me" to go through them.` {
		t.Fatalf("no approval open: needs you = %+v", none)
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
		case "sprint agenda --json":
			return []byte(`{"result":{"schema":"bashy-sprint-agenda-v1","needs":{"count":4,"severity":"red","line":"One and 3 more","items":[{"id":"a"},{"id":"b"},{"id":"c"},{"id":"d"}]}}}`), nil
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
	if len(needs) != 1 || needs[0].Title != "Needs you: 4, RED" || needs[0].Next != "bashy planning agenda" || needs[0].Summary != `One and 3 more. Say "plan with me" to go through them.` || len(needs[0].Answers) != 0 {
		t.Fatalf("needs you = %+v", needs)
	}
	if details := (&composer{run: many, since: time.Unix(0, 0)}).approvals(""); len(details) != 4 {
		t.Fatalf("approval detail lost its items: %+v", details)
	}
	work := byID["work"]
	if len(work) != 3 || work[0].Title != "3 new inbox messages" || work[0].Summary != "From manager (2), worker (1)." || work[0].Next != "bashy inbox" ||
		work[1].Next != "bashy todo list" || work[2].Summary != "1 on the clock, 0 overdue, 2 idle." || work[2].Next != "bashy sprint board" {
		t.Fatalf("work = %+v", work)
	}
}

// Cross-owner approvals (Sprint 816, story 73b94785a23d): a request A
// addresses to B with --ref owner:<B> rides chat to B's Needs you, B answers
// once with today answer, and the answer rides chat back so A's own queue is
// settled through approve — then it leaves both pages. Fakes only: the chat
// bus below is shared in-memory state, never a network or a hub.
func TestCrossOwnerApprovalRoute(t *testing.T) {
	for _, decision := range []string{"allow", "deny"} {
		t.Run(decision, func(t *testing.T) {
			var texts []string
			var applied [][]string
			pending := true
			now, _ := time.Parse(time.RFC3339, "2026-12-08T16:00:00Z")
			mkFake := func(profile string) func(...string) ([]byte, error) {
				return func(args ...string) ([]byte, error) {
					key := strings.Join(args, " ")
					switch {
					case key == "profile show --json":
						return []byte(`{"profile":{"id":"` + profile + `"}}`), nil
					case key == "approve list --json":
						if profile == "p-owner-a" && pending {
							return []byte(`{"approvals":[{"id":"req-x","created":"` + at + `","need":{"title":"Share the ladder","recommend":"yes","refs":["owner:p-owner-b"]}}]}`), nil
						}
						return []byte(`{"approvals":[]}`), nil
					case key == "sprint agenda --json":
						if pending && (profile == "p-owner-a" || !strings.Contains(strings.Join(texts, "\n"), "[[bashy-approval-answer]]")) {
							return []byte(`{"result":{"schema":"bashy-sprint-agenda-v1","needs":{"count":1,"severity":"amber","line":"Share the ladder"}}}`), nil
						}
						return []byte(`{"result":{"schema":"bashy-sprint-agenda-v1","needs":{"count":0,"severity":"none","line":""}}}`), nil
					case key == "chat read --json":
						var events []string
						for _, text := range texts {
							raw, _ := json.Marshal(text)
							events = append(events, `{"ts":"`+at+`","text":`+string(raw)+`}`)
						}
						return []byte(`[{"id":"dm-ab","contact":"Peer","events":[` + strings.Join(events, ",") + `]}]`), nil
					case len(args) == 4 && args[0] == "chat" && args[1] == "send":
						texts = append(texts, args[3])
						return []byte("sent"), nil
					case len(args) == 3 && args[0] == "approve" && (args[1] == "allow" || args[1] == "deny"):
						applied = append(applied, append([]string{}, args...))
						pending = false
						return []byte("Approval recorded"), nil
					}
					return fake(args...)
				}
			}
			homeA, homeB := t.TempDir(), t.TempDir()
			look := func(home, profile string) document {
				t.Helper()
				t.Setenv("HOME", home)
				t.Setenv("USERPROFILE", home)
				t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
				t.Setenv("BASHY_AGENT", "owner")
				var out bytes.Buffer
				if err := run([]string{"--json"}, &out, mkFake(profile), now); err != nil {
					t.Fatal(err)
				}
				var doc document
				if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
					t.Fatal(err)
				}
				return doc
			}
			has := func(doc document, id string) bool {
				for _, s := range doc.Sections {
					for _, it := range s.Items {
						if it.ID == id {
							return true
						}
					}
				}
				return false
			}
			answer := func(home, profile, id, dec string) error {
				t.Helper()
				t.Setenv("HOME", home)
				t.Setenv("USERPROFILE", home)
				t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
				t.Setenv("BASHY_AGENT", "owner")
				var out bytes.Buffer
				return run([]string{"answer", id, dec, "--json"}, &out, mkFake(profile), now)
			}

			aDoc := look(homeA, "p-owner-a")
			if !has(aDoc, "needs_you:summary") || has(aDoc, "approve:req-x") {
				t.Fatalf("requester page lost its approval: %+v", aDoc.Sections)
			}
			joined := strings.Join(texts, "\n")
			if !strings.Contains(joined, "[[bashy-approval-request]]") || !strings.Contains(joined, `"to":"p-owner-b"`) {
				t.Fatalf("request was not routed to B over chat: %q", joined)
			}
			// Only the addressee may answer: A's own attempt is refused.
			if err := answer(homeA, "p-owner-a", "req-x", decision); err == nil ||
				!strings.Contains(err.Error(), "addressed to p-owner-b") || !strings.Contains(err.Error(), "bashy brief") || len(applied) != 0 {
				t.Fatalf("requester answering for the addressee: err=%v applied=%v", err, applied)
			}
			bDoc := look(homeB, "p-owner-b")
			if !has(bDoc, "needs_you:summary") || has(bDoc, "xapprove:req-x") {
				t.Fatalf("addressee Needs you is missing the request: %+v", bDoc.Sections)
			}
			if strings.Contains(fmt.Sprint(bDoc.Sections), "[[bashy-approval-request]]") && has(bDoc, "people:summary") {
				t.Fatalf("approval wire leaked into People")
			}
			if err := answer(homeB, "p-owner-b", "req-x", decision); err != nil {
				t.Fatalf("addressee answer: %v", err)
			}
			// Once only: a second answer is refused and names the fix.
			if err := answer(homeB, "p-owner-b", "req-x", decision); err == nil ||
				!strings.Contains(err.Error(), "bashy brief") {
				t.Fatalf("second answer was not refused: %v", err)
			}
			if bAfter := look(homeB, "p-owner-b"); has(bAfter, "needs_you:summary") {
				t.Fatalf("answered request stayed on B's page: %+v", bAfter.Sections)
			}
			aAfter := look(homeA, "p-owner-a")
			if has(aAfter, "needs_you:summary") {
				t.Fatalf("answered request stayed on A's page: %+v", aAfter.Sections)
			}
			if len(applied) != 1 || strings.Join(applied[0], " ") != "approve "+decision+" req-x" {
				t.Fatalf("A's queue was not settled through approve: %v", applied)
			}
		})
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
	if got := out.String(); !strings.Contains(got, "[Needs you][People][Work][Following][Apps]") || !strings.Contains(got, "Needs you: 1, AMBER") {
		t.Fatalf("page = %s", got)
	}
	if err := run([]string{"--html", "--json"}, &out, fake, now); err == nil {
		t.Fatal("--html with --json must be refused")
	}
}

func TestConversationBriefCountsAndAttribution(t *testing.T) {
	since, _ := time.Parse(time.RFC3339, "2026-12-08T10:00:00Z")
	c := composer{since: since}
	var events []record
	if err := json.Unmarshal([]byte(`[
 {"ts":"2026-12-08T09:00:00Z","text":"old"},
 {"ts":"2026-12-08T10:40:00Z","text":"I will be late"},
 {"ts":"2026-12-08T10:41:00Z","text":"[Agent on behalf of Alex] Saturday is free"},
 {"ts":"bad","text":"invalid time"}]`), &events); err != nil {
		t.Fatal(err)
	}
	got := c.conversation("chat", "family", "Family", "bashy chat read", events)
	if len(got) != 1 || got[0].Title != "Family: 2 new posts" || !strings.Contains(got[0].Summary, "1 on-behalf reply") || got[0].Next != "bashy chat read" {
		t.Fatalf("brief: %+v", got)
	}
	if strings.Contains(got[0].Summary, "Saturday") || strings.Contains(got[0].Summary, "late") {
		t.Fatal("today leaked the full conversation into its summary")
	}
	c.since, _ = time.Parse(time.RFC3339, "2026-12-08T11:00:00Z")
	if got := c.conversation("chat", "family", "Family", "bashy chat read", events); len(got) != 0 {
		t.Fatalf("seen posts remain: %+v", got)
	}
}

func TestPeopleKeepsEachFullViewCommand(t *testing.T) {
	c := composer{run: fake, since: time.Unix(0, 0).UTC()}
	doc := c.compose(time.Now(), "fixture", "owner", "")
	for _, section := range doc.Sections {
		if section.ID != "people" {
			continue
		}
		if len(section.Items) != 2 {
			t.Fatalf("people=%+v", section)
		}
		if section.Items[0].Next != "bashy chat read" || section.Items[1].Next != "bashy meet brief family --as owner --all" {
			t.Fatalf("full views=%+v", section.Items)
		}
		return
	}
	t.Fatal("People section missing")
}

func TestShoppingCountsOnToday(t *testing.T) {
	now := time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC)
	c := composer{since: now, run: func(args ...string) ([]byte, error) {
		switch strings.Join(args, " ") {
		case "apps orders --json":
			return []byte(`[{"id":"secret-order-1"},{"id":"secret-order-2"}]`), nil
		case "apps wish match --json --since 2026-12-08T11:00:00Z":
			return []byte(`[{"wish":{"text":"private terms"}}]`), nil
		default:
			return fake(args...)
		}
	}}
	doc := c.compose(now, "owner", "owner", "")
	want := map[string]string{"orders:summary": "2 open orders|bashy apps orders", "wishes:summary": "1 new wish match|bashy apps wish match"}
	for _, section := range doc.Sections {
		for _, row := range section.Items {
			if expected, ok := want[row.ID]; ok {
				if row.Title+"|"+row.Next != expected || row.Summary != "" || len(row.Answers) != 0 {
					t.Fatalf("shopping row: %+v", row)
				}
				delete(want, row.ID)
			}
		}
	}
	if doc.Limited || len(want) != 0 {
		t.Fatalf("count rows missing: %v, %+v", want, doc)
	}
}

// Starter receipts in the person's store read as items, not orders.
func TestShoppingCountNamesStarterReceipts(t *testing.T) {
	now := time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC)
	c := composer{since: now, run: func(args ...string) ([]byte, error) {
		if strings.Join(args, " ") == "apps orders --json" {
			return []byte(`[{"id":"a","kind":"pickup"},{"id":"b","kind":"rsvp"}]`), nil
		}
		return fake(args...)
	}}
	for _, section := range c.compose(now, "owner", "owner", "").Sections {
		for _, row := range section.Items {
			if row.ID == "orders:summary" {
				if row.Title != "2 open items" {
					t.Fatalf("mixed receipts: %+v", row)
				}
				return
			}
		}
	}
	t.Fatal("orders row missing")
}

// Every registered app answers the Today contract for the person's facet;
// an app without it (404) adds nothing and is not an error.
func TestAppRowsOnToday(t *testing.T) {
	now := time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC)
	c := composer{since: now, run: fake}
	doc := c.compose(now, "owner", "owner", "")
	for _, section := range doc.Sections {
		for _, row := range section.Items {
			if row.ID == "app:club:events" {
				if section.ID != "apps" || row.Title != "2 upcoming events, 3 going" || row.Next != "bashy club organizer" || row.Summary != "club" {
					t.Fatalf("club row: %+v in %s", row, section.ID)
				}
				if doc.Limited {
					t.Fatalf("limited: %s", doc.LimitedReason)
				}
				return
			}
		}
	}
	t.Fatalf("club row missing: %+v", doc)
}

// Sprint 849: a sandbox run re-registered the person's real today push to a
// scratch binary; when it was deleted the push stopped silently and
// assistants read a stale today. today now says so.
func TestPushHealthNamesAStaleToday(t *testing.T) {
	home := t.TempDir()
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	if got := pushHealth(home, now); len(got) != 1 || !strings.Contains(got[0].Summary, "never reached the hub") || got[0].Next != "bashy today push" {
		t.Fatalf("no push yet = %+v", got)
	}
	state := filepath.Join(home, "apps", "today", "last_pushed_digest")
	if err := os.MkdirAll(filepath.Dir(state), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(state, []byte("d"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(state, now.Add(-5*time.Minute), now.Add(-5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := pushHealth(home, now); len(got) != 0 {
		t.Fatalf("fresh push flagged: %+v", got)
	}
	if err := os.Chtimes(state, now.Add(-150*time.Minute), now.Add(-150*time.Minute)); err != nil {
		t.Fatal(err)
	}
	got := pushHealth(home, now)
	if len(got) != 1 || !strings.Contains(got[0].Summary, "2h30m0s ago") || !strings.Contains(got[0].Summary, "bashy today install") {
		t.Fatalf("stale push = %+v", got)
	}
}

func TestInstallKeepsSandboxJobsOutOfTheRealSchedule(t *testing.T) {
	user := t.TempDir()
	t.Setenv("BASHY_SCHEDULE_STATE", "")
	sandbox := filepath.Join(t.TempDir(), "sandbox")
	if err := isolateSchedule(sandbox, user); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("BASHY_SCHEDULE_STATE"); got != filepath.Join(sandbox, "schedule.json") {
		t.Fatalf("sandbox install store = %q", got)
	}
	t.Setenv("BASHY_SCHEDULE_STATE", "")
	t.Setenv("BASHY_SELF", filepath.Join(os.TempDir(), "scratch", "bin", "bashy"))
	err := isolateSchedule(filepath.Join(user, ".bashy"), user)
	if err == nil || !strings.Contains(err.Error(), "temporary directory") || !strings.Contains(err.Error(), "installed bashy") {
		t.Fatalf("scratch binary into the real schedule = %v", err)
	}
	if os.Getenv("BASHY_SCHEDULE_STATE") != "" {
		t.Fatal("the default home must keep the person's own schedule store")
	}
	t.Setenv("BASHY_SELF", "/usr/local/bin/bashy") // an installed binary, outside any temp dir
	if err := isolateSchedule(filepath.Join(user, ".bashy"), user); err != nil {
		t.Fatalf("installed binary refused: %v", err)
	}
}

func setupScheduledPush(t *testing.T, aliveAge, lastAge *time.Duration) (home string, rendered *bool, requests *int, hubURL string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	t.Setenv("XDG_CONFIG_HOME", "")
	var reqs int
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqs++
		fmt.Fprint(w, `{"changed":true}`)
	}))
	t.Cleanup(hub.Close)
	config := filepath.Join(home, ".config", "outpost")
	if err := os.MkdirAll(config, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "agent.json"), []byte(fmt.Sprintf(`{"cloudbox":{"portal_url":%q,"token":"paired-token"}}`, hub.URL)), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if aliveAge != nil {
		p := filepath.Join(config, "requestwait.alive")
		if err := os.WriteFile(p, []byte("ok"), 0o600); err != nil {
			t.Fatal(err)
		}
		at := now.Add(-*aliveAge)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if lastAge != nil {
		p := filepath.Join(home, ".bashy", "apps", "today", "last_pushed_digest")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("previous-digest"), 0o600); err != nil {
			t.Fatal(err)
		}
		at := now.Add(-*lastAge)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	oldClient := pushHTTPClient
	pushHTTPClient = hub.Client()
	t.Cleanup(func() { pushHTTPClient = oldClient })
	r := false
	return home, &r, &reqs, hub.URL
}

func scheduledRender(rendered *bool) func(...string) ([]byte, error) {
	return func(args ...string) ([]byte, error) {
		*rendered = true
		if strings.Join(args, " ") == "today --json" {
			return []byte(`{"schema":"dhnt.today/v1","generated_at":"2026-12-13T10:00:00Z","items":[]}`), nil
		}
		return nil, fmt.Errorf("unexpected call: %v", args)
	}
}

func dur(v time.Duration) *time.Duration { return &v }

func TestScheduledPushSkipsWhenWaiterFresh(t *testing.T) {
	_, rendered, requests, _ := setupScheduledPush(t, dur(10*time.Second), dur(time.Minute))
	var out bytes.Buffer
	if err := run([]string{"push", "--scheduled"}, &out, scheduledRender(rendered), time.Now()); err != nil {
		t.Fatal(err)
	}
	if out.String() != "skipped: the request waiter keeps Brief current\n" || *rendered || *requests != 0 {
		t.Fatalf("skip: out=%q rendered=%v requests=%d", out.String(), *rendered, *requests)
	}
}

func TestScheduledPushNoSkipCases(t *testing.T) {
	for _, tc := range []struct {
		name        string
		alive, last *time.Duration
	}{
		{"alive stale", dur(2 * time.Minute), dur(time.Minute)},
		{"alive missing", nil, dur(time.Minute)},
		{"last push old", dur(10 * time.Second), dur(21 * time.Minute)},
		{"last push missing", dur(10 * time.Second), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, rendered, requests, _ := setupScheduledPush(t, tc.alive, tc.last)
			var out bytes.Buffer
			if err := run([]string{"push", "--scheduled"}, &out, scheduledRender(rendered), time.Now()); err != nil {
				t.Fatal(err)
			}
			if !*rendered || *requests != 1 || !strings.HasPrefix(out.String(), "pushed ") {
				t.Fatalf("no-skip: out=%q rendered=%v requests=%d", out.String(), *rendered, *requests)
			}
		})
	}
}

func TestPlainAndHeartbeatNeverSkip(t *testing.T) {
	for _, args := range [][]string{{"push"}, {"push", "--heartbeat"}} {
		_, rendered, requests, _ := setupScheduledPush(t, dur(10*time.Second), dur(time.Minute))
		var out bytes.Buffer
		if err := run(args, &out, scheduledRender(rendered), time.Now()); err != nil {
			t.Fatal(err)
		}
		if !*rendered || *requests != 1 || strings.Contains(out.String(), "skipped") {
			t.Fatalf("%v: out=%q rendered=%v requests=%d", args, out.String(), *rendered, *requests)
		}
	}
}

func TestStableDigestIgnoresUpdatingOrder(t *testing.T) {
	a := stableTodayDigest([]byte(`{"schema":"dhnt.today/v1","generated_at":"2026-12-13T10:00:00Z","updating":["a","b"],"items":[]}`), false)
	b := stableTodayDigest([]byte(`{"schema":"dhnt.today/v1","generated_at":"2026-12-13T10:01:00Z","updating":["b","a"],"items":[]}`), false)
	if a != b {
		t.Fatalf("updating order changed stable digest: %s != %s", a, b)
	}
	c := stableTodayDigest([]byte(`{"schema":"dhnt.today/v1","updating":["b","a"],"items":[{"id":"x"}]}`), false)
	if a == c {
		t.Fatal("real change did not change stable digest")
	}
	// Wire digest stays exact-body SHA-256 (checked in push tests via hub).
}

func TestInstallRegistersScheduledPushOnce(t *testing.T) {
	type job struct{ ID, Name, Cmd string }
	var jobs []job
	next := 0
	calls := func(args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case joined == "schedule list --json":
			var b strings.Builder
			b.WriteString(`{"jobs":[`)
			for i, j := range jobs {
				if i > 0 {
					b.WriteString(",")
				}
				fmt.Fprintf(&b, `{"id":%q,"name":%q}`, j.ID, j.Name)
			}
			b.WriteString(`]}`)
			return []byte(b.String()), nil
		case strings.HasPrefix(joined, "schedule rm "):
			id := args[len(args)-1]
			kept := jobs[:0]
			for _, j := range jobs {
				if j.ID != id {
					kept = append(kept, j)
				}
			}
			jobs = kept
			return []byte("ok"), nil
		case strings.HasPrefix(joined, "schedule add "):
			next++
			// name is after --name
			name := ""
			for i, a := range args {
				if a == "--name" && i+1 < len(args) {
					name = args[i+1]
				}
			}
			jobs = append(jobs, job{ID: fmt.Sprint(next), Name: name, Cmd: joined})
			return []byte("ok"), nil
		}
		return nil, fmt.Errorf("unexpected %v", args)
	}
	if err := registerPushSchedule(calls); err != nil {
		t.Fatal(err)
	}
	if err := registerPushSchedule(calls); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, j := range jobs {
		if j.Name == "today-push" {
			count++
			if !strings.Contains(j.Cmd, "today push --scheduled") {
				t.Fatalf("today-push cmd = %q", j.Cmd)
			}
		}
	}
	if count != 1 || len(jobs) != 3 {
		t.Fatalf("jobs after repeated install = %+v", jobs)
	}
}

func TestInstallStartsSchedulerOnlyForTodaysOwnJobs(t *testing.T) {
	const own = `{"id":"1","name":"today-push","enabled":true},{"id":"2","name":"today-views","enabled":true}`
	const agent = `,{"id":"7","name":"night-agent","enabled":true}`
	for _, tc := range []struct {
		name, unit, before, after, want string
		on, undone                      bool
	}{
		{"new computer", `{"enabled":false,"ring":0}`, own, own, "", true, false},
		{"turned off by the person", `{"enabled":false,"ring":2}`, own, own, "", false, false},
		{"already on", `{"enabled":true,"ring":2}`, own + agent, own + agent, "", false, false},
		{"another job is waiting", `{"enabled":false,"ring":0}`, own + agent, own + agent, "also start night-agent", false, false},
		{"another job without a name", `{"enabled":false,"ring":0}`, own + `,{"id":"9","enabled":true}`, own, "also start 9.", false, false},
		{"another job that is off", `{"enabled":false,"ring":0}`, own + `,{"id":"7","name":"x","enabled":false}`, own, "", true, false},
		{"a job added in between", `{"enabled":false,"ring":0}`, own, own + agent, "also start night-agent", true, true},
		{"service unknown", `nothing`, own, own, "bashy service enable schedule", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			on, undone := false, false
			note := startScheduler(func(args ...string) ([]byte, error) {
				switch strings.Join(args, " ") {
				case "service show schedule --json":
					return []byte(tc.unit), nil
				case "service enable schedule":
					on = true
					return nil, nil
				case "service rm schedule":
					undone = true
					return nil, nil
				case "schedule list --json":
					if on {
						return []byte(`{"jobs":[` + tc.after + `]}`), nil
					}
					return []byte(`{"jobs":[` + tc.before + `]}`), nil
				}
				return nil, fmt.Errorf("unexpected %v", args)
			})
			if on != tc.on || undone != tc.undone || (tc.want == "") != (note == "") || !strings.Contains(note, tc.want) {
				t.Errorf("on %v, undone %v, note %q; want %v, %v, %q", on, undone, note, tc.on, tc.undone, tc.want)
			}
		})
	}
}

// Not connected: no render, no request, no error. A push by hand still says so.
func TestScheduledPushWithoutHubIsQuiet(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	none := func(args ...string) ([]byte, error) { return nil, fmt.Errorf("unexpected call: %v", args) }
	for _, flag := range []string{"--scheduled", "--heartbeat"} {
		var out bytes.Buffer
		if err := run([]string{"push", flag}, &out, none, time.Now()); err != nil || out.String() != "skipped: this computer is not connected to a hub\n" {
			t.Errorf("%s: %q, %v", flag, out.String(), err)
		}
	}
	if err := run([]string{"push"}, io.Discard, none, time.Now()); err == nil {
		t.Error("a push by hand without a hub reported success")
	}
}

func TestScheduledPushOfRemovedTodayTakesItsJobsAway(t *testing.T) {
	_, _, requests, _ := setupScheduledPush(t, nil, nil)
	var removed []string
	var out bytes.Buffer
	err := run([]string{"push", "--scheduled"}, &out, func(args ...string) ([]byte, error) {
		switch joined := strings.Join(args, " "); {
		case joined == "app show today --json":
			return nil, errors.New(`bashy app: fleet: no app "today"`)
		case joined == "schedule list --json":
			return []byte(`{"jobs":[{"id":"1","name":"today-push"},{"id":"7","name":"night-agent"},{"id":"3","name":"today-heartbeat"}]}`), nil
		case strings.HasPrefix(joined, "schedule rm "):
			removed = append(removed, args[2])
			return nil, nil
		}
		return nil, fmt.Errorf("unexpected call: %v", args)
	}, time.Now())
	if err != nil || *requests != 0 || !slices.Equal(removed, []string{"1", "3"}) {
		t.Fatalf("%v, %d requests, removed %v: %s", err, *requests, removed, &out)
	}
}

func TestLinksFollowActiveView(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_PRINCIPAL", "alice")
	dir := filepath.Join(home, "src", "local", "today")
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	base, approved := strings.Repeat("a", 40), strings.Repeat("b", 40)
	for _, active := range []string{base, approved, base} {
		calls := func(args ...string) ([]byte, error) {
			switch strings.Join(args, " ") {
			case "shape status today --user alice --json":
				return []byte(fmt.Sprintf(`{"active":%q,"candidates":[{"rev":%q}]}`, active, approved)), nil
			case "git -C " + dir + " cat-file -p " + approved + ":cmd/server/view.json":
				return []byte(`{"links":[{"label":"Reading","url":"https://example.invalid/"},{"label":"unsafe","url":"javascript:alert(1)"},{"label":"bad\nlabel","url":"https://example.invalid/"}]}`), nil
			case "git -C " + dir + " cat-file -p " + base + ":cmd/server/view.json":
				return []byte(`{}`), nil
			}
			return fake(args...)
		}
		var out bytes.Buffer
		if err := run([]string{"--json"}, &out, calls, time.Now()); err != nil {
			t.Fatal(err)
		}
		var got document
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if active == approved {
			if !reflect.DeepEqual(got.Links, []footerLink{{"Reading", "https://example.invalid/"}}) {
				t.Fatalf("approved links = %+v", got.Links)
			}
		} else if len(got.Links) != 4 || got.Links[0].Label != "All apps" {
			t.Fatalf("base links = %+v", got.Links)
		}
	}
}

func TestSupervisorReport(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "shape")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	row := `{"time":"` + at + `","event":"verdict","source":"supervise","ref":"sprint:fake","result":"report","detail":"Delivered fixture in 3m, estimate 5m"}`
	if err := os.WriteFile(filepath.Join(dir, "auto-decisions.jsonl"), []byte(row+"\n"+row+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c := composer{home: home, run: fake}
	now, _ := time.Parse(time.RFC3339, at)
	count := func() int {
		doc := c.compose(now, "owner", "owner", "")
		b, _ := json.Marshal(doc)
		return bytes.Count(b, []byte("Delivered fixture"))
	}
	if got := count(); got != 1 {
		t.Fatalf("got %d reports", got)
	}
	c.since = now
	if got := count(); got != 0 {
		t.Fatal("replayed seen report")
	}
}

// Submission summaries can be mirrored to the hub. Even error paths must
// leave destinations, private material and the local source path off Today.
func TestSubmissionRows(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "workflows", "submissions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	calls := 0
	c := composer{home: home, run: func(args ...string) ([]byte, error) {
		if strings.Join(args, " ") != "workflow submit status --json" {
			return fake(args...)
		}
		calls++
		return []byte(`[
			{"status":"draft","deadline":"2027-03-09","target":"fixture-secret"},
			{"status":"awaiting","deadline":"2027-01-01"},
			{"status":"stale","deadline":"fixture-secret"},
			{"status":"handoff","url":"fixture-secret"},
			{"status":"uncertain"},
			{"status":"submitted","deadline":"2026-01-01"},
			{"status":"done","deadline":"2026-01-01"}
		]`), nil
	}}
	if rows := c.submissions(); len(rows) != 0 || calls != 0 {
		t.Fatal("queried empty store")
	}
	if err := os.WriteFile(filepath.Join(dir, "record.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	doc := c.compose(time.Now(), "owner", "owner", "")
	want := map[string]string{"due": "2 submissions due", "draft": "1 draft", "awaiting": "1 submission awaiting approval", "handoff": "1 handoff awaiting confirmation", "uncertain": "1 submission to reconcile", "submitted": "1 submission awaiting reply", "stale": "1 stale draft"}
	for _, sec := range doc.Sections {
		for _, row := range sec.Items {
			if row.Source != "workflow" {
				continue
			}
			key := strings.TrimPrefix(row.ID, "submissions:")
			if sec.ID != "work" || row.Title != want[key] || row.Next != "bashy workflow submit status --json" || (key == "due" && row.Summary != "Earliest deadline: 2027-01-01.") {
				t.Fatalf("unexpected row: %+v", row)
			}
			delete(want, key)
		}
	}
	raw, _ := json.Marshal(doc)
	if calls != 1 || len(want) > 0 || bytes.Contains(raw, []byte("fixture-secret")) {
		t.Fatalf("missing %v or leaked data: %s", want, raw)
	}
	c.run = func(...string) ([]byte, error) { return nil, fmt.Errorf("fixture-secret") }
	if rows := c.submissions(); len(rows) != 0 || len(c.errs) == 0 || strings.Contains(strings.Join(c.errs, " "), "fixture-secret") {
		t.Fatalf("status failure: %v %v", rows, c.errs)
	}
}

// The counts name live sessions once and leave out what cannot be read.
func TestWorkCounts(t *testing.T) {
	if got := strings.Join(workCounts(fake), "|"); got != "2 agents live|1 sprint running" {
		t.Fatalf("counts = %q", got)
	}
	answers := func(agents, sprints string) func(...string) ([]byte, error) {
		return func(args ...string) ([]byte, error) {
			out := sprints
			if args[0] == "agent" {
				out = agents
			}
			if out == "" {
				return nil, fmt.Errorf("unavailable")
			}
			return []byte(out), nil
		}
	}
	for _, tc := range []struct{ name, agents, sprints, want string }{
		{"both fail", "", "", ""},
		{"agents fail", "", `{"result":{"on_clock":null,"overdue":[{"id":7}],"unowned_delivery":[{"id":7},{"id":8}]}}`, "2 sprints running"},
		{"sprints fail", `{"assignments":[]}`, "", "0 agents live"},
		{"unknown shapes", `{"error":"x"}`, `{"result":{"idle":[]}}`, ""},
		{"not JSON", "oops", "oops", ""},
	} {
		if got := strings.Join(workCounts(answers(tc.agents, tc.sprints)), "|"); got != tc.want {
			t.Errorf("%s: counts = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func ownRecoveryFixture(t *testing.T, path string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		return
	}
	current, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("icacls.exe", path, "/setowner", current.Username, "/T", "/C").CombinedOutput()
	if err != nil {
		t.Fatalf("set fixture owner: %v: %s", err, out)
	}
}

func TestRecoverLegacyTodayCopiesOnlyAndReportsConflicts(t *testing.T) {
	root := t.TempDir()
	old, current := filepath.Join(root, "old"), filepath.Join(root, "current")
	older := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newer := older.Add(time.Hour)
	write := func(base, name, value string, at time.Time) {
		t.Helper()
		path := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write(old, "legacy-newer", "older folder newer data", newer)
	write(current, "legacy-newer", "existing native", older)
	write(old, "native-newer", "existing old", older)
	write(current, "native-newer", "newer native", newer)
	write(old, "groups/team/seen", "only legacy", older)
	ownRecoveryFixture(t, old)
	notices, err := recoverLegacyToday(old, current)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		filepath.Join(current, "legacy-newer"):     "existing native",
		filepath.Join(old, "legacy-newer"):         "older folder newer data",
		filepath.Join(current, "native-newer"):     "newer native",
		filepath.Join(old, "native-newer"):         "existing old",
		filepath.Join(current, "groups/team/seen"): "only legacy",
	} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want {
			t.Errorf("%s: %q, %v; want %q", path, data, err, want)
		}
	}
	if len(notices) != 2 {
		t.Fatalf("notices = %v", notices)
	}
	for _, n := range notices {
		if !strings.Contains(n, old) || !strings.Contains(n, current) || !strings.Contains(n, "newer") {
			t.Errorf("incomplete notice %q", n)
		}
	}
	again, err := recoverLegacyToday(old, current)
	if err != nil || !reflect.DeepEqual(again, notices) {
		t.Fatalf("repeat notices = %v, %v", again, err)
	}
}

// makeLegacyTestDirectory tracks only directories created by this test.
// Cleanup uses Remove, so an unexpected non-empty directory is left alone.
func makeLegacyTestDirectory(t *testing.T, legacyRoot, old string) {
	t.Helper()
	if os.Getenv("BASHY_TEST_LEGACY_ROOT") != "1" {
		t.Skip("set BASHY_TEST_LEGACY_ROOT=1 to create a private C:\\c fixture")
	}
	if _, err := os.Lstat(legacyRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy profile is not new: %v", err)
	}
	var missing []string
	for p := old; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err == nil {
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				t.Fatalf("unsafe fixture parent %s", p)
			}
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		missing = append(missing, p)
		if filepath.Dir(p) == p {
			t.Fatal("no fixture parent")
		}
	}
	var created []string
	t.Cleanup(func() {
		for i := len(created) - 1; i >= 0; i-- {
			if err := os.Remove(created[i]); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Errorf("remove empty fixture directory %s: %v", created[i], err)
			}
		}
	})
	for i := len(missing) - 1; i >= 0; i-- {
		if err := os.Mkdir(missing[i], 0700); err != nil {
			t.Fatal(err)
		}
		created = append(created, missing[i])
	}
}

func writeLegacyTestFile(t *testing.T, name, data string) {
	t.Helper()
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Errorf("remove fixture file %s: %v", name, err)
		}
	})
	if _, err := f.WriteString(data); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsRecoveryConflictsAppearInToday(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows drive spelling")
	}
	profile := filepath.Join(t.TempDir(), "profile with spaces")
	volume := filepath.VolumeName(profile)
	legacyProfile := filepath.Join(volume+`\`, strings.ToLower(volume[:1]), strings.TrimLeft(profile[len(volume):], `\/`))
	old := filepath.Join(legacyProfile, ".bashy", "apps", "today")
	current := filepath.Join(profile, ".bashy", "apps", "today")
	makeLegacyTestDirectory(t, legacyProfile, old)
	if err := os.MkdirAll(current, 0700); err != nil {
		t.Fatal(err)
	}
	oldFile, newFile := filepath.Join(old, "choice"), filepath.Join(current, "choice")
	writeLegacyTestFile(t, oldFile, "old folder")
	if err := os.WriteFile(newFile, []byte("native folder"), 0600); err != nil {
		t.Fatal(err)
	}
	ownRecoveryFixture(t, old)
	at := time.Now().Add(-time.Hour)
	if err := os.Chtimes(newFile, at, at); err != nil {
		t.Fatal(err)
	}
	originalRecovery := recoveryCall
	t.Cleanup(func() { recoveryCall = originalRecovery })
	recoveryCall = func(_, _ string) ([]string, error) { return recoverLegacyToday(old, current) }
	t.Setenv("USERPROFILE", profile)
	t.Setenv("HOME", profile)
	t.Setenv("BASHY_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	var out bytes.Buffer
	if err := run([]string{"--json"}, &out, fake, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var doc document
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, section := range doc.Sections {
		for _, item := range section.Items {
			if strings.Contains(item.Summary, oldFile) && strings.Contains(item.Summary, newFile) && strings.Contains(item.Summary, oldFile+" is newer") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("no visible recovery notice: %s", out.String())
	}
	for path, want := range map[string]string{oldFile: "old folder", newFile: "native folder"} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want {
			t.Errorf("%s = %q, %v", path, data, err)
		}
	}
}

func TestRecoverySkipsInternalNames(t *testing.T) {
	root := t.TempDir()
	old, current := filepath.Join(root, "old"), filepath.Join(root, "current")
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{recoveryMarker: "not a marker", ".today-recovery-tmp": "temporary", "ordinary": "kept"} {
		if err := os.WriteFile(filepath.Join(old, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ownRecoveryFixture(t, old)
	if _, err := recoverLegacyToday(old, current); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(current, "ordinary")); err != nil || string(data) != "kept" {
		t.Fatalf("ordinary = %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(current, ".today-recovery-tmp")); !os.IsNotExist(err) {
		t.Fatalf("temporary copied: %v", err)
	}
}

func TestRecoveryNoticeClearsWhenCopiesMatch(t *testing.T) {
	root := t.TempDir()
	old, current := filepath.Join(root, "old"), filepath.Join(root, "current")
	for _, dir := range []string{old, current} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(old, "choice"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(current, "choice"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	ownRecoveryFixture(t, old)
	notices, err := recoverLegacyToday(old, current)
	if err != nil || len(notices) != 1 {
		t.Fatalf("initial = %v, %v", notices, err)
	}
	if err := os.WriteFile(filepath.Join(current, "choice"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	notices, err = recoverLegacyToday(old, current)
	if err != nil || len(notices) != 0 {
		t.Fatalf("resolved = %v, %v", notices, err)
	}
	if err := os.Remove(filepath.Join(old, "choice")); err != nil {
		t.Fatal(err)
	}
	notices, err = recoverLegacyToday(old, current)
	if err != nil || len(notices) != 0 {
		t.Fatalf("removed source = %v, %v", notices, err)
	}
}

func TestRecoveryHandlesConcurrentPublication(t *testing.T) {
	for _, tc := range []struct {
		name, competing string
		notices         int
	}{{"equal", "source", 0}, {"different", "other", 1}} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			old, current := filepath.Join(root, "old"), filepath.Join(root, "current")
			if err := os.Mkdir(old, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(old, "item"), []byte("source"), 0600); err != nil {
				t.Fatal(err)
			}
			ownRecoveryFixture(t, old)
			original := recoveryLink
			t.Cleanup(func() { recoveryLink = original })
			recoveryLink = func(root *os.Root, a, b string) error {
				if filepath.Base(b) == "item" {
					if err := root.WriteFile(b, []byte(tc.competing), 0600); err != nil {
						return err
					}
					return os.ErrExist
				}
				return original(root, a, b)
			}
			notices, err := recoverLegacyToday(old, current)
			if err != nil || len(notices) != tc.notices {
				t.Fatalf("notices=%v err=%v", notices, err)
			}
			data, err := os.ReadFile(filepath.Join(current, "item"))
			if err != nil || string(data) != tc.competing {
				t.Fatalf("existing=%q err=%v", data, err)
			}
		})
	}
}

func TestRecoveryFailureDoesNotStopToday(t *testing.T) {
	original := recoveryCall
	t.Cleanup(func() { recoveryCall = original })
	recoveryCall = func(string, string) ([]string, error) { return nil, fmt.Errorf("fixture failure") }
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	var out bytes.Buffer
	if err := run([]string{"--json"}, &out, fake, time.Now().UTC()); err != nil {
		t.Fatalf("Today stopped: %v", err)
	}
	var doc document
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, section := range doc.Sections {
		for _, entry := range section.Items {
			if strings.Contains(entry.Summary, "fixture failure") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("missing notice: %s", out.String())
	}
}

func TestRecoveryDamagedRecordStillCopiesAndRetries(t *testing.T) {
	root := t.TempDir()
	old, current := filepath.Join(root, "old"), filepath.Join(root, "current")
	for _, dir := range []string{old, current} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(current, recoveryMarker), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "first"), []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	ownRecoveryFixture(t, old)
	if notices, err := recoverLegacyToday(old, current); err != nil || len(notices) != 0 {
		t.Fatalf("first: %v %v", notices, err)
	}
	data, err := os.ReadFile(filepath.Join(current, recoveryMarker))
	if err != nil || !json.Valid(data) {
		t.Fatalf("record %q: %v", data, err)
	}
	if notices, err := recoverLegacyToday(old, current); err != nil || len(notices) != 0 {
		t.Fatalf("second: %v %v", notices, err)
	}
	if data, err := os.ReadFile(filepath.Join(current, "first")); err != nil || string(data) != "first" {
		t.Fatalf("copy %q: %v", data, err)
	}
}

func TestWindowsRecoveryAcceptsAdministratorsOwner(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows owners")
	}
	root := t.TempDir()
	old, current := filepath.Join(root, "old"), filepath.Join(root, "current")
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(old, "item")
	if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	ownRecoveryFixture(t, old)
	out, err := exec.Command("icacls.exe", old, "/setowner", "*S-1-5-32-544", "/T", "/C").CombinedOutput()
	if err != nil {
		t.Fatalf("set fixture owner: %v: %s", err, out)
	}
	notices, err := recoverLegacyToday(old, current)
	if err != nil || len(notices) != 0 {
		t.Fatalf("notices=%v err=%v", notices, err)
	}
	if data, err := os.ReadFile(filepath.Join(current, "item")); err != nil || string(data) != "fixture" {
		t.Fatalf("copied=%q err=%v", data, err)
	}

}

func TestRecoveryInvalidRecordsDoNotPreventCopy(t *testing.T) {
	for _, content := range []string{"null", "[{}]"} {
		t.Run(content, func(t *testing.T) {
			root := t.TempDir()
			old, current := filepath.Join(root, "old"), filepath.Join(root, "current")
			for _, dir := range []string{old, current} {
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(old, "item"), []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(current, recoveryMarker), []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			ownRecoveryFixture(t, old)
			if _, err := recoverLegacyToday(old, current); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(current, "item"))
			if err != nil || string(data) != "fixture" {
				t.Fatalf("copy=%q, %v", data, err)
			}
		})
	}
}

func TestRecoveryHandlesConcurrentRecord(t *testing.T) {
	root := t.TempDir()
	old, current := filepath.Join(root, "old"), filepath.Join(root, "current")
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "item"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	ownRecoveryFixture(t, old)
	original := recoveryLink
	t.Cleanup(func() { recoveryLink = original })
	recoveryLink = func(root *os.Root, a, b string) error {
		if b == recoveryMarker {
			if err := root.WriteFile(b, []byte("[]"), 0600); err != nil {
				return err
			}
			return os.ErrExist
		}
		return original(root, a, b)
	}
	notices, err := recoverLegacyToday(old, current)
	if err != nil || len(notices) != 0 {
		t.Fatalf("notices=%v err=%v", notices, err)
	}
	data, err := os.ReadFile(filepath.Join(current, "item"))
	if err != nil || string(data) != "fixture" {
		t.Fatalf("copy=%q err=%v", data, err)
	}
}

func TestRecoveryLeavesLinkedEntries(t *testing.T) {
	root := t.TempDir()
	old, current := filepath.Join(root, "old"), filepath.Join(root, "current")
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "target")
	if err := os.WriteFile(target, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(old, "link")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	ownRecoveryFixture(t, old)
	notices, err := recoverLegacyToday(old, current)
	if err != nil || len(notices) != 1 {
		t.Fatalf("notices=%v err=%v", notices, err)
	}
	if _, err := os.Lstat(filepath.Join(current, "link")); !os.IsNotExist(err) {
		t.Fatalf("link copied: %v", err)
	}
}

func TestRecoveryTwoRunsTogether(t *testing.T) {
	base := t.TempDir()
	old, current := filepath.Join(base, "old"), filepath.Join(base, "current")
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "item"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	ownRecoveryFixture(t, old)
	start := make(chan struct{})
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { <-start; _, err := recoverLegacyToday(old, current); results <- err }()
	}
	close(start)
	for i := 0; i < 2; i++ {
		if err := <-results; err != nil {
			t.Errorf("recovery failed: %v", err)
		}
	}
	data, err := os.ReadFile(filepath.Join(current, "item"))
	if err != nil || string(data) != "fixture" {
		t.Fatalf("copy=%q, %v", data, err)
	}
}

func TestRecoveryCopyFailureRetries(t *testing.T) {
	base := t.TempDir()
	old, current := filepath.Join(base, "old"), filepath.Join(base, "current")
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "item"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	ownRecoveryFixture(t, old)
	original := recoveryLink
	t.Cleanup(func() { recoveryLink = original })
	recoveryLink = func(root *os.Root, a, b string) error {
		if b == "item" {
			return os.ErrPermission
		}
		return original(root, a, b)
	}
	if _, err := recoverLegacyToday(old, current); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("failure=%v", err)
	}
	if _, err := os.Stat(filepath.Join(current, recoveryMarker)); !os.IsNotExist(err) {
		t.Fatalf("record after failure: %v", err)
	}
	recoveryLink = original
	if _, err := recoverLegacyToday(old, current); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(current, "item"))
	if err != nil || string(data) != "fixture" {
		t.Fatalf("copy=%q, %v", data, err)
	}
}

func TestWindowsRecoveryLeavesOtherOwnerRoot(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows owners")
	}
	current := filepath.Join(t.TempDir(), "current")
	old := filepath.Join(os.Getenv("SystemRoot"), "System32")
	if _, err := recoverLegacyTodayAt(old, filepath.Dir(current), filepath.Base(current)); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		notices, valid, err := readRecoveryMark(old, current)
		if err != nil || !valid || len(notices) != 1 || !strings.Contains(notices[0], "another user") {
			t.Fatalf("refusal: %v %v %v", notices, valid, err)
		}
	}
}

func TestWindowsRecoveryLeavesOtherOwnerFile(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows owners")
	}
	old := filepath.Join(os.Getenv("SystemRoot"), "System32")
	current := t.TempDir()
	source, err := recovery.OpenRoot(old, false)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	f, err := recovery.Open(source, "cmd.exe", false, true)
	if f != nil {
		f.Close()
	}
	if !errors.Is(err, recovery.ErrOtherOwner) {
		t.Fatalf("owner: %v", err)
	}
	if err := os.WriteFile(filepath.Join(current, "cmd.exe"), []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal([]recoveryRecord{{Old: "cmd.exe", Current: "cmd.exe", Skipped: true, Reason: "owner"}})
	if err := os.WriteFile(filepath.Join(current, recoveryRecordName), data, 0600); err != nil {
		t.Fatal(err)
	}
	notices, valid, err := readRecoveryMark(old, current)
	if err != nil || !valid || len(notices) != 1 || !strings.Contains(notices[0], "another user") {
		t.Fatalf("notices=%v valid=%v error=%v", notices, valid, err)
	}
	if data, err := os.ReadFile(filepath.Join(current, "cmd.exe")); err != nil || string(data) != "existing" {
		t.Fatalf("destination changed: %q %v", data, err)
	}
}

func TestRecoveryRefusedLinkRecordsDone(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "target")
	old := filepath.Join(base, "old")
	current := filepath.Join(base, "current")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, old); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := recoverLegacyTodayAt(old, base, "current"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		notices, valid, err := readRecoveryMark(old, current)
		if err != nil || !valid || len(notices) != 1 {
			t.Fatalf("refusal: %v %v %v", notices, valid, err)
		}
	}
}

func TestRecoveryFailureIsVisibleDuringSeen(t *testing.T) {
	original := recoveryCall
	t.Cleanup(func() { recoveryCall = original })
	recoveryCall = func(string, string) ([]string, error) { return nil, fmt.Errorf("fixture failure") }
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("BASHY_HOME", filepath.Join(home, ".bashy"))
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStderr := os.Stderr
	os.Stderr = writer
	t.Cleanup(func() { os.Stderr = oldStderr; reader.Close(); writer.Close() })
	var out bytes.Buffer
	runErr := run([]string{"seen"}, &out, fake, time.Now().UTC())
	writer.Close()
	os.Stderr = oldStderr
	notice, err := io.ReadAll(reader)
	if err != nil || runErr != nil {
		t.Fatalf("seen: %v; notice: %v", runErr, err)
	}
	if strings.Count(string(notice), "fixture failure") != 1 {
		t.Fatalf("notice = %q", notice)
	}
}

func TestRecoveryNoticeClearsWhenOneCopyIsRemoved(t *testing.T) {
	base := t.TempDir()
	old, current := filepath.Join(base, "old"), filepath.Join(base, "current")
	for _, dir := range []string{old, current} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, value := range map[string]string{filepath.Join(old, "item"): "old", filepath.Join(current, "item"): "new"} {
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ownRecoveryFixture(t, old)
	if notices, err := recoverLegacyToday(old, current); err != nil || len(notices) != 1 {
		t.Fatalf("initial=%v, %v", notices, err)
	}
	if err := os.Remove(filepath.Join(old, "item")); err != nil {
		t.Fatal(err)
	}
	if notices, err := recoverLegacyToday(old, current); err != nil || len(notices) != 0 {
		t.Fatalf("resolved=%v, %v", notices, err)
	}
}

func TestRecoveryMarkSkipsHelperAndClearsSettledConflict(t *testing.T) {
	root := t.TempDir()
	old, current := filepath.Join(root, "old"), filepath.Join(root, "current")
	for _, dir := range []string{old, current} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, data := range map[string]string{filepath.Join(old, "choice"): "old", filepath.Join(current, "choice"): "new"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ownRecoveryFixture(t, old)
	if _, err := recoverLegacyTodayAt(old, root, "current"); err != nil {
		t.Fatal(err)
	}
	notices, valid, err := readRecoveryMark(old, current)
	if err != nil || !valid || len(notices) != 1 {
		t.Fatalf("open conflict: %v %v %v", notices, valid, err)
	}
	if err := os.WriteFile(filepath.Join(current, "choice"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	notices, valid, err = readRecoveryMark(old, current)
	if err != nil || !valid || len(notices) != 0 {
		t.Fatalf("settled: %v %v %v", notices, valid, err)
	}
}

func TestWindowsRecoveryRefusedJunctionRecordsDone(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows junction")
	}
	base := t.TempDir()
	target := filepath.Join(base, "target")
	old := filepath.Join(base, "old")
	current := filepath.Join(base, "current")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", old, target).CombinedOutput(); err != nil {
		t.Fatalf("junction: %v %s", err, out)
	}
	if _, err := recoverLegacyTodayAt(old, base, "current"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		notices, valid, err := readRecoveryMark(old, current)
		if err != nil || !valid || len(notices) != 1 {
			t.Fatalf("refusal: %v %v %v", notices, valid, err)
		}
	}
}

func TestWindowsRecoverySettledConflictDoesNotRunHelper(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows drive spelling")
	}
	profile := filepath.Join(t.TempDir(), "profile with spaces")
	vol := filepath.VolumeName(profile)
	legacyProfile := filepath.Join(vol+`\`, strings.ToLower(vol[:1]), strings.TrimLeft(profile[len(vol):], `\/`))
	old, current := filepath.Join(legacyProfile, ".bashy", "apps", "today"), filepath.Join(profile, ".bashy", "apps", "today")
	makeLegacyTestDirectory(t, legacyProfile, old)
	if err := os.MkdirAll(current, 0700); err != nil {
		t.Fatal(err)
	}
	writeLegacyTestFile(t, filepath.Join(old, "choice"), "old")
	if err := os.WriteFile(filepath.Join(current, "choice"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	ownRecoveryFixture(t, old)
	if _, err := recoverLegacyTodayAt(old, profile, filepath.Join(".bashy", "apps", "today")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_SELF", filepath.Join(t.TempDir(), "missing-helper.exe"))
	notices, err := recoverWindowsToday(profile, filepath.Join(profile, ".bashy"))
	if err != nil || len(notices) != 1 {
		t.Fatalf("conflict: %v %v", notices, err)
	}
	if err := os.WriteFile(filepath.Join(current, "choice"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	notices, err = recoverWindowsToday(profile, filepath.Join(profile, ".bashy"))
	if err != nil || len(notices) != 0 {
		t.Fatalf("settled: %v %v", notices, err)
	}
}

func TestRecoveryDestinationBlockersDoNotStopOtherFiles(t *testing.T) {
	for _, kind := range []string{"file", "link"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			old, current := filepath.Join(root, "old"), filepath.Join(root, "current")
			external := filepath.Join(root, "external")
			for _, d := range []string{old, current, external, filepath.Join(old, "groups")} {
				if err := os.MkdirAll(d, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(old, "groups", "item"), []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(old, "unrelated"), []byte("copied"), 0600); err != nil {
				t.Fatal(err)
			}
			blocker := filepath.Join(current, "groups")
			if kind == "file" {
				if err := os.WriteFile(blocker, []byte("block"), 0600); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Symlink(external, blocker); err != nil {
				t.Skipf("symlink unavailable: %v", err)
			}
			ownRecoveryFixture(t, old)
			notices, err := recoverLegacyToday(old, current)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(current, "unrelated"))
			if err != nil || string(data) != "copied" {
				t.Fatalf("other file: %q %v", data, err)
			}
			if len(notices) != 1 || !strings.Contains(notices[0], blocker) || !strings.Contains(notices[0], "remove or rename") {
				t.Fatalf("conflict notice: %v", notices)
			}
		})
	}
}

func TestRecoveryMarkerLinkIsReplacedWithoutFollowing(t *testing.T) {
	root := t.TempDir()
	old, current := filepath.Join(root, "old"), filepath.Join(root, "current")
	for _, d := range []string{old, current} {
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(root, "target")
	if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(current, recoveryMarker)); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	ownRecoveryFixture(t, old)
	if _, err := recoverLegacyTodayAt(old, root, "current"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "keep" {
		t.Fatalf("target: %q %v", data, err)
	}
	if _, valid, err := readRecoveryMark(old, current); err != nil || !valid {
		t.Fatalf("record valid=%v err=%v", valid, err)
	}
}

func TestRecoveryMarkerFolderReportsMove(t *testing.T) {
	root := t.TempDir()
	old, current := filepath.Join(root, "old"), filepath.Join(root, "current")
	for _, d := range []string{old, current, filepath.Join(current, recoveryMarker)} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	notices, valid, err := readRecoveryMark(old, current)
	if err != nil || !valid || len(notices) != 1 || !strings.Contains(notices[0], filepath.Join(current, recoveryMarker)) || !strings.Contains(notices[0], "move") {
		t.Fatalf("folder: %v %v %v", notices, valid, err)
	}
}

func TestRecoveryDefaultHomeWindowsCase(t *testing.T) {
	if !isDefaultRecoveryHome("/Users/Example", "/users/example/.BASHY", true) {
		t.Fatal("Windows home comparison must ignore case")
	}
	if isDefaultRecoveryHome("/Users/Example", "/users/example/.bashy", false) {
		t.Fatal("Unix comparison must be case-sensitive")
	}
}

func TestRecoveryHelperHasFiveMinuteDeadline(t *testing.T) {
	if recoveryHelperTimeout != 5*time.Minute {
		t.Fatalf("timeout %v", recoveryHelperTimeout)
	}
	oldTimeout, oldRun := recoveryHelperTimeout, recoveryHelperRun
	t.Cleanup(func() { recoveryHelperTimeout, recoveryHelperRun = oldTimeout, oldRun })
	recoveryHelperTimeout = 10 * time.Millisecond
	recoveryHelperRun = func(ctx context.Context, _ string, _ ...string) ([]byte, error) { <-ctx.Done(); return nil, ctx.Err() }
	if err := runRecoveryHelper("binary", "helper", "old", "base", "relative"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout: %v", err)
	}
}

func TestRecoveryUnreadableMarkerIsReplaced(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission fixture")
	}
	root := t.TempDir()
	old, current := filepath.Join(root, "old"), filepath.Join(root, "current")
	for _, d := range []string{old, current} {
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(current, recoveryMarker)
	if err := os.WriteFile(marker, []byte("[]"), 0000); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(marker); err == nil {
		t.Skip("process can read mode-000 file")
	}
	if _, valid, err := readRecoveryMark(old, current); err != nil || valid {
		t.Fatalf("unreadable: valid=%v err=%v", valid, err)
	}
	if _, err := recoverLegacyTodayAt(old, root, "current"); err != nil {
		t.Fatal(err)
	}
	if _, valid, err := readRecoveryMark(old, current); err != nil || !valid {
		t.Fatalf("repaired: valid=%v err=%v", valid, err)
	}
}

func TestRecoveryLinkedParentDoesNotHideOtherNotices(t *testing.T) {
	root := t.TempDir()
	old, current, external := filepath.Join(root, "old"), filepath.Join(root, "current"), filepath.Join(root, "external")
	for _, d := range []string{old, current, external, filepath.Join(old, "groups")} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for p, v := range map[string]string{filepath.Join(old, "groups", "item"): "old", filepath.Join(old, "other"): "old", filepath.Join(current, "other"): "new", filepath.Join(external, "item"): "outside"} {
		if err := os.WriteFile(p, []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(external, filepath.Join(current, "groups")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	records := []recoveryRecord{{Old: filepath.Join("groups", "item"), Current: filepath.Join("groups", "item")}, {Old: "other", Current: "other"}}
	data, _ := json.Marshal(records)
	if err := os.WriteFile(filepath.Join(current, recoveryRecordName), data, 0600); err != nil {
		t.Fatal(err)
	}
	notices, valid, err := readRecoveryMark(old, current)
	if err != nil || !valid || len(notices) != 2 {
		t.Fatalf("notices=%v valid=%v err=%v", notices, valid, err)
	}
	if data, err := os.ReadFile(filepath.Join(external, "item")); err != nil || string(data) != "outside" {
		t.Fatalf("external changed: %q %v", data, err)
	}
}

func TestWindowsRecoveryUnreadableMarkerIsReplaced(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows ACL fixture")
	}
	root := t.TempDir()
	old, current := filepath.Join(root, "old"), filepath.Join(root, "current")
	for _, dir := range []string{old, current} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(current, recoveryMarker)
	if err := os.WriteFile(marker, []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("icacls.exe", marker, "/deny", account.Username+":(R)").CombinedOutput(); err != nil {
		t.Fatalf("deny fixture read: %v %s", err, out)
	}
	if _, err := os.ReadFile(marker); err == nil {
		t.Fatal("ACL fixture remained readable")
	}
	ownRecoveryFixture(t, old)
	if _, valid, err := readRecoveryMark(old, current); err != nil || valid {
		t.Fatalf("unreadable: valid=%v err=%v", valid, err)
	}
	if _, err := recoverLegacyTodayAt(old, root, "current"); err != nil {
		t.Fatal(err)
	}
	if _, valid, err := readRecoveryMark(old, current); err != nil || !valid {
		t.Fatalf("repaired: valid=%v err=%v", valid, err)
	}
}

// A helper descendant can retain stdout after the helper itself is killed.
func TestRecoveryHelperWaitDelay(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("real process regression runs on macOS")
	}
	switch os.Getenv("TODAY_PIPE_TEST_MODE") {
	case "child":
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "parent":
		child := exec.Command(os.Args[0], "-test.run=^TestRecoveryHelperWaitDelay$")
		child.Env = append(os.Environ(), "TODAY_PIPE_TEST_MODE=child")
		child.Stdout = os.Stdout
		if err := child.Start(); err != nil {
			os.Exit(2)
		}
		if err := os.WriteFile(os.Getenv("TODAY_PIPE_TEST_PID"), []byte(strconv.Itoa(child.Process.Pid)), 0600); err != nil {
			child.Process.Kill()
			os.Exit(3)
		}
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	t.Setenv("TODAY_PIPE_TEST_MODE", "parent")
	t.Setenv("TODAY_PIPE_TEST_PID", pidFile)
	stopChild := func() {
		data, err := os.ReadFile(pidFile)
		if err != nil {
			return
		}
		pid, err := strconv.Atoi(string(data))
		if err != nil {
			return
		}
		if child, err := os.FindProcess(pid); err == nil {
			_ = child.Kill()
		}
	}
	t.Cleanup(stopChild)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	started := time.Now()
	go func() { _, err := recoveryHelperRun(ctx, exe, "-test.run=^TestRecoveryHelperWaitDelay$"); done <- err }()
	select {
	case err := <-done:
		if _, statErr := os.Stat(pidFile); statErr != nil {
			t.Fatalf("helper did not start its stdout-holding child: %v", statErr)
		}
		if err == nil {
			t.Fatal("expected timeout error")
		}
		if elapsed := time.Since(started); elapsed > 8*time.Second {
			t.Fatalf("helper waited %v", elapsed)
		}
	case <-time.After(8 * time.Second):
		stopChild()
		<-done
		t.Fatal("helper waited for descendant holding stdout")
	}
}

func TestTodayBadFlagNamesToday(t *testing.T) {
	if os.Getenv("TEST_TODAY_BAD_FLAG") == "1" {
		os.Args = []string{"today", "--bogus"}
		main()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestTodayBadFlagNamesToday$")
	cmd.Env = append(os.Environ(), "TEST_TODAY_BAD_FLAG=1")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "today: flag provided but not defined: -bogus") {
		t.Fatalf("bad flag: %v %q", err, out)
	}
}

func TestTodayGaugeSnapshot(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("BASHY_HOME", "")
	t.Setenv("BASHY_STEWARD_DIR", dir)
	now := time.Date(2026, 12, 8, 16, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ stamp, page, fuel, decisions, want string }{
		{"2026-12-08T15:59:40Z", "2026-12-08T15:59:40Z", "37.25", "2", " · quota left 37.3% · 2 decisions"},
		{"2026-12-08T15:59:40Z", "2026-12-08T15:59:40Z", "null", "0", " · 0 decisions"},
		{"2026-12-08T15:59:40Z", "2026-12-08T15:59:40Z", "0", "null", " · quota left 0%"},
		{"2026-12-08T14:59:40Z", "2026-12-08T15:59:40Z", "94", "8", ""},
		{"2026-12-08T15:59:40Z", "2026-12-08T14:59:40Z", "94", "8", ""},
		{"2026-12-08T15:59:40Z", "0001-01-01T00:00:00Z", "94", "8", ""},
	} {
		raw := fmt.Sprintf(`{"schema":"bashy-gauges-v1","generated_at":%q,"page_at":%q,"gauges":[{"id":"fuel","value":%s},{"id":"decisions","value":%s}]}`, tc.stamp, tc.page, tc.fuel, tc.decisions)
		if err := os.WriteFile(filepath.Join(dir, "gauges.json"), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := run(nil, &out, fake, now); err != nil {
			t.Fatal(err)
		}
		line, _, _ := strings.Cut(out.String(), "\n")
		if !strings.HasSuffix(line, "disk 70%"+tc.want) {
			t.Errorf("stats %q, want suffix %q", line, tc.want)
		}
	}
}

// A command that ran past the limit is asked to stop, not killed, so that bashy
// can end git and its credential helpers with it.
//
// On a busy computer the limit can pass before the fake has installed its trap,
// and the request then simply ends the shell. The fake says when it is ready;
// an attempt where it was not is repeated with a longer limit.
func TestRunnerAsksALateCommandToStop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no stop signal")
	}
	dir := t.TempDir()
	ready, stopped, fake := filepath.Join(dir, "ready"), filepath.Join(dir, "stopped"), filepath.Join(dir, "fake-bashy")
	script := "#!/bin/sh\ntrap 'echo x >\"" + stopped + "\"; kill $!; exit 1' TERM\necho x >\"" + ready + "\"\nsleep 20 >/dev/null 2>&1 &\nwait\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_SELF", fake)
	prev := runnerLimit
	defer func() { runnerLimit = prev }()
	limits := []time.Duration{time.Second, 4 * time.Second, 15 * time.Second}
	for _, limit := range limits {
		runnerLimit = limit
		if _, err := runner("inbox"); err == nil {
			t.Fatal("want the timeout reported")
		}
		if _, err := os.Stat(ready); errors.Is(err, os.ErrNotExist) {
			t.Logf("the command was not ready within %v", limit)
			continue
		} else if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(stopped); err != nil {
			t.Fatalf("the command was not asked to stop: %v", err)
		}
		return
	}
	t.Fatalf("the command was never ready, with limits %v", limits)
}
