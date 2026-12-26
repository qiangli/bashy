package today

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/shape/evidence"
	"github.com/qiangli/yoke/pkg/shape/verify"
	"github.com/qiangli/yoke/pkg/src"
	"github.com/qiangli/yoke/pkg/webconsole"
)

type todayWishAgent struct{ heading string }

func (a todayWishAgent) Delegate(_ context.Context, req shape.DelegateRequest) (shape.DelegateResult, error) {
	data, err := json.Marshal(map[string]any{"heading": a.heading, "links": []map[string]string{{"label": a.heading, "url": "https://example.invalid/morning"}}})
	if err != nil {
		return shape.DelegateResult{}, err
	}
	return shape.DelegateResult{Agent: "fixture"}, os.WriteFile(filepath.Join(req.Dir, todayView), data, 0600)
}

const todayView = "cmd/server/view.json"

func registerTodayFixture(t *testing.T, home, name string) shape.App {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_APPS_DIR", filepath.Join(home, "registry", "apps"))
	t.Setenv("BASHY_APPS_PATH", "")
	t.Setenv("BASHY_OFFLINE", "1")
	plain := t.TempDir()
	for _, file := range []string{"shaped.json", "site.json", "app.mod", "contract.bsh", "checks/go.bsh", "cmd/server/main.go", "cmd/server/index.html", todayView} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(plain, file)
		if file == "app.mod" {
			dest = filepath.Join(plain, "go.mod")
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	catalog := fleet.WithRoot(filepath.Join(home, "registry"))
	for _, cmd := range fleet.NewAppCmds(catalog, fleet.WithAppValidate(webconsole.ValidateRegisteredApp)) {
		if cmd.Name() != "add" {
			continue
		}
		cmd.SetOut(io.Discard)
		cmd.SetArgs([]string{name, "--type", "shaped", "--source", plain})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		app, ok := fleet.New(catalog, fleet.WithoutCloudOverlay()).App(name)
		if !ok || !app.IsShaped() || app.Source != filepath.Join(home, "src", "local", name) {
			t.Fatalf("unexpected shaped app registration: %+v", app)
		}
		return shape.App{Name: name, SourceDir: app.Source, Shaping: app.Shaping}
	}
	t.Fatal("missing app add command")
	return shape.App{}
}

func todayCaller(name string) shape.Caller {
	return shape.Caller{Principal: name, Actor: name, RepresentedUser: name}
}

func TestTodayWishKeepsTeamCopy(t *testing.T) {
	home := t.TempDir()
	caller := todayCaller("alice")
	opts := shape.Options{Home: home, Delegate: todayWishAgent{heading: "My morning"}}
	add := func(name string) shape.Service {
		return shape.Service{App: registerTodayFixture(t, home, name), Options: opts}
	}
	personal, team := add("today"), add("crew")
	before, err := team.Status(t.Context(), caller)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := webconsole.LocalShapeWish(t.Context(), personal.App, caller, opts,
		shape.Wish{Request: "Give my Today the heading My morning"})
	if err != nil {
		t.Fatal(err)
	}
	diff, err := personal.Diff(t.Context(), caller, candidate.ID)
	if err != nil || candidate.Status != shape.Ready || !strings.Contains(diff, "My morning") {
		t.Fatalf("personal candidate = %s, diff = %q, error = %v", candidate.Status, diff, err)
	}
	after, err := team.Status(t.Context(), caller)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("team revision changed: before=%+v after=%+v error=%v", before, after, err)
	}
	data, err := os.ReadFile(filepath.Join(team.App.SourceDir, "cmd", "server", "view.json"))
	base, readErr := os.ReadFile(todayView)
	if err != nil || readErr != nil || string(data) != string(base) {
		t.Fatalf("team view changed: %s, %v", data, err)
	}
}

// The fake executes the view assertion in the verifier's isolated clone.
// The production verifier still discovers the shipped check, seals evidence,
// and requires that evidence for each activation.
type todayCheckRunner struct{}

func (todayCheckRunner) RunCheck(_ context.Context, check verify.CheckRun) (verify.Outcome, error) {
	if check.Name != "checks/go.bsh" {
		return verify.Outcome{}, fmt.Errorf("unexpected Today check %q", check.Name)
	}
	_, err := todayHeading(check.Dir)
	if err != nil {
		return verify.Outcome{}, err
	}
	return verify.Outcome{Status: evidence.StatusPass}, nil
}

func todayHeading(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, todayView))
	if err != nil {
		return "", err
	}
	var view struct{ Heading string }
	err = json.Unmarshal(data, &view)
	return view.Heading, err
}

func TestTodayShapeAcrossHomes(t *testing.T) {
	ctx := t.Context()
	runner := todayCheckRunner{}
	makeService := func(home, heading string) shape.Service {
		app := registerTodayFixture(t, home, "today")
		opts := shape.ProductionOptions(home)
		opts.Delegate = todayWishAgent{heading: heading}
		opts.Verifier = shape.ProductionVerifier{Home: home, Runner: runner}
		return shape.Service{App: app, Options: opts}
	}
	aliceHome, bobHome := t.TempDir(), t.TempDir()
	alice, bob := todayCaller("alice"), todayCaller("bob")
	aliceApp, bobApp := makeService(aliceHome, "Alice's morning"), makeService(bobHome, "Bob's morning")
	base := func(app shape.Service, who shape.Caller) string {
		t.Helper()
		status, err := app.Status(ctx, who)
		if err != nil || status.Active == "" {
			t.Fatalf("%s initial status: %+v, %v", who.Principal, status, err)
		}
		return status.Active
	}
	aliceBase, bobBase := base(aliceApp, alice), base(bobApp, bob)

	checkView := func(app shape.Service, who shape.Caller, rev, heading string) {
		t.Helper()
		got, err := app.Status(ctx, who)
		if err != nil || got.Active != rev {
			t.Fatalf("%s active = %s, want %s: %v", who.Principal, got.Active, rev, err)
		}
		dir, err := src.Preview(app.Options.Home, app.App.Name, who.Principal, got.Active)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(dir, todayView))
		if err != nil {
			t.Fatal(err)
		}
		var settings struct{ Links []struct{ Label, URL string } }
		if err := json.Unmarshal(raw, &settings); err != nil {
			t.Fatal(err)
		}
		if heading == "" {
			if len(settings.Links) != 4 || settings.Links[0].Label != "All apps" {
				t.Fatalf("expected original links, got %+v", settings.Links)
			}
		} else if len(settings.Links) != 1 || settings.Links[0].Label != heading || settings.Links[0].URL != "https://example.invalid/morning" {
			t.Fatalf("expected shaped link for %q, got %+v", heading, settings.Links)
		}
		if got, err := todayHeading(dir); err != nil || got != heading {
			t.Fatalf("%s heading = %q, want %q: %v", who.Principal, got, heading, err)
		}
	}
	cycle := func(app shape.Service, who shape.Caller, upstream, heading string, unchanged func()) string {
		t.Helper()
		t.Setenv("BASHY_HOME", app.Options.Home)
		candidate, err := webconsole.LocalShapeWish(ctx, app.App, who, app.Options, shape.Wish{Request: "Change my Today heading and replace the footer links with my morning link"})
		if err != nil || candidate.Status != shape.Ready {
			t.Fatalf("%s wish: %+v, %v", who.Principal, candidate, err)
		}
		verified, err := app.Verify(ctx, who, candidate.ID)
		if err != nil || verified.Verdict == nil || !verified.Verdict.Pass {
			t.Fatalf("%s verify: %+v, %v", who.Principal, verified, err)
		}
		checkView(app, who, upstream, "")
		unchanged()
		approved, err := app.Approve(ctx, who, candidate.ID)
		if err != nil || approved.Status != shape.Approved {
			t.Fatalf("%s approve: %+v, %v", who.Principal, approved, err)
		}
		checkView(app, who, candidate.Rev, heading)
		unchanged()
		if _, err := app.WebUndo(ctx, who, runner, "restore Today"); err != nil {
			t.Fatal(err)
		}
		checkView(app, who, upstream, "")
		unchanged()
		return candidate.Rev
	}

	revision := cycle(aliceApp, alice, aliceBase, "Alice's morning", func() { checkView(bobApp, bob, bobBase, "") })
	cycle(bobApp, bob, bobBase, "Bob's morning", func() { checkView(aliceApp, alice, aliceBase, "") })

	// Offerings use a shared app checkout on the publishing host. The same
	// principal's private checkout on another host/home continues upstream.
	t.Setenv("BASHY_HOME", aliceHome)
	if _, err := src.Release(aliceHome, "today", revision, alice.Principal, src.ReleaseOptions{Shared: true}); err != nil {
		t.Fatal(err)
	}
	offer, err := src.Offer(aliceHome, "today", revision, alice.Principal, src.OfferOptions{To: []string{bob.Principal}})
	if err != nil {
		t.Fatal(err)
	}
	if offers, err := src.ListOffers(bobHome, "today", bob.Principal); err != nil || len(offers) != 0 {
		t.Fatalf("private home received the host offer: %v, %v", offers, err)
	}
	preview, err := src.Adopt(aliceHome, "today", offer.ID, bob.Principal, src.AdoptOptions{Preview: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := todayHeading(preview.PreviewDir); err != nil || got != "Alice's morning" {
		t.Fatalf("offered heading = %q: %v", got, err)
	}
	checkView(aliceApp, bob, aliceBase, "")
	adopted, err := src.Adopt(aliceHome, "today", offer.ID, bob.Principal, src.AdoptOptions{Runner: runner})
	if err != nil {
		t.Fatal(err)
	}
	checkView(aliceApp, bob, adopted.Revision, "Alice's morning")
	checkView(aliceApp, alice, aliceBase, "")
	checkView(bobApp, bob, bobBase, "")
}
