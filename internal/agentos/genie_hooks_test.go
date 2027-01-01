package agentos

import (
	"context"
	"encoding/json"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/browser/visits"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/shape/state"
)

func autoGenieTestHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	if err := state.SetAuto(home, true); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestGenieReadingApp(t *testing.T) {
	if os.Getenv("BASHY_SHAPE_RUNNER") == "" {
		t.Skip("requires built candidate with shape-lint")
	}
	home := autoGenieTestHome(t)
	t.Setenv("BASHY_APPS_DIR", filepath.Join(home, "fleet", "apps"))
	t.Setenv("BASHY_FLEET_DIR", filepath.Join(home, "fleet"))
	const p = "owner"
	for i, name := range []string{"reading-1234567890abcdef", "reading-0123456789abcdef"} {
		w := shape.Wish{Source: shape.Source{Kind: "genie", Ref: name}, Evidence: "you read or searched for the same subject 3 times", Request: "A local reading app because you read a topic 3 times"}
		if e := genieNewApp(t.Context(), home, p, name, w); e != nil {
			t.Fatal(e)
		}
		cat := fleet.New(fleet.WithoutCloudOverlay())
		app, ok := cat.App(name)
		if !ok || !app.IsShaped() {
			log, _ := state.ReadAutoLog(home)
			t.Fatal("missing app", app, log)
		}
		cmd := bashyShapeCmd()
		var data strings.Builder
		cmd.SetOut(&data)
		cmd.SetArgs([]string{"reading", name, "--json"})
		if err := cmd.Execute(); err != nil || !strings.Contains(data.String(), `"reads":3`) {
			t.Fatal(data.String(), err)
		}
		s, _ := state.OpenAt(home, name, p)
		st, _ := s.Read()
		if st.Genie == nil || !st.Genie.First.IsZero() {
			t.Fatal(st)
		}
		if i == 0 {
			n, e := state.GenieAccess(home, name, p, "open", "")
			if e != nil || n == nil || n.Message != w.Request {
				t.Fatal(n, e)
			}
			t.Setenv("BASHY_PRINCIPAL", p)
			cs := serveSiteHTTP(t, newSiteMCP(t.Context(), name, app.Source, false))(nil)
			if out, refusal := callSite(t, cs, "shape_undo", nil); refusal != "" {
				t.Fatal(out, refusal)
			}
		} else {
			st.Genie.Created = time.Now().AddDate(0, 0, -31)
			if e := s.Write(st); e != nil {
				t.Fatal(e)
			}
			if e := genieRetire(t.Context(), home, p, time.Now()); e != nil {
				t.Fatal(e)
			}
		}
		if _, ok := cat.App(name); ok {
			t.Fatal("app still registered")
		}
	}
	out, e := runShapeAuto(t, "log")
	if e != nil || !strings.Contains(out, "reverted=1 retired=1") {
		t.Fatal(out, e)
	}
}

func TestGenieVisitIdea(t *testing.T) {
	home := autoGenieTestHome(t)
	t.Setenv("BASHY_EXECHIST", "")
	d := liveGenieDeps()
	d.budget = func(_ context.Context, _ time.Time, apps []string) ([]string, error) { return apps, nil }
	n := 0
	d.newApp = func(_ context.Context, _, _, _ string, w shape.Wish) error {
		n++
		if strings.Contains(w.Request, "private") || !strings.Contains(w.Request, "3 times") {
			t.Fatal(w)
		}
		return nil
	}
	for i := 1; i <= 3; i++ {
		if e := visits.Record(home, "https://private.invalid/topic", "private"); e != nil {
			t.Fatal(e)
		}
		if e := genieTick(t.Context(), home, "owner", time.Now(), d); e != nil || n != i/3 {
			t.Fatal(i, n, e)
		}
	}
}

func TestGenieMCPNotice(t *testing.T) {
	home := autoGenieTestHome(t)
	t.Setenv("BASHY_PRINCIPAL", "local-owner")
	store, _ := state.OpenAt(home, "site", "local-owner")
	st := state.State{ActiveRevision: "a"}
	if e := st.StartGenie("a", "idea", "Compact after three opens", false); e != nil {
		t.Fatal(e)
	}
	if e := store.SetActive(st, "a", state.Switch{}); e != nil {
		t.Fatal(e)
	}
	site := fakeSite(t)
	s := newSiteMCP(t.Context(), "site", siteQuestionsDir(t, true), false)
	s.once.Do(func() { s.base = site.URL })
	cs := serveSiteHTTP(t, s)(nil)
	for i := 0; i < 2; i++ {
		out, refusal := callSite(t, cs, "read_page", map[string]any{"path_or_url": "/about"})
		if refusal != "" || (out["notice"] != nil) != (i == 0) {
			t.Fatal(out, refusal)
		}
	}
}

func TestGenieLocalCommandNotice(t *testing.T) {
	home := autoGenieTestHome(t)
	store, err := state.OpenAt(home, "today", siteHostOwnerLine())
	if err != nil {
		t.Fatal(err)
	}
	st := state.State{ActiveRevision: "a"}
	if err = st.StartGenie("a", "compact", "Compact after three opens", false); err != nil {
		t.Fatal(err)
	}
	if err = store.SetActive(st, "a", state.Switch{}); err != nil {
		t.Fatal(err)
	}
	next := genieCommandNotice(func(context.Context, string, mcpsdk.Request) (mcpsdk.Result, error) {
		return &mcpsdk.CallToolResult{}, nil
	})
	for i, args := range []string{`{"name":"today","args":["--help"]}`, `{"name":"today","args":["--json"]}`, `{"name":"today","args":[]}`} {
		result, e := next(t.Context(), "tools/call", &mcpsdk.CallToolRequest{Params: &mcpsdk.CallToolParamsRaw{Name: "run_tool", Arguments: json.RawMessage(args)}})
		if e != nil || (len(result.(*mcpsdk.CallToolResult).Content) > 0) != (i == 1) {
			t.Fatal(i, result, e)
		}
	}
}
