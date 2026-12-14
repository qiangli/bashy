package agentos

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/fleet"
)

func TestUISaveRenderShapeUndoPush(t *testing.T) {
	config := uiPushTestHome(t)
	ringDir(t)
	const name = "saved-report"
	const script = "sprint board --json; shape status --all --json"
	call := func(args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := dispatchUI(t.Context(), args, &out, &stderr); code != 0 {
			t.Fatalf("ui %v: %d %s", args, code, &stderr)
		}
		return out.String()
	}
	call("save", name, "-c", script)
	rec, ok := registeredLookup(name)
	if !ok || !strings.HasSuffix(rec.Script, script) || !slices.Equal(rec.Effects, bashyOwnedVerbAtlas["ui"].Effects) {
		t.Fatalf("registered command: %+v", rec)
	}
	calls := 0
	run := func(args []string) (string, error) {
		calls++
		if !slices.Equal(args, []string{name}) {
			t.Fatalf("unexpected command: %q", args)
		}
		return "{\"what\":\"story\"}\n[{\"state\":\"pending\"}]", nil
	}
	render := func() string {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := dispatchUIRender(t.Context(), []string{name}, registeredLookup, run, &out, &stderr); code != 0 {
			t.Fatalf("render: %d %s", code, &stderr)
		}
		return out.String()
	}
	before := render()
	if !strings.Contains(before, "sprint board") || !strings.Contains(before, "shape status") {
		t.Fatalf("saved script titles: %s", before)
	}
	call("shape", name, "--set", "title=Progress", "--set", "sections=shape status")
	if got := render(); !strings.Contains(got, "Progress") || strings.Contains(got, "story") {
		t.Fatalf("shaped: %s", got)
	}
	call("shape", name, "--undo")
	if render() != before || calls != 3 {
		t.Fatalf("undo did not rerun and restore the original view (%d calls)", calls)
	}
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct{ Body string }
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || r.Method != http.MethodPut ||
			r.URL.Path != "/api/v1/content/view/"+name || !strings.Contains(payload.Body, "story") ||
			!strings.Contains(payload.Body, "pending") || strings.Contains(payload.Body, script) {
			t.Errorf("unexpected saved view push: %s %s, decode error=%v", r.Method, r.URL.Path, err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer hub.Close()
	pairUITestHub(t, config, hub.URL)
	var out, stderr bytes.Buffer
	if code := dispatchUIPush(t.Context(), []string{name}, registeredLookup, run, &out, &stderr); code != 0 || calls != 4 || !strings.Contains(out.String(), "/view/"+name) {
		t.Fatalf("push: %d (%d calls) %s %s", code, calls, &out, &stderr)
	}
}

func TestUISaveRefusesCollisions(t *testing.T) {
	uiPushTestHome(t)
	ringDir(t)
	writeRecord(t, fleet.Command{Name: "existing-view", Aliases: []string{"alias-view"}, Script: "true", Effects: []string{"pure"}})
	for name, want := range map[string]string{
		"existing-view": "bashy commands show 'existing-view'",
		"alias-view":    "bashy commands show 'existing-view'",
		"sprint":        "bashy define 'sprint'",
		"push":          "bashy ui --help",
		"../other":      "invalid name",
	} {
		if err := saveUIScript(name, "false"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("save %q: got %v, want %s", name, err, want)
		}
	}
	if rec, _ := registeredLookup("existing-view"); rec.Script != "true" {
		t.Fatal("existing script was replaced")
	}
	if err := saveUIScript("bad-view", "if"); err == nil || !strings.Contains(err.Error(), "bashy -n") {
		t.Fatalf("invalid script: %v", err)
	}
}
