package startergate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/bashy/tests/starter-gate-e2e/recipe"
	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
	"github.com/qiangli/yoke/pkg/shape"
)

type party struct{ Name, Seat, Login, Vendor string }
type journey struct {
	Lister, Searcher                                        party
	Starter, Endpoint, Need, Request, Edit, Expected, Model string
}

func (g *gate) memberJourney(t *testing.T) {
	var row journey
	b, err := os.ReadFile("members.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, &row); err != nil {
		t.Fatal(err)
	}
	if row.Lister.Login == "" || row.Searcher.Login == "" || row.Lister.Login == row.Searcher.Login || row.Lister.Seat == row.Searcher.Seat || row.Expected == "" {
		t.Fatal("the journey needs two distinct accounts and an expected result")
	}
	ready := g.step("build", func(t *testing.T) {
		g.root, err = filepath.EvalSymlinks(g.root)
		if err != nil {
			t.Fatal(err)
		}
		g.buildTools(t, []string{"profile", "chat", "fetch", "delegate", "todo"}, false)
		cmd := exec.CommandContext(g.ctx, provisionedBashy(t), "go", "build", "-buildvcs=false", "-o", filepath.Join(g.bin, row.Lister.Vendor), "./cmd/codex")
		cmd.Dir = filepath.Join(g.root, "tests", "hosted-starters-e2e")
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "CGO_ENABLED=0")
		g.must(t, "build hosted vendor", capture(cmd, nil))
	})
	a, buyer := row.Lister, row.Searcher
	fake := cloudboxfake.New(t)
	owners := map[string]*owner{a.Seat: seedOwner(fake, a.Seat)}
	g.owners = owners
	g.setupOwner(t, a.Seat, fake.URL())
	// The visitor has no pairing, account token or contact book.
	guest := buyer
	guest.Seat = "visitor"
	home := t.TempDir()
	g.owners[guest.Seat] = &owner{home: home, state: home, name: "visitor", control: fake.URL()}
	if ready && buyer.Vendor != a.Vendor {
		copyFile(t, g, filepath.Join(g.bin, a.Vendor), filepath.Join(g.bin, buyer.Vendor), 0755)
	}
	catalogEnv := func(p party) string {
		return "BASHY_FLEET_DIR=" + filepath.Join(owners[p.Seat].home, ".config", "bashy")
	}
	invoke := func(p party, args ...string) result {
		ctx, cancel := context.WithTimeout(g.ctx, 2*time.Minute)
		defer cancel()
		o := g.owners[p.Seat]
		env := []string{
			"TMPDIR=" + o.home, "GOPROXY=off", "GOWORK=off",
			catalogEnv(p),
			"BASHY_PRINCIPAL=" + o.Email, "BASHY_APP_OPERATOR=" + o.Email,
		}
		base := g.command(ctx, p.Seat, env, args...)
		// The owner asks Bashy to launch the shaping assistant. The vendor
		// stub is the delegate here, not a second, detached parent session.
		if len(args) >= 2 && args[0] == "shape" && args[1] == "wish" {
			return unattended(capture(base, nil))
		}
		cmd := exec.CommandContext(ctx, filepath.Join(g.bin, p.Vendor), append([]string{"--cli"}, args...)...)
		cmd.Dir, cmd.Env = base.Dir, append(base.Env, "PATH="+g.bin+":/usr/bin:/bin")
		return unattended(capture(cmd, nil))
	}
	run := func(t *testing.T, p party, args ...string) string {
		t.Helper()
		return g.must(t, strings.Join(args[:min(2, len(args))], " "), invoke(p, args...))
	}
	g.evidence.Decisions["members"] = a.Name + " / " + buyer.Name + "; satellite accounts, hosted vendor stubs"
	target := "@" + owners[a.Seat].ID + "." + a.Vendor
	var source string
	var approved shape.Candidate
	steps := [len(recipe.MemberSteps)]func(*testing.T){
		func(t *testing.T) {
			run(t, a, "profile", "card", "set", "--public", "name="+a.Name, "bio="+row.Need, "--json")
			card := run(t, a, "profile", "card", "show", "--public", "--json")
			if !strings.Contains(card, row.Need) {
				t.Fatalf("card missing offer: %s", card)
			}
			run(t, a, "--bashsharp", filepath.Join(g.root, "examples", row.Starter, row.Starter+".bsh"), "install")
			raw := run(t, a, "directory", "publish", "--public", "--app", row.Starter, "--json")
			var listing struct{ Person, App, Source string }
			if json.Unmarshal([]byte(raw), &listing) != nil || listing.Person != owners[a.Seat].ID || listing.App != row.Starter || !strings.HasPrefix(listing.Source, fake.URL()+"/") {
				t.Fatalf("missing published card and local app link: %s", raw)
			}
			source = listing.Source
		},
		func(t *testing.T) {
			raw := run(t, guest, "directory", "search", row.Need, "--master", fake.URL(), "--json")
			if source == "" || !json.Valid([]byte(raw)) || !strings.Contains(raw, owners[a.Seat].ID) || !strings.Contains(raw, source) {
				t.Fatalf("anonymous search did not return both listings: %s", raw)
			}
		},
		func(t *testing.T) {
			r := invoke(guest, "chat", "send", target, row.Request)
			if r.err == nil || !strings.Contains(strings.NewReplacer("-", "", " ", "").Replace(strings.ToLower(r.detail())), "signup") {
				t.Fatalf("want refusal naming sign-up, got %v %s", r.err, r.detail())
			}
		},
		func(t *testing.T) {
			// The satellite supplies the approved sign-in. Never give this pairing to the visitor.
			owners[buyer.Seat] = seedOwner(fake, buyer.Seat)
			g.setupOwner(t, buyer.Seat, fake.URL())
			profile := run(t, buyer, "profile", "show", "--json")
			if !strings.Contains(profile, owners[buyer.Seat].ID) {
				t.Fatalf("sign-up did not resolve the searcher's account: %s", profile)
			}
			g.confirmMemberPublisher(t, fake, a, buyer, invoke, run)
		},
		func(t *testing.T) {
			// The delegate inherits HOME but not the gate's explicit adapter cache.
			cache := filepath.Join(owners[a.Seat].home, ".cache")
			dest := filepath.Join(cache, "bashy", "adapters", "yoke")
			if err := os.MkdirAll(dest, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(g.bin, "cache", "yoke", "delegate"), filepath.Join(dest, "delegate")); err != nil {
				t.Fatal(err)
			}
			run(t, a, "tools", "set", a.Vendor, "--set", "cli.binary="+filepath.Join(g.bin, a.Vendor))
			wish := run(t, a, "shape", "wish", row.Starter, row.Request+" HSE_TEAM "+row.Edit, "--agent", a.Vendor+":"+row.Model, "--json")
			var c shape.Candidate
			if json.Unmarshal([]byte(wish), &c) != nil || c.ID == "" || c.Status != shape.Ready {
				t.Fatalf("no ready candidate: %s", wish)
			}
			diff := run(t, a, "shape", "diff", row.Starter, c.ID, "--json")
			if !strings.Contains(diff, row.Expected) || !strings.Contains(diff, "shaped.json") {
				t.Fatalf("expected edit absent from candidate diff: %.600s", diff)
			}
			run(t, a, "shape", "verify", row.Starter, c.ID, "--json")
			reply := run(t, a, "shape", "approve", row.Starter, c.ID, "--json")
			if json.Unmarshal([]byte(reply), &approved) != nil || approved.ID != c.ID || approved.Status != shape.Approved {
				t.Fatalf("approval did not activate candidate: %s", reply)
			}
			raw := run(t, a, "shape", "status", row.Starter, "--json")
			var status shape.Status
			if json.Unmarshal([]byte(raw), &status) != nil || c.Rev == "" || status.Active != c.Rev {
				t.Fatalf("approved revision not active: %s", raw)
			}
		},
		func(t *testing.T) {
			if source == "" {
				t.Fatal("no signed app link from listing to install")
			}
			if approved.Status != shape.Approved || approved.ID == "" || approved.Rev == "" {
				t.Fatal("no approved revision to publish")
			}
			run(t, a, "directory", "publish", "--public", "--app", row.Starter, "--approved", approved.ID, "--json")
			run(t, buyer, "app", "add", row.Starter, "--type", "shaped", "--source", source)
			raw := run(t, buyer, "app", "show", row.Starter, "--json")
			var app struct {
				Name, Type, Upstream string
				VerifiedRevision     string `json:"verified_revision"`
				SignatureVerified    bool   `json:"signature_verified"`
			}
			if json.Unmarshal([]byte(raw), &app) != nil || app.Name != row.Starter || app.Type != "shaped" || app.Upstream != source || !app.SignatureVerified || app.VerifiedRevision != approved.Rev {
				t.Fatalf("no verified upstream copy: %s", raw)
			}
			address := freeVisitorAddress(t)
			_, port, _ := net.SplitHostPort(address)
			g.visitorProcess(t, "copy", g.command(g.ctx, buyer.Seat, []string{catalogEnv(buyer)}, "app", "serve", "--port", port), address)
			client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			resp, err := client.Get("http://" + address + "/" + row.Starter + "/" + row.Endpoint)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			if approved.Status != shape.Approved || err != nil || resp.StatusCode != 200 || !json.Valid(data) || !strings.Contains(string(data), row.Expected) {
				t.Fatalf("approved copy is not running: HTTP %d %.300s", resp.StatusCode, data)
			}
		},
	}
	for i, name := range recipe.MemberSteps {
		g.step(name, func(t *testing.T) {
			if !ready {
				t.Fatal("build failed")
			}
			steps[i](t)
		})
	}
}

func unattended(r result) result {
	// A successful exit with a manual handoff still fails the journey.
	for _, instruction := range []string{"open this page", "open the following url", "copy and paste", "paste this", "click settings", "open your browser"} {
		if strings.Contains(strings.ToLower(r.detail()), instruction) {
			return result{err: fmt.Errorf("manual action required: %s", instruction)}
		}
	}
	return r
}
