package agentos

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/principal"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/shape/appserver"
	shapegate "github.com/qiangli/yoke/pkg/shape/gate"
	"github.com/qiangli/yoke/pkg/shape/state"
	"github.com/qiangli/yoke/pkg/shape/verify"
	"github.com/qiangli/yoke/pkg/src"
)

type dbForwardFixture struct {
	home   string
	app    fleet.App
	v0     string
	vMig   string
	vUI    string
	owner  string
	runner verify.Runner
}

func newDBForwardFixture(t *testing.T) dbForwardFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses POSIX shell checks")
	}
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_SHAPE_RUNNER", "/bin/sh")
	runner := verify.TrustedRunner{Bin: "/bin/sh", Effects: []string{"read"}}

	cat := fleet.New(fleet.WithRoot(filepath.Join(home, "registry")), fleet.WithoutCloudOverlay())
	app, err := fleet.NewBlankShapedApp(cat, fleet.App{Name: "site", Label: "Site"})
	if err != nil {
		t.Fatal(err)
	}
	repo, err := gogit.PlainOpen(app.Source)
	if err != nil {
		t.Fatal(err)
	}
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	v0 := head.Hash().String()

	work := t.TempDir()
	if _, err := gogit.PlainClone(work, false, &gogit.CloneOptions{URL: app.Source}); err != nil {
		t.Fatal(err)
	}
	wrepo, err := gogit.PlainOpen(work)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := wrepo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	writeAndCommit := func(rel, body, msg string) string {
		t.Helper()
		full := filepath.Join(work, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := wt.Add(rel); err != nil {
			t.Fatal(err)
		}
		h, err := wt.Commit(msg, &gogit.CommitOptions{
			Author: &object.Signature{Name: "fixture", Email: "fixture@example.invalid", When: time.Now()},
		})
		if err != nil {
			t.Fatal(err)
		}
		return h.String()
	}
	vMig := writeAndCommit("migrations/001_init.sql", "create table notes (id int);\n", "add notes table")
	vUI := writeAndCommit("public/index.html", "<!doctype html><title>Site</title><h1>Updated</h1>\n", "update title")

	srepo, err := gogit.PlainOpen(app.Source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srepo.CreateRemote(&config.RemoteConfig{Name: "seed", URLs: []string{work}}); err != nil {
		t.Fatal(err)
	}
	if err := srepo.Fetch(&gogit.FetchOptions{RemoteName: "seed", RefSpecs: []config.RefSpec{"+refs/heads/*:refs/remotes/seed/*"}}); err != nil && err != gogit.NoErrAlreadyUpToDate {
		t.Fatal(err)
	}

	const owner = "owner@example.com"

	oldLookup, oldOptions, oldActor := shapeAppLookup, shapeServiceOptions, shapeAuthoredActor
	t.Cleanup(func() {
		shapeAppLookup = oldLookup
		shapeServiceOptions = oldOptions
		shapeAuthoredActor = oldActor
	})
	shapeAppLookup = func(name string) (shape.App, error) {
		if name != app.Name {
			return shape.App{}, os.ErrNotExist
		}
		return shape.App{Name: app.Name, SourceDir: app.Source, Owner: owner}, nil
	}
	shapeServiceOptions = func(string) shape.Options {
		opts := shape.ProductionOptions(home)
		opts.Verifier = shape.ProductionVerifier{Home: home, Runner: runner}
		return opts
	}
	shapeAuthoredActor = func(string) (string, error) { return "owner-agent", nil }

	return dbForwardFixture{
		home: home, app: app, v0: v0, vMig: vMig, vUI: vUI, owner: owner, runner: runner,
	}
}

func (f dbForwardFixture) activateFor(t *testing.T, principal, base, rev, req string) {
	t.Helper()
	repo, err := gogit.PlainOpen(f.app.Source)
	if err != nil {
		t.Fatal(err)
	}
	ref := plumbing.NewBranchReferenceName("tmp-verify")
	if err := repo.Storer.SetReference(plumbing.NewHashReference(ref, plumbing.NewHash(rev))); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Storer.RemoveReference(ref) }()

	proof, err := verify.Run(context.Background(), verify.Options{
		Home: f.home, RepoDir: f.app.Source, BaseSHA: base, CandidateSHA: rev, Principal: principal, Runner: f.runner,
	})
	if err != nil || !proof.Passed() {
		t.Fatalf("verify %s: %v %+v", req, err, proof.Record)
	}
	// The person's acceptance, as the shape service records it.
	var accepted *state.DatabaseAcceptance
	if d, _ := verify.DiffMigrations(f.app.Source, base, rev); d.Any() {
		accepted = &state.DatabaseAcceptance{Rev: rev, Files: d.All(), By: principal}
	}
	if _, err := src.Activate(f.home, f.app.Name, rev, principal, src.ActivateOptions{
		ExpectedBase: base, Request: req, Gate: shapegate.New(f.home, proof.Path), Accepted: accepted,
	}); err != nil {
		t.Fatalf("activate %s: %v", req, err)
	}
}

func (f dbForwardFixture) activate(t *testing.T, base, rev, req string) {
	f.activateFor(t, f.owner, base, rev, req)
}

func (f dbForwardFixture) readStateFor(t *testing.T, principal string) state.State {
	t.Helper()
	s, err := state.OpenAt(f.home, f.app.Name, principal)
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func (f dbForwardFixture) readState(t *testing.T) state.State {
	return f.readStateFor(t, f.owner)
}

func (f dbForwardFixture) historyTipFor(t *testing.T, principal string) string {
	t.Helper()
	h, err := src.History(f.home, f.app.Name, principal)
	if err != nil {
		t.Fatal(err)
	}
	return h.Tip
}

func (f dbForwardFixture) historyTip(t *testing.T) string {
	return f.historyTipFor(t, f.owner)
}

func TestShapeUndoAcrossDatabaseChangeRefused(t *testing.T) {
	f := newDBForwardFixture(t)
	f.activate(t, f.v0, f.vMig, "Add notes table")
	tipBefore := f.historyTip(t)

	cmd := bashyShapeCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"undo", f.app.Name, "--user", f.owner, "--json"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "Add notes table") || !strings.Contains(err.Error(), "migrations/001_init.sql") || !strings.Contains(err.Error(), "forward") {
		t.Fatalf("shape undo across DB change err = %v", err)
	}
	if st := f.readState(t); st.ActiveRevision != f.vMig || st.LastKnownGood != f.v0 {
		t.Fatalf("state changed after refused shape undo: %+v", st)
	}
	if tipAfter := f.historyTip(t); tipAfter != tipBefore {
		t.Fatalf("history tip changed after refused shape undo: %s -> %s", tipBefore, tipAfter)
	}
}

func TestShapeRestoreAcrossDatabaseChangeRefused(t *testing.T) {
	f := newDBForwardFixture(t)
	f.activate(t, f.v0, f.vMig, "Add notes table")
	tipBefore := f.historyTip(t)

	cmd := bashyShapeCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"restore", f.app.Name, f.v0, "--user", f.owner, "--json"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "Add notes table") || !strings.Contains(err.Error(), "migrations/001_init.sql") || !strings.Contains(err.Error(), "forward") {
		t.Fatalf("shape restore across DB change err = %v", err)
	}
	if st := f.readState(t); st.ActiveRevision != f.vMig || st.LastKnownGood != f.v0 {
		t.Fatalf("state changed after refused shape restore: %+v", st)
	}
	if tipAfter := f.historyTip(t); tipAfter != tipBefore {
		t.Fatalf("history tip changed after refused shape restore: %s -> %s", tipBefore, tipAfter)
	}
}

func TestShapeUndoNonDatabaseChangeAfterMigrationWorks(t *testing.T) {
	f := newDBForwardFixture(t)
	f.activate(t, f.v0, f.vMig, "Add notes table")
	f.activate(t, f.vMig, f.vUI, "Update title")

	cmd := bashyShapeCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"undo", f.app.Name, "--user", f.owner, "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("shape undo non-DB change after migration failed: %v", err)
	}
	if st := f.readState(t); st.ActiveRevision != f.vMig {
		t.Fatalf("after non-DB shape undo: active=%s, want %s", st.ActiveRevision, f.vMig)
	}
}

func TestSiteMCPShapeUndoAcrossDatabaseChangeRefused(t *testing.T) {
	f := newDBForwardFixture(t)
	writeSiteOutpostConfig(t, "http://127.0.0.1:1", false)
	f.activateFor(t, siteTestHostOwner, f.v0, f.vMig, "Add notes table")
	tipBefore := f.historyTipFor(t, siteTestHostOwner)

	connect := serveSiteHTTP(t, newSiteMCP(context.Background(), f.app.Name, "", true))
	cs := connect(func(h http.Header) {
		stamp(h, siteTestKey, "owner", f.owner, "")
	})
	_, refusal := callSite(t, cs, "shape_undo", nil)
	if !strings.Contains(refusal, "Add notes table") || !strings.Contains(refusal, "migrations/001_init.sql") || !strings.Contains(refusal, "forward") {
		t.Fatalf("site MCP shape_undo refusal = %q", refusal)
	}
	if st := f.readStateFor(t, siteTestHostOwner); st.ActiveRevision != f.vMig || st.LastKnownGood != f.v0 {
		t.Fatalf("state changed after refused site MCP shape_undo: %+v", st)
	}
	if tipAfter := f.historyTipFor(t, siteTestHostOwner); tipAfter != tipBefore {
		t.Fatalf("history tip changed after refused site MCP shape_undo: %s -> %s", tipBefore, tipAfter)
	}
}

func TestDatabaseChangeAcceptanceWhoMayAccept(t *testing.T) {
	f := newDBForwardFixture(t)
	// Configure shaped.json with approve scope for approvers circle.
	work := t.TempDir()
	if _, err := gogit.PlainClone(work, false, &gogit.CloneOptions{URL: f.app.Source}); err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(filepath.Join(work, ".git"))
	if err := os.MkdirAll(filepath.Join(work, "drizzle"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "drizzle", "0000_init.sql"), []byte("create table t (id int);\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "shaped.json"), []byte(`{"scopes":{"approve":{"circles":["approvers"]},"shape":{"circles":["shapers"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := shape.Service{
		App: shape.App{
			Name:      f.app.Name,
			SourceDir: f.app.Source,
			Owner:     f.owner,
			Scopes: &appserver.Scopes{
				Approve: &appserver.Audience{Circles: []string{"approvers"}},
				Shape:   &appserver.Audience{Circles: []string{"shapers"}},
			},
		},
		Options: shapeServiceOptions(f.home),
	}
	ownerCaller := shape.Caller{Principal: f.owner, Actor: "owner", RepresentedUser: f.owner, Tier: "owner"}
	cand, err := svc.Import(context.Background(), ownerCaller, shape.Wish{Request: "Add drizzle migration"}, work)
	if err != nil {
		t.Fatal(err)
	}

	// Ensure CLI caller identity seam is restored.
	oldIdent := shapeCallerIdentity
	t.Cleanup(func() { shapeCallerIdentity = oldIdent })

	// 1. Agent session by itself running `bashy shape accept-db` is refused.
	shapeCallerIdentity = func() principal.CallerIdentity {
		return principal.CallerIdentity{Agent: "claude-opus"}
	}
	cmd := bashyShapeCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"accept-db", f.app.Name, cand.ID, "--user", f.owner})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "agent cannot accept") {
		t.Fatalf("agent CLI accept-db err = %v", err)
	}

	// 2. Member without approve scope is refused.
	shaper := shape.Caller{Principal: "shaper@example.com", Actor: "shaper", Tier: "member", Circle: "shapers"}
	if _, err := svc.AcceptDatabaseChange(context.Background(), shaper, cand.ID); err == nil || !strings.Contains(err.Error(), "approve scope") {
		t.Fatalf("shaper without approve scope accept-db err = %v", err)
	}

	// 3. Human with approve scope (not an agent) is allowed to accept.
	approver := shape.Caller{Principal: "approver@example.com", Actor: "approver", Tier: "member", Circle: "approvers"}
	if got, err := svc.AcceptDatabaseChange(context.Background(), approver, cand.ID); err != nil || got.DatabaseAcceptance == nil || got.DatabaseAcceptance.By != "approver" {
		t.Fatalf("approve-scoped person accept-db = %+v, err=%v", got, err)
	}

	// 4. Owner human (CLI with non-agent CallerIdentity) can also accept a fresh candidate and approve it.
	cand2, err := svc.Import(context.Background(), ownerCaller, shape.Wish{Request: "Add drizzle migration 2"}, work)
	if err != nil {
		t.Fatal(err)
	}
	shapeCallerIdentity = func() principal.CallerIdentity {
		return principal.CallerIdentity{Person: "owner"}
	}
	cmd2 := bashyShapeCmd()
	cmd2.SetOut(&bytes.Buffer{})
	cmd2.SetErr(&bytes.Buffer{})
	cmd2.SetArgs([]string{"accept-db", f.app.Name, cand2.ID, "--user", f.owner, "--json"})
	if err := cmd2.Execute(); err != nil {
		t.Fatalf("human owner CLI accept-db err = %v", err)
	}
	approved, err := svc.Approve(context.Background(), ownerCaller, cand2.ID)
	if err != nil || approved.Status != shape.Approved || approved.DatabaseChange == nil || !strings.Contains(approved.DatabaseChange.Message, "npx drizzle-kit migrate") {
		t.Fatalf("owner approve after accept-db = %+v, err=%v", approved, err)
	}

	// 5. Remote accept-db succeeds when CallerIdentity is a human (non-agent).
	remoteSeen := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remoteSeen = true
		if r.URL.Path != "/api/shape/site/candidates/c-rem/accept-db" {
			t.Fatalf("unexpected remote path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"c-rem","status":"ready"}`))
	}))
	defer srv.Close()
	cookie := filepath.Join(t.TempDir(), "cookie")
	if err := os.WriteFile(cookie, []byte("synthetic-human-session"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmdRemote := bashyShapeCmd()
	cmdRemote.SetOut(&bytes.Buffer{})
	cmdRemote.SetErr(&bytes.Buffer{})
	cmdRemote.SetArgs([]string{"--remote", srv.URL, "--cookie-file", cookie, "accept-db", "site", "c-rem"})
	if err := cmdRemote.Execute(); err != nil || !remoteSeen {
		t.Fatalf("human remote accept-db err=%v seen=%v", err, remoteSeen)
	}
}
