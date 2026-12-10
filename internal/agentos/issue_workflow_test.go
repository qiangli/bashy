package agentos

import (
	"context"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/contacts/book"
	"github.com/qiangli/yoke/pkg/issue"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/src"
	"github.com/qiangli/yoke/pkg/todo"
)

func isolateIssueWorkflow(t *testing.T) {
	t.Helper()
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("BASHY_TODO_DIR", t.TempDir())
	t.Setenv("BASHY_ASK_DIR", t.TempDir())
	t.Setenv("BASHY_ROOM_DIR", t.TempDir())
	t.Setenv("BASHY_BUS_DIR", t.TempDir())
}

func TestFeedbackIssueRoutesOnce(t *testing.T) {
	isolateIssueWorkflow(t)
	ctx := context.Background()
	store := todo.RepoStore(t.TempDir())
	bug := issue.Issue{Source: "site", Kind: issue.KindBug, Tier: "visitor", Text: "A broken link"}
	first, err := fileAppIssue(ctx, store, "example", bug)
	if err != nil || !first.Created {
		t.Fatalf("file = %+v, %v", first, err)
	}
	again, err := fileAppIssue(ctx, store, "example", bug)
	if err != nil || again.Created || again.Count != 2 || again.ID != first.ID {
		t.Fatalf("repeat = %+v, %v", again, err)
	}
	_, err = issue.File(ctx, store, issue.Issue{
		Source: "console", Kind: "runtime", Text: "Runtime failure", Signature: "example\x00render",
	})
	if err != nil {
		t.Fatal(err)
	}
	requests, err := ask.ListApprovals()
	if err != nil || len(requests) != 2 {
		t.Fatalf("approvals = %+v, %v", requests, err)
	}
	seen := map[string]bool{}
	for _, req := range requests {
		need := req.Approval.Need
		if need == nil || need.App != "example" {
			t.Fatalf("need = %+v", need)
		}
		seen[need.Kind] = true
		switch need.Kind {
		case ask.NeedTriage:
			if need.Urgency != "normal" || !slices.Contains(need.Labels, "visitor") {
				t.Fatalf("triage = %+v", need)
			}
		case ask.NeedInfo:
			if need.Urgency != "urgent" || need.Tier != "runtime" {
				t.Fatalf("runtime notice = %+v", need)
			}
		}
	}
	if !seen[ask.NeedTriage] || !seen[ask.NeedInfo] {
		t.Fatalf("request kinds = %v", seen)
	}
}

func TestSiteIssueIntakeAndReply(t *testing.T) {
	isolateIssueWorkflow(t)
	oldLookup := shapeAppLookup
	t.Cleanup(func() { shapeAppLookup = oldLookup })
	shapeAppLookup = func(name string) (shape.App, error) { return shape.App{Name: name, Owner: "owner@example.test"}, nil }
	sent := 0
	withSiteRequestStubs(t, []book.Recipient{{Target: book.Target{ID: "admin"}}}, nil,
		func(context.Context, string, book.Recipient, string) (string, error) {
			sent++
			return "room", nil
		})
	writeSiteOutpostConfig(t, "http://127.0.0.1:1", false)
	dir := siteQuestionsDir(t, true)
	s := newSiteMCP(context.Background(), "site", dir, true)
	connect := serveSiteHTTP(t, s)
	visitor := connect(func(h http.Header) { stampAudience(h, siteTestKey, "account", "", "v-first", "", "") })
	other := connect(func(h http.Header) { stampAudience(h, siteTestKey, "account", "", "v-other", "", "") })
	store := todo.AppStore(src.Home(), "site") // the app's own issue list
	if _, refusal := callSite(t, visitor, "site_request", map[string]any{"question": "Is this open?", "page": "/"}); refusal != "" {
		t.Fatal(refusal)
	}
	if items, err := store.List(); err != nil || len(items) != 0 {
		t.Fatalf("question filed todos: %v, %v", items, err)
	}
	report := map[string]any{"kind": "bug", "question": "The link is broken", "page": "/"}
	var refs []string
	for range 2 {
		out, refusal := callSite(t, visitor, "site_request", report)
		if refusal != "" || out["filed"] != true {
			t.Fatalf("filed response = %v, %s", out, refusal)
		}
		refs = append(refs, out["request_ref"].(string))
	}
	items, err := store.List()
	if err != nil || len(items) != 1 || sent != 3 {
		t.Fatalf("items=%v messages=%v err=%v", items, sent, err)
	}
	item := items[0]
	if tier, ref := feedbackMetadata(item); tier != "visitor" || ref != refs[0] ||
		item.Kind != issue.KindBug || item.Origin != "feedback:site" || !strings.Contains(item.Body, "seen 2 times") {
		t.Fatalf("bug todo = %+v", item)
	}

	cmd := newTodoCommand()
	cmd.SetArgs([]string{"--app", "site", "resolve", item.ID, "The link now opens."})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, ref := range refs {
		out, refusal := callSite(t, visitor, "site_request_status", map[string]any{"ref": ref})
		if refusal != "" || out["status"] != "done" || out["reply"] != "The link now opens." {
			t.Fatalf("reply = %v, %s", out, refusal)
		}
		if _, refusal := callSite(t, other, "site_request_status", map[string]any{"ref": ref}); refusal == "" {
			t.Fatal("another visitor can read the reply")
		}
	}
	disabled := serveSiteHTTP(t, newSiteMCP(context.Background(), "site", siteQuestionsDir(t, false), true))(nil)
	if _, refusal := callSite(t, disabled, "site_request", report); !strings.Contains(refusal, "does not take visitor questions") {
		t.Fatalf("opt-out = %q", refusal)
	}
	if sent != 3 {
		t.Fatalf("opt-out sent a message: %v", sent)
	}
}

func TestFeedbackIssueCloseSendsInboxReply(t *testing.T) {
	isolateIssueWorkflow(t)
	store := todo.RepoStore(t.TempDir())
	for _, tier := range []string{siteTierMember, siteTierOwner} {
		filed, err := issue.File(context.Background(), store, issue.Issue{
			Source: "cli", Kind: issue.KindFeature, Text: "Request from " + tier, Tier: tier, Reporter: tier + "@example.test",
		})
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if _, err := todo.SetStatus(store, filed.ID, todo.StatusDone); err != nil {
				t.Fatal(err)
			}
		}
	}
	posts, err := bus.Posts()
	if err != nil {
		t.Fatal(err)
	}
	var recipients []string
	for _, p := range posts {
		if p.Topic == "feedback" {
			recipients = append(recipients, p.To)
		}
	}
	if !slices.Equal(recipients, []string{"member@example.test", "owner@example.test"}) {
		t.Fatalf("reply recipients = %v", recipients)
	}
}

func TestStorefrontVisitorFilesIssue(t *testing.T) {
	isolateIssueWorkflow(t)
	dir := filepath.Join("..", "..", "examples", "storefront")
	oldLookup := shapeAppLookup
	t.Cleanup(func() { shapeAppLookup = oldLookup })
	shapeAppLookup = func(name string) (shape.App, error) {
		return shape.App{Name: name, Owner: "owner@example.test"}, nil
	}
	sent := 0
	withSiteRequestStubs(t, []book.Recipient{{Target: book.Target{ID: "admin"}}}, nil,
		func(context.Context, string, book.Recipient, string) (string, error) {
			sent++
			return "room", nil
		})
	writeSiteAppOutpostConfig(t, "storefront", "http://127.0.0.1:1", false)
	connect := serveSiteHTTP(t, newSiteMCP(t.Context(), "storefront", dir, true))
	visitor := connect(nil)
	out, refusal := callSite(t, visitor, "site_request", map[string]any{
		"kind": "feature", "question": "Could you open an hour later on Saturdays?", "page": "/",
	})
	if refusal != "" || out["filed"] != true || sent != 1 {
		t.Fatalf("storefront intake = %v, %q, deliveries = %d", out, refusal, sent)
	}
	items, err := todo.AppStore(src.Home(), "storefront").List()
	if err != nil || len(items) != 1 {
		t.Fatalf("storefront issues = %v, error = %v", items, err)
	}
	if tier, ref := feedbackMetadata(items[0]); tier != "visitor" || ref != out["request_ref"] || items[0].Kind != issue.KindFeature {
		t.Fatalf("storefront issue = %+v", items[0])
	}
}

// A report that comes back after its todo was closed means the fix did not
// hold: it reaches triage again as its own question ("recurred after fix:"),
// so the earlier triage answer is not replayed as a precedent, while a plain
// repeat of an open item adds no request (Sprint 825 L1, routing in ecbca31f).
func TestRecurrenceAfterFixRoutesAgain(t *testing.T) {
	isolateIssueWorkflow(t)
	ctx := context.Background()
	store := todo.RepoStore(t.TempDir())
	bug := issue.Issue{Source: "site", Kind: issue.KindBug, Tier: "visitor", Text: "Checkout button does nothing"}
	first, err := fileAppIssue(ctx, store, "example", bug)
	if err != nil || !first.Created {
		t.Fatalf("file = %+v, %v", first, err)
	}
	if _, err := fileAppIssue(ctx, store, "example", bug); err != nil {
		t.Fatal(err)
	}
	triageTitles := func() []string {
		t.Helper()
		requests, err := ask.ListApprovals()
		if err != nil {
			t.Fatal(err)
		}
		var titles []string
		for _, req := range requests {
			if need := req.Approval.Need; need != nil && need.Kind == ask.NeedTriage {
				titles = append(titles, need.Title)
			}
		}
		return titles
	}
	if titles := triageTitles(); len(titles) != 1 {
		t.Fatalf("after a repeat of an open item: triage requests %q, want 1", titles)
	}

	item, err := store.Resolve(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	item.Status = "done"
	if _, err := store.Save(item); err != nil {
		t.Fatal(err)
	}
	again, err := fileAppIssue(ctx, store, "example", bug)
	if err != nil || !again.Reopened {
		t.Fatalf("recurrence = %+v, %v; want Reopened", again, err)
	}
	titles := triageTitles()
	if len(titles) != 2 || !slices.ContainsFunc(titles, func(s string) bool { return strings.Contains(s, "recurred after fix: ") }) {
		t.Fatalf("after recurrence: triage requests %q; want a second one titled recurred after fix", titles)
	}
}
