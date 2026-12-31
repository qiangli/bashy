package agentos

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/hostauth"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/webconsole"
	"github.com/qiangli/yoke/pkg/websession"
)

// The phone's actual pairing, scope, revocation and concurrent answer cases
// run in webconsole.TestStewardPhoneIntegration. Here the webconsole passes
// the answer to the actual host, with only status and the launcher replaced.
func TestStewardAskOwnerDecision(t *testing.T) {
	for _, tc := range []string{"signed out", "other person", "agent", "assistant", "delegate", "mail", "free text", "rule", "caller assertion", "agent chat event", "CLI settlement", "restart after settlement"} {
		t.Run(tc, func(t *testing.T) { checkStewardRefusal(t, tc) })
	}
}
func TestStewardAskNoChange(t *testing.T) {
	for _, tc := range []string{"no", "other option", "no stored answer", "stale epoch", "changed binding", "wrong member", "claim on held seat", "interrupted start"} {
		t.Run(tc, func(t *testing.T) { checkStewardRefusal(t, tc) })
	}
}
func TestStewardAskStartOnce(t *testing.T) {
	t.Run("signed-in page and redelivery", TestStewardAskPageRoundTrip)
	t.Run("private host and service configuration", TestConditionalStewardHostRoomConfig)
	t.Run("expiry, binding, action and once-only grant", TestStewardConditionalClaim)
}
func checkStewardRefusal(t *testing.T, tc string) {
	t.Helper()
	isolatedStewardFleet(t)
	dir := hermeticStewardEnv(t)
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
	observed := before.Authority
	binding := selection.Chosen.Binding
	switch tc {
	case "stale epoch":
		observed.Epoch++
	case "changed binding":
		binding = "changed"
	case "claim on held seat":
		observed.Vacant = false
	case "wrong member":
		stubStewardLaunch(t, "different")
	case "interrupted start":
		preflightStewardAgent = func(string, *stewardSession, stewardStartOptions) error { return context.Canceled }
	}
	oldHost := meet.StewardHost
	meet.StewardHost = pageStewardHost{status: meet.StewardStatus{Authority: &observed, Bindings: map[string]string{member: binding}}}
	t.Cleanup(func() { meet.StewardHost = oldHost })
	id := pending[0].ID
	if tc == "CLI settlement" || tc == "restart after settlement" {
		if _, err := ask.Decide(id, ask.Decision{Verdict: ask.VerdictAllow}, ask.DecideOpts{Via: ask.ViaHuman, Caller: ask.Caller{Human: owner}}); err != nil {
			t.Fatal(err)
		}
	}
	sessions := websession.NewStore(time.Hour, nil)
	handler, closeHandler, err := webconsole.Handler(webconsole.Options{Ctx: t.Context(), RequireLogin: true, Sessions: sessions})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closeHandler() })
	body := `{"verdict":"allow","option":"allow"}`
	subject := owner
	switch tc {
	case "no":
		body = `{"verdict":"deny","option":"deny"}`
	case "other option":
		body = `{"verdict":"allow","option":"deny"}`
	case "other person", "agent", "assistant", "delegate":
		subject = "fixture-" + tc
	case "signed out":
		subject = ""
	case "caller assertion", "mail", "free text", "rule", "agent chat event":
		subject = ""
		body = `{"verdict":"allow","by":"owner","via":"` + tc + `","reason":"yes"}`
	}
	if tc != "no stored answer" && tc != "CLI settlement" {
		req := httptest.NewRequest(http.MethodPost, "/api/sprint/needs/"+id, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:5555"
		req.Host = "localhost"
		req.Header.Set("Content-Type", "application/json")
		if subject != "" {
			token, err := sessions.Mint(subject)
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(&http.Cookie{Name: "bashy_console", Value: token})
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if (rec.Code == 200) != (tc == "no") {
			t.Fatalf("unexpected response %d %s", rec.Code, rec.Body.String())
		}
		if tc == "stale epoch" && !strings.Contains(rec.Body.String(), "epoch") {
			t.Fatal("missing changed epoch reason")
		}
	}
	after, err := store.Status(time.Now())
	if err != nil || *spawned != 0 || after.Authority.Epoch != before.Authority.Epoch || !after.Authority.Vacant {
		t.Fatalf("state changed %+v spawned %d err %v", after.Authority, *spawned, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "rooms.json")); !os.IsNotExist(err) {
		t.Fatalf("unexpected config write, stat %v", err)
	}
}
