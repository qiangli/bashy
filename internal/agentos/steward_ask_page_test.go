package agentos

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/hostauth"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/steward"
	"github.com/qiangli/yoke/pkg/webconsole"
	"github.com/qiangli/yoke/pkg/websession"
)

type pageStewardHost struct {
	execStewardHost
	status meet.StewardStatus
}

func (h pageStewardHost) Status(context.Context) (meet.StewardStatus, error) { return h.status, nil }

func TestStewardAskPageRoundTrip(t *testing.T) {
	isolatedStewardFleet(t)
	hermeticStewardEnv(t)
	privateStewardRegistry(t)
	t.Setenv("BASHY_ASK_DIR", t.TempDir())
	t.Setenv(ask.PersonProofEnv, "none")
	owner, err := hostauth.CurrentUser()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_PRINCIPAL", owner)
	t.Setenv("USER", owner)
	const member = "test-candidate"
	spawned := stubStewardLaunch(t, member)
	store, err := openHostStewardStore()
	if err != nil {
		t.Fatal(err)
	}
	before, err := store.Status(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	selection, err := selectHostStewardAgent(member, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	cmd := newStewardStartCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--agent", member, "--ask"})
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	pending, err := ask.PendingNeeds()
	if err != nil || len(pending) != 1 || *spawned != 0 {
		t.Fatalf("filing: requests=%d launches=%d err=%v", len(pending), *spawned, err)
	}
	oldHost := meet.StewardHost
	meet.StewardHost = pageStewardHost{status: meet.StewardStatus{Authority: &before.Authority, Bindings: map[string]string{member: selection.Chosen.Binding}}}
	t.Cleanup(func() { meet.StewardHost = oldHost })
	sessions := websession.NewStore(time.Hour, []byte("test-key-test-key-test-key-32byt"))
	handler, closeHandler, err := webconsole.Handler(webconsole.Options{Ctx: t.Context(), RequireLogin: true, Sessions: sessions})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closeHandler() })
	token, err := sessions.Mint(owner)
	if err != nil {
		t.Fatal(err)
	}
	auditID, ok := sessions.AuditID(token)
	if !ok || auditID == "" {
		t.Fatal("missing session audit ID")
	}
	for i, want := range []int{http.StatusOK, http.StatusConflict} {
		req := httptest.NewRequest(http.MethodPost, "/api/sprint/needs/"+pending[0].ID, strings.NewReader(`{"verdict":"allow","option":"allow"}`))
		req.RemoteAddr = "127.0.0.1:5555"
		req.Host = "localhost"
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "bashy_console", Value: token})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("delivery %d: status=%d want=%d body=%s", i+1, rec.Code, want, rec.Body.String())
		}
	}
	after, err := store.Status(time.Now())
	if err != nil || after.Authority.Vacant || after.Authority.Epoch != before.Authority.Epoch+1 || *spawned != 1 {
		t.Fatalf("authority=%+v launches=%d err=%v", after.Authority, *spawned, err)
	}
	agent, err := configuredStewardAgent()
	if err != nil || agent != member {
		t.Fatalf("configured agent=%q err=%v", agent, err)
	}
	replay, err := store.Replay()
	if err != nil {
		t.Fatal(err)
	}
	grants := 0
	for _, entry := range replay.Entries {
		if entry.Authz == nil || entry.Authz.Action != steward.ActionClaim {
			continue
		}
		grants++
		a := entry.Authz.Attestation
		if a == nil || a.Channel != "page-sign-in:"+auditID || !strings.Contains(a.Why, pending[0].ID) {
			t.Errorf("grant missing request or exact sign-in audit ID: %+v", entry.Authz)
		}
	}
	if grants != 1 {
		t.Errorf("got %d claim grants, want 1", grants)
	}
}
