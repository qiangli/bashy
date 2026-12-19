package startergate

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/qiangli/bashy/tests/starter-gate-e2e/recipe"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/social/card"
)

const packFile = "public/data.json"

// The offline assistant's only output is a hand-made workspace. Application,
// candidate, signing, approval, discovery and copying use the built commands.
func trackerWorkspace(t *testing.T, effects string) string {
	dir := t.TempDir()
	for path, body := range map[string]string{
		"public/index.html": `<!doctype html><title>Tracker</title><main></main><script>fetch("data.json").then(r=>r.json()).then(d=>document.querySelector("main").textContent=d.need+" — "+d.stage)</script>`,
		"contract.bsh":      fmt.Sprintf("@effects(%q)\n", effects),
		"checks/data.bsh":   "test -s public/index.html && test -s public/data.json\n",
	} {
		dest := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func (g *gate) publishedJourney(t *testing.T) {
	var pro string
	if !g.step("build", func(t *testing.T) {
		g.buildTools(t, []string{"profile", "group", "todo", "member", "share"}, false)
		bin := filepath.Join(g.bin, "professional")
		build := exec.CommandContext(g.ctx, provisionedBashy(t), "go", "build", "-buildvcs=false", "-o", bin, "./cmd/server")
		build.Dir = filepath.Join(g.root, "examples", "professional")
		build.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "CGO_ENABLED=0")
		g.must(t, "build professional starter", capture(build, nil))
		addr := freeVisitorAddress(t)
		server := exec.CommandContext(g.ctx, bin, "-addr", addr, "-data", filepath.Join(g.scratch, "bookings"))
		server.Dir, server.Env = g.scratch, systemEnv()
		g.visitorProcess(t, "professional", server, addr)
		pro = "http://" + addr
	}) {
		return
	}

	g.evidence.Decisions["published"] = "Paired fixture accounts, independent issuer, loopback Git host, hosted membership and report stand-ins, timed alias access. Terms in signed data, teamspace applications and professional bookings. No live transactions."
	// Directory policy belongs to the hosted service. Stand in for a reviewed
	// report by withdrawing the exact listing, never by mutating a copy.
	fake := cloudboxfake.New(t)
	var removed sync.Map
	next := fake.Master.Config.Handler
	fake.Master.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path, ok := strings.CutSuffix(r.URL.Path, "/report"); ok && r.Method == "POST" && strings.HasPrefix(path, card.DirectoryPath+"/") && r.FormValue("reason") != "" {
			removed.Store(path, true)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "withdrawn"})
			return
		}
		if _, ok := removed.Load(r.URL.Path); ok && r.Method == "GET" {
			http.Error(w, "Listing withdrawn after report", http.StatusGone)
			return
		}
		if r.Method == "GET" && r.URL.Path == card.DirectoryPath && r.URL.Query().Has("need") {
			response := httptest.NewRecorder()
			next.ServeHTTP(response, r)
			var found []card.SignedListing
			if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &found) != nil {
				http.Error(w, "directory search failed", 500)
				return
			}
			listed := found[:0]
			for _, entry := range found {
				if _, gone := removed.Load(strings.TrimPrefix(entry.Source, fake.URL())); !gone {
					listed = append(listed, entry)
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(listed)
			return
		}
		next.ServeHTTP(w, r)
	})
	a, b := party{Seat: "a", Login: "maker"}, party{Seat: "b", Login: "buyer"}
	for _, p := range []party{a, b} {
		g.owners[p.Seat] = seedOwner(fake, p.Seat)
		g.setupOwner(t, p.Seat, fake.URL())
	}
	invoke := func(p party, args ...string) result {
		ctx, cancel := context.WithTimeout(g.ctx, 2*time.Minute)
		defer cancel()
		o := g.owners[p.Seat]
		env := []string{"BASHY_PRINCIPAL=" + o.name, "BASHY_APP_OPERATOR=" + o.Email, "GOWORK=off", "GOPROXY=off"}
		return unattended(capture(g.command(ctx, p.Seat, env, args...), nil))
	}
	run := func(t *testing.T, p party, args ...string) string {
		t.Helper()
		return g.must(t, strings.Join(args[:2], " "), invoke(p, args...))
	}
	approve := func(t *testing.T, p party, app, dir, wish string) shape.Candidate {
		t.Helper()
		var c, approved shape.Candidate
		raw := run(t, p, "shape", "wish", app, wish, "--from", dir, "--json")
		if json.Unmarshal([]byte(raw), &c) != nil || c.Status != shape.Ready || c.ID == "" {
			t.Fatalf("candidate: %s", raw)
		}
		raw = run(t, p, "shape", "approve", app, c.ID, "--json")
		if json.Unmarshal([]byte(raw), &approved) != nil || approved.Status != shape.Approved || approved.ID != c.ID || approved.Rev == "" {
			t.Fatalf("approval: %s", raw)
		}
		return approved
	}
	var gets atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "" {
			http.Error(w, "anonymous reads only", 403)
			return
		}
		gets.Add(1)
		http.FileServer(http.Dir(filepath.Join(g.scratch, "packs"))).ServeHTTP(w, r)
	}))
	t.Cleanup(host.Close)
	publish := func(t *testing.T, p party, app, dir, need, stage, step string) card.SignedListing {
		t.Helper()
		writeJSON(t, filepath.Join(dir, packFile), map[string]string{"need": need, "stage": stage, "license": "MIT", "consult": pro})
		candidate := approve(t, p, app, dir, "Publish "+need+" — "+stage)
		tag := app + "/" + step
		g.evidence.Commits[tag] = candidate.Rev
		g.evidence.Decisions[tag] = candidate.ID
		dest := filepath.Join(g.scratch, "packs", candidate.Rev+".json")
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			t.Fatal(err)
		}
		copyFile(t, g, filepath.Join(dir, packFile), dest, 0600)
		raw := run(t, p, "directory", "publish", "--public", "--app", app, "--approved", candidate.ID, "--pack", packFile, "--pack-url", host.URL+"/"+filepath.Base(dest), "--json")
		var listing card.SignedListing
		if json.Unmarshal([]byte(raw), &listing) != nil || listing.Verify(fake.URL()) != nil || listing.App != app || listing.Person != g.owners[a.Seat].ID {
			t.Fatalf("signed listing: %s", raw)
		}
		return listing
	}
	if !g.step("cold_start", func(t *testing.T) {
		for _, cmd := range [][]string{{"app", "add", "--source", "--type"}, {"shape", "wish", "--from"}, {"directory", "publish", "--app", "--approved", "--pack", "--pack-url", "--public"}} {
			help := run(t, a, cmd[0], cmd[1], "--help")
			for _, flag := range cmd[2:] {
				if !strings.Contains(help, flag) {
					t.Fatalf("missing %s in %s help: %.500s", flag, cmd[:2], help)
				}
			}
		}
		fail := invoke(a, "directory", "publish")
		if fail.err == nil || !strings.Contains(fail.detail(), "--public") || !strings.Contains(fail.detail(), "--app") {
			t.Fatalf("missing recovery instructions: %s", fail.detail())
		}
		dir := trackerWorkspace(t, "read")
		run(t, a, "profile", "card", "set", "--public", "name=Maker", "--json")
		run(t, a, "app", "add", "tracker", "--type", "shaped", "--source", dir)
		listing := publish(t, a, "tracker", dir, "Tracker", "Getting started", "publish")
		g.confirmMemberPublisher(t, fake, a, b, invoke, run)
		run(t, b, "app", "add", "tracker", "--type", "shaped", "--source", listing.Source)
		fake.PairHost(t, g.owners[a.Seat].Token, "studio")
		// The stand-in creates a mutual edge for self-join via the existing
		// invitation wire. No mail is sent. Access uses its owner-scoped ID.
		g.invite(t, b.Seat)
	}) {
		return
	}

	for _, row := range recipe.PublishedApps {
		app := row.App
		dir := trackerWorkspace(t, "read")
		var listing card.SignedListing
		var copyApp fleet.App
		var local, active string
		record := func(t *testing.T, rev string) {
			raw := g.sourceGit(t, copyApp.Source, "show", rev+":records.json")
			if !strings.Contains(raw, row.Record) {
				t.Fatalf("local record lost: %s", raw)
			}
		}
		stages := [len(recipe.PublishedStages)]func(*testing.T){
			func(t *testing.T) {
				run(t, a, "profile", "card", "set", "--public", "name=Maker", "bio="+row.Need, "--json")
				run(t, a, "app", "add", app, "--type", "shaped", "--source", dir)
				listing = publish(t, a, app, dir, row.Need, row.First, "publish")
				run(t, a, "group", "add", app, g.owners[a.Seat].Email)
				run(t, a, "profile", "card", "set", "--group", app, "name="+row.Need)
				run(t, a, "group", "open", app)
			},
			func(t *testing.T) {
				raw := run(t, b, "directory", "search", row.Need, "--master", fake.URL(), "--json")
				if !strings.Contains(raw, listing.Source) || !strings.Contains(raw, row.Need) {
					t.Fatalf("missing listed app: %s", raw)
				}
				email := g.owners[b.Seat].Email
				fake.SetMemberEmailConsent(g.owners[a.Seat].Email, email, false)
				raw = run(t, a, "member", "ls", "--json")
				var members struct {
					Members []struct {
						ID     string
						Mutual bool
					}
				}
				if json.Unmarshal([]byte(raw), &members) != nil || len(members.Members) != 1 || !members.Members[0].Mutual || members.Members[0].ID == "" || strings.Contains(raw, email) {
					t.Fatalf("expected a mutual alias without email: %s", raw)
				}
				alias := members.Members[0].ID
				raw = run(t, a, "share", "add", "studio/"+app, "--alias", alias, "--for", "30d", "--json")
				if !strings.Contains(raw, alias) || strings.Contains(raw, email) || !fake.CanReach(email, "studio", app) {
					t.Fatalf("timed app access missing: %s", raw)
				}
			},
			func(t *testing.T) {
				before := gets.Load()
				run(t, b, "app", "add", app, "--type", "shaped", "--source", listing.Source)
				raw := run(t, b, "app", "show", app, "--json")
				if json.Unmarshal([]byte(raw), &copyApp) != nil || !copyApp.SignatureVerified || copyApp.Upstream != listing.Source || copyApp.VerifiedRevision != g.evidence.Commits[app+"/publish"] || gets.Load() == before {
					t.Fatalf("unverified install: %s", raw)
				}
				ownerDir := t.TempDir()
				if err := shape.CopyWorkspace(copyApp.Source, ownerDir); err != nil {
					t.Fatal(err)
				}
				writeJSON(t, filepath.Join(ownerDir, "records.json"), []string{row.Record})
				local = approve(t, b, app, ownerDir, "Track my own progress").Rev
				record(t, local)
			},
			func(t *testing.T) {
				publish(t, a, app, dir, row.Need, row.Next, "update")
				before := gets.Load()
				raw := run(t, b, "shape", "pull", app, "--json")
				var pull shape.UpstreamPullResult
				if json.Unmarshal([]byte(raw), &pull) != nil || pull.Status != "reapplied" || pull.PreviousRevision != local || pull.Revision == local || pull.UpstreamRevision != g.evidence.Commits[app+"/update"] || gets.Load() == before {
					t.Fatalf("signed update: %s", raw)
				}
				active = pull.Revision
				record(t, active)
				if pack := g.sourceGit(t, copyApp.Source, "show", active+":"+packFile); !strings.Contains(pack, row.Next) || !strings.Contains(pack, pro) || !strings.Contains(pack, "MIT") {
					t.Fatalf("unexpected active pack: %s", pack)
				}
			},
			func(t *testing.T) {
				// The buyer separately opts in to sharing a booking address.
				fake.SetMemberEmailConsent(g.owners[a.Seat].Email, g.owners[b.Seat].Email, true)
				link := "https://niwota.info/teamspace/" + listing.Person + "/" + app
				run(t, b, "group", "apply", link, "-m", row.Wish)
				raw := run(t, a, "group", "candidates", app, "--json")
				var inbox struct {
					Candidates []struct{ Message, Email string }
				}
				if json.Unmarshal([]byte(raw), &inbox) != nil || len(inbox.Candidates) != 1 || inbox.Candidates[0].Message != row.Wish || inbox.Candidates[0].Email != g.owners[b.Seat].Email {
					t.Fatalf("wish did not reach developer: %s", raw)
				}
				bookConsult(t, pro, g.owners[b.Seat].Email, row.Wish)
			},
			func(t *testing.T) {
				// A second development checkout has an explicitly broader base
				// contract. Keep the publisher identity, isolate the app state.
				fresh := party{Seat: "new-" + app}
				old := *g.owners[a.Seat]
				g.owners[fresh.Seat] = &old
				g.setupOwner(t, fresh.Seat, fake.URL())
				home := filepath.Join(old.home, "bashy")
				if err := os.MkdirAll(home, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(g.owners[a.Seat].home, "bashy", "feed"), filepath.Join(home, "feed")); err != nil {
					t.Fatal(err)
				}
				wide := trackerWorkspace(t, "read,net")
				run(t, fresh, "app", "add", app, "--type", "shaped", "--source", wide)
				publish(t, fresh, app, wide, row.Need, "Network sync", "effects")
				r := invoke(b, "shape", "pull", app, "--json")
				var pull shape.UpstreamPullResult
				if r.err == nil || json.Unmarshal([]byte(r.stdout), &pull) != nil || pull.UpstreamRevision != g.evidence.Commits[app+"/effects"] || pull.Revision != active || !strings.Contains(pull.Cause, "upstream adds effects") || !strings.Contains(pull.Cause, "net") {
					t.Fatalf("wider effects not held: %s", r.detail())
				}
				record(t, active)
			},
			func(t *testing.T) {
				var report struct{ Status string }
				requestJSON(t, listing.Source+"/report", url.Values{"reason": {"Unannounced change of permissions"}}, &report)
				found := run(t, b, "directory", "search", row.Need, "--master", fake.URL(), "--json")
				if report.Status != "withdrawn" || strings.Contains(found, listing.Source) {
					t.Fatalf("reported app still listed: %s", found)
				}
				r := invoke(b, "shape", "pull", app, "--json")
				if r.err == nil || !strings.Contains(r.detail(), "410 Gone") {
					t.Fatalf("missing withdrawal notice: %s", r.detail())
				}
				raw := run(t, b, "shape", "status", app, "--json")
				var status shape.Status
				if json.Unmarshal([]byte(raw), &status) != nil || status.Active != active {
					t.Fatalf("unexpected active revision after delist: %s", raw)
				}
				record(t, active)
				address := freeVisitorAddress(t)
				_, port, _ := net.SplitHostPort(address)
				g.visitorProcess(t, app, g.command(g.ctx, b.Seat, []string{"BASHY_SHAPE_UPSTREAM_INTERVAL_SECONDS=3600"}, "app", "serve", "--port", port), address)
				var pack struct{ Need, Stage string }
				requestJSON(t, "http://"+address+"/"+app+"/data.json", nil, &pack)
				if pack.Need != row.Need || pack.Stage != row.Next {
					t.Fatalf("copy stopped working after delist: %+v", pack)
				}
			},
		}
		for i, stage := range recipe.PublishedStages {
			if !g.step(app+"/"+stage, stages[i]) {
				break
			}
		}
	}
}

func requestJSON(t *testing.T, address string, form url.Values, dest any) {
	t.Helper()
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var resp *http.Response
	var err error
	status := http.StatusOK
	if form == nil {
		resp, err = client.Get(address)
	} else {
		resp, err = client.PostForm(address, form)
		status = http.StatusCreated
	}
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != status {
		t.Fatalf("%s: %s", address, resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(dest); err != nil {
		t.Fatal(err)
	}
}

func bookConsult(t *testing.T, pro, contact, wish string) {
	t.Helper()
	var profile struct {
		Slots []string `json:"open_slots"`
		URL   string   `json:"booking_url"`
	}
	requestJSON(t, pro+"/pro.json", nil, &profile)
	if len(profile.Slots) == 0 || profile.URL != "/api/bookings" {
		t.Fatalf("no consultation available: %+v", profile)
	}
	slot := profile.Slots[len(profile.Slots)-1]
	date, clock, _ := strings.Cut(slot, " ")
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(contact+wish)))
	form := url.Values{"name": {"Owner"}, "contact": {contact}, "service": {"intro-call"}, "brief": {wish}, "id": {id}, "date": {date}, "time": {clock}, "max_cents": {"0"}}
	var receipt struct{ ID, Slot, Kind, Status string }
	requestJSON(t, pro+profile.URL, form, &receipt)
	if receipt.ID != id || receipt.Slot != slot || receipt.Kind != "booking" || receipt.Status != "open" {
		t.Fatalf("consultation missing: %+v", receipt)
	}
}
