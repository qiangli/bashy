package agentos

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/social"
	"github.com/qiangli/yoke/pkg/social/profilepage"
)

type profilePageDelegate func(context.Context, shape.DelegateRequest) (shape.DelegateResult, error)

func (f profilePageDelegate) Delegate(ctx context.Context, r shape.DelegateRequest) (shape.DelegateResult, error) {
	return f(ctx, r)
}

func TestShapeProfilePageCLI(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	source := filepath.Join(home, "src", "local", "profile-retail")
	repo, err := gogit.PlainInitWithOptions(source, &gogit.PlainInitOptions{InitOptions: gogit.InitOptions{
		DefaultBranch: plumbing.NewBranchReferenceName("pristine"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	layout, err := os.ReadFile(filepath.Join("..", "..", "examples", "shaping", "profile-page", profilepage.LayoutFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, profilepage.LayoutFile), layout, 0600); err != nil {
		t.Fatal(err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worktree.Add(profilepage.LayoutFile); err != nil {
		t.Fatal(err)
	}
	if _, err := worktree.Commit("profile page fixture", &gogit.CommitOptions{Author: &object.Signature{
		Name: "Fixture", Email: "fixture@example.invalid", When: time.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	hub := cloudboxfake.New(t)
	token := hub.AddOwner("owner@example.invalid")
	hub.SeedProfile("owner@example.invalid", social.Profile{ID: "business", Visibility: "public", Cards: map[string]social.Card{
		"repair-retail": {DisplayName: "Repair retail", Emails: []string{"retail@example.invalid"}},
		"nordic-region": {DisplayName: "Nordic sentinel"}, "home-repair": {DisplayName: "Home sentinel"},
	}})
	client := &social.Client{BaseURL: hub.URL(), Token: token}
	oldLookup, oldOptions, oldRoot := shapeAppLookup, shapeServiceOptions, shapeTrackingRoot
	t.Cleanup(func() { shapeAppLookup, shapeServiceOptions, shapeTrackingRoot = oldLookup, oldOptions, oldRoot })
	shapeAppLookup = func(name string) (shape.App, error) {
		return shape.App{Name: name, SourceDir: source, Shaping: &fleet.AppShaping{
			ProfilePage: &fleet.ProfilePageBinding{ProfileID: "business", Circle: "repair-retail", Owner: "owner"},
		}}, nil
	}
	shapeServiceOptions = func(string) shape.Options {
		return shape.Options{Home: home,
			ProfileDoor: func() (shape.ProfileDoor, string, error) { return client, "paired-host", nil },
			Delegate: profilePageDelegate(func(_ context.Context, r shape.DelegateRequest) (shape.DelegateResult, error) {
				if !strings.Contains(r.Task, "Repair retail") || strings.Contains(r.Task, "Nordic sentinel") ||
					strings.Contains(r.Task, "Home sentinel") || strings.Contains(r.Task, token) {
					t.Fatal("the shaping agent did not receive only the bound card")
				}
				return shape.DelegateResult{}, os.WriteFile(filepath.Join(r.Dir, profilepage.LayoutFile),
					[]byte("headings: {contact: Retail inquiries}\n"), 0600)
			}),
		}
	}
	shapeTrackingRoot = func(string) (string, error) { return filepath.Join(home, "tracking"), nil }
	req := shapeCLIRequest{Verb: "wish", App: "profile-retail", User: "owner", Actor: "owner", Request: "Use Retail inquiries"}
	execute := func() any {
		t.Helper()
		res, err := executeShapeCLI(ctx, req)
		if err != nil {
			t.Fatalf("%s failed: %v", req.Verb, err)
		}
		output, _ := json.Marshal(res)
		if strings.Contains(string(output), token) {
			t.Fatal("shape command output exposed the credential")
		}
		return res
	}
	candidate := execute().(shape.Candidate)
	req.ID, req.Verb = candidate.ID, "verify"
	if c := execute().(shape.Candidate); c.Verdict == nil || !c.Verdict.Pass {
		t.Fatal("shape verify did not pass")
	}
	req.Verb, req.Console = "preview", "https://console.example.invalid"
	if preview := execute().(map[string]any); !strings.Contains(preview["url"].(string), candidate.ID) {
		t.Fatal("shape preview did not return the authenticated preview URL")
	}
	req.Verb = "approve"
	approval := execute().(shape.Candidate)
	if approval.Publication == nil || approval.Publication.Reference == nil {
		t.Fatal("shape approve did not publish")
	}
	p, err := client.GetSelf(ctx)
	if err != nil || p.Variants["repair-retail"].Current != *approval.Publication.Reference || len(p.Variants) != 1 {
		t.Fatal("owner wire did not retain the exact circle reference")
	}
	req.ID, req.Verb = "", "undo"
	if undo := execute().(*shape.Publication); undo.Status != "published" || undo.Reference != nil {
		t.Fatal("shape undo did not restore the default")
	}
}

func TestShapeRemotePreviewUsesAuthenticatedCandidate(t *testing.T) {
	const candidate = "0123456789abcdef"
	const session = "synthetic-preview-session"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("bashy_console")
		if err != nil || cookie.Value != session || r.Method != http.MethodGet ||
			r.URL.Path != "/console/api/shape/profile-retail/candidates/"+candidate {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(shape.Candidate{App: "profile-retail", ID: candidate,
			Principal: "owner", Status: shape.Verified, Rev: strings.Repeat("a", 40)})
	}))
	defer server.Close()
	cookie := filepath.Join(t.TempDir(), "session")
	if err := os.WriteFile(cookie, []byte(session), 0600); err != nil {
		t.Fatal(err)
	}
	res, err := executeShapeRemote(context.Background(), shapeCLIRequest{
		Remote: server.URL + "/console", CookieFile: cookie, App: "profile-retail", Verb: "preview", ID: candidate,
	})
	if err != nil {
		t.Fatal(err)
	}
	preview, ok := res.(map[string]any)
	if !ok || preview["url"] != server.URL+"/console/shape/profile-retail/preview/"+candidate+"/" {
		t.Fatal("incorrect preview URL")
	}
}
