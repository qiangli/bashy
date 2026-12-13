package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/qiangli/bashy/internal/mcpcard"
	"github.com/qiangli/yoke/pkg/fleet"
)

func TestUIShapeSurfacesAndUndo(t *testing.T) {
	config := uiPushTestHome(t)
	ctx := context.Background()
	shape := func(wantCode int, args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := dispatchUI(ctx, append([]string{"shape", "sample", "List"}, args...), &out, &stderr); code != wantCode {
			t.Fatalf("shape %v exited %d, want %d: %s", args, code, wantCode, &stderr)
		}
		if wantCode != 0 {
			return stderr.String()
		}
		return out.String()
	}
	run := func(args []string) (string, error) {
		if !slices.Equal(args, []string{"sample", "list", "--json"}) {
			t.Fatalf("unexpected tool args: %v", args)
		}
		return `{"private":"hide me","records":[{"name":"kept"},{"name":"second"}]}`, nil
	}
	render := func(surface string, wire bool) string {
		t.Helper()
		page, err := renderUI(uiRequest{tool: "sample", args: []string{"list"}, surface: surface, json: wire}, uiPushTestLookup, run)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	terminal, wire, web := render("terminal", false), render("terminal", true), render("web", false)
	shape(0, "--set", "title=My records", "--set=hide=private", "--set", "limit=1", "--set", "rename=name=Record", "--json")
	var saved mcpcard.ViewShape
	shown := shape(0, "--show", "--json")
	if err := json.Unmarshal([]byte(shown), &saved); err != nil || saved.Title == nil || *saved.Title != "My records" || saved.Rename["name"] != "Record" {
		t.Fatalf("show: %s (%v)", shown, err)
	}
	path := filepath.Join(os.Getenv("BASHY_HOME"), "apps", "views", "sample-list.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}

	shapedWeb := render("web", false)
	for _, surface := range []string{"terminal", "web", "mobile", "desktop", "json"} {
		page := render(surface, surface == "json")
		for _, expected := range []string{"My records", "Record", "kept"} {
			if !strings.Contains(page, expected) {
				t.Errorf("%s missing %q", surface, expected)
			}
		}
		for _, hidden := range []string{"hide me", "second"} {
			if strings.Contains(page, hidden) {
				t.Errorf("%s includes %q", surface, hidden)
			}
		}
	}
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct{ Body string }
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || r.Method != http.MethodPut ||
			r.URL.Path != "/api/v1/content/view/sample-list" || payload.Body != shapedWeb {
			t.Errorf("unexpected shaped push: %s %s, body matches=%t, decode error=%v",
				r.Method, r.URL.Path, payload.Body == shapedWeb, err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer hub.Close()
	pairUITestHub(t, config, hub.URL)
	if out, stderr, code := runUIPushTest([]string{"sample", "list", "--json"}, run); code != 0 || !strings.Contains(out, `"status":"pushed"`) {
		t.Fatalf("push exited %d: %s %s", code, out, stderr)
	}

	if removed := shape(0, "--undo", "--json"); removed != "null\n" {
		t.Fatalf("undo returned %q", removed)
	}
	if render("terminal", false) != terminal || render("terminal", true) != wire || render("web", false) != web {
		t.Fatal("undo did not restore the original output byte for byte")
	}
	if err := shape(1, "--undo", "--json"); !strings.Contains(err, "nothing to undo") ||
		!strings.Contains(err, "bashy ui shape 'sample' --show 'List'") {
		t.Fatalf("second undo: %s", err)
	}

	shape(0, "--set", "title=Previous", "--set", "hide=private")
	previous := shape(0, "--show", "--json")
	shape(0, "--set", "title=Updated")
	if updated := shape(0, "--show", "--json"); !strings.Contains(updated, "Updated") || !strings.Contains(updated, "private") {
		t.Fatalf("partial update: %s", updated)
	}
	if undone := shape(0, "--undo", "--json"); undone != previous {
		t.Fatalf("undo returned %s, want %s", undone, previous)
	}
	shape(1, "--undo")
	shape(0, "--reset", "--json")
	shape(1, "--undo")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("shape file after reset: %v", err)
	}
}

func TestUIShapeErrors(t *testing.T) {
	uiPushTestHome(t)
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"sample", "--set", "colour=blue"}, []string{`unknown view shape key "colour"`, uiShapeKeys, "bashy ui shape --help"}},
		{[]string{"sample", "--set", "limit=-1"}, []string{"non-negative", "bashy ui shape --help"}},
		{[]string{"today", "--set", "title=Custom"}, []string{"has its own UI", "bashy shape wish 'today'"}},
		{[]string{"native", "--set", "title=Custom"}, []string{"has its own UI", "bashy shape wish 'native'"}},
	} {
		var out, stderr bytes.Buffer
		lookup := func(tool string) (fleet.Command, bool) {
			return fleet.Command{UI: "native.html"}, tool == "native"
		}
		if code := dispatchUIShape(tc.args, lookup, &out, &stderr); code != 2 {
			t.Errorf("%v exited %d: %s", tc.args, code, &stderr)
		}
		for _, want := range tc.want {
			if !strings.Contains(stderr.String(), want) {
				t.Errorf("%v stderr %q lacks %q", tc.args, stderr.String(), want)
			}
		}
	}
	for _, args := range [][]string{{"status", "--all"}, {"status", "--", "--set"}} {
		if isUIShapeCommand(args) {
			t.Errorf("ui shape %v should render the shape tool", args)
		}
	}
}
