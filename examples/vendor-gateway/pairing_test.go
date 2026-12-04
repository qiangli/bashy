// Three-state pairing journey tests (Sprint 785 R2, story 98fefbcfba07).
//
// The hosted gateway's hosts / next_steps tools are hosted-side code and out
// of scope here; this file fakes their public wire shapes (K5: next_steps
// answers {have, next:{step,why,how,kb}, later}; hosts lists the account's
// paired hosts with online state) on loopback only, with no external network,
// and pins the bashy-side texts an assistant follows against them:
//
//   - plugin/skills/bashy-apps/SKILL.md — the first-contact guide;
//   - kb/defaults/pages/pair-first-then-connect-your-assistant.md — the kb
//     page for install, pair, connect and the three states;
//   - kb/defaults/pages/start-here.md — the install commands both must quote.
//
// Sprint 783 O2 already covered (branch origin/s783/o2-genie,
// internal/agentos/genie_apps_e2e_test.go, opt-in GENIE_APPS_E2E_BIN): a
// registered app exercised through real Genie — discover, digest-bound owner
// approval, booking, and approved removal — on a host that is already local
// and online. It does not cover pairing, the unpaired or offline account
// states, or the hosted hosts/next_steps answers, so R2 does not duplicate it.
package vendorgateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// pairingState is one account state the fake gateway can be in.
type pairingState string

const (
	statePairedOnline  pairingState = "paired-online"
	stateUnpaired      pairingState = "unpaired"
	statePairedOffline pairingState = "paired-offline"
)

// fakePairingGateway fakes the hosted gateway's read-only pairing surface.
// queued counts work the gateway would have queued for a host; the pairing
// contract queues nothing while no host is reachable.
type fakePairingGateway struct {
	state pairingState

	mu     sync.Mutex
	queued int
}

type fakeHostRow struct {
	Name   string `json:"name"`
	Online bool   `json:"online"`
}

type fakeNextStep struct {
	Step string   `json:"step"`
	Why  string   `json:"why"`
	How  []string `json:"how"`
	KB   string   `json:"kb"`
}

type fakeNextSteps struct {
	Have  []string      `json:"have"`
	Next  *fakeNextStep `json:"next"`
	Later []string      `json:"later"`
}

func (g *fakePairingGateway) hosts() []fakeHostRow {
	switch g.state {
	case statePairedOnline:
		return []fakeHostRow{{Name: "studio", Online: true}}
	case statePairedOffline:
		return []fakeHostRow{{Name: "studio", Online: false}}
	default:
		return []fakeHostRow{}
	}
}

func (g *fakePairingGateway) nextSteps() fakeNextSteps {
	switch g.state {
	case statePairedOnline:
		return fakeNextSteps{
			Have: []string{"account", "paired host online"},
			Next: &fakeNextStep{
				Step: "your everyday apps",
				Why:  "a paired host is online, so the assistant can list and find apps on it",
				How:  []string{"apps_host_list", "apps_discover"},
				KB:   "add-your-apps-from-your-assistant",
			},
		}
	case statePairedOffline:
		return fakeNextSteps{
			Have: []string{"account", "paired host"},
			Next: &fakeNextStep{
				Step: "bring the paired host back online",
				Why:  "the paired host is offline, so no call can reach it",
				How:  []string{"bashy outpost check", "outpost restart"},
				KB:   "outpost-install-check-fix-upgrade",
			},
		}
	default:
		return fakeNextSteps{
			Have: []string{"account"},
			Next: &fakeNextStep{
				Step: "install bashy and pair this computer",
				Why:  "no computer is paired with this account yet",
				How: []string{
					"curl -fsSL https://dhnt.io/install.sh | sh -s -- --no-service",
					"outpost register --code <code>",
				},
				KB: "start-here",
			},
		}
	}
}

// serve answers the fake's tool-shaped endpoints. apps_host_list refuses
// unless a host is paired and online, and never queues work.
func (g *fakePairingGateway) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/fake/hosts":
		_ = json.NewEncoder(w).Encode(map[string]any{"hosts": g.hosts()})
	case "/fake/next_steps":
		_ = json.NewEncoder(w).Encode(g.nextSteps())
	case "/fake/apps_host_list":
		switch g.state {
		case statePairedOnline:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"schema": "bashy-app-action-v1", "status": "ok", "host": "studio", "apps": []string{},
			})
		case statePairedOffline:
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "host studio is offline; nothing was queued"})
		default:
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "no paired host; pair a computer first"})
		}
	default:
		http.NotFound(w, r)
	}
}

func (g *fakePairingGateway) queuedCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.queued
}

func getJSON(t *testing.T, url string, out any) int {
	t.Helper()
	resp, err := http.Get(url) // loopback httptest server only
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, out); err != nil {
		t.Fatalf("GET %s: %v (%s)", url, err, body)
	}
	return resp.StatusCode
}

// The three account states, each against a fresh fake gateway on loopback.
func TestPairingJourneyThreeStates(t *testing.T) {
	skill := readFile(t, appsSkillPath)
	kbPage := readRepoFile(t, "kb/defaults/pages/pair-first-then-connect-your-assistant.md")
	startHere := readRepoFile(t, "kb/defaults/pages/start-here.md")

	// The install command both bashy texts quote is the one start-here ships
	// (its Markdown table escapes the pipe, so compare unescaped).
	const installCmd = "curl -fsSL https://dhnt.io/install.sh | sh -s -- --no-service"
	if !strings.Contains(strings.ReplaceAll(startHere, `\|`, "|"), installCmd) {
		t.Fatal("start-here no longer carries the install command the pairing texts quote")
	}

	t.Run("paired online host leads to apps", func(t *testing.T) {
		gw := &fakePairingGateway{state: statePairedOnline}
		srv := httptest.NewServer(http.HandlerFunc(gw.serve))
		defer srv.Close()

		var hosts struct {
			Hosts []fakeHostRow `json:"hosts"`
		}
		if code := getJSON(t, srv.URL+"/fake/hosts", &hosts); code != http.StatusOK || len(hosts.Hosts) != 1 ||
			hosts.Hosts[0].Name != "studio" || !hosts.Hosts[0].Online {
			t.Fatalf("hosts = %+v (HTTP %d), want one online host", hosts, code)
		}
		var steps fakeNextSteps
		if code := getJSON(t, srv.URL+"/fake/next_steps", &steps); code != http.StatusOK || steps.Next == nil ||
			steps.Next.Step != "your everyday apps" || steps.Next.KB != "add-your-apps-from-your-assistant" {
			t.Fatalf("next_steps = %+v (HTTP %d), want the apps step", steps, code)
		}
		if !strings.Contains(strings.Join(steps.Next.How, " "), "apps_host_list") {
			t.Fatalf("next step how = %v, want apps_host_list first", steps.Next.How)
		}
		var list map[string]any
		if code := getJSON(t, srv.URL+"/fake/apps_host_list", &list); code != http.StatusOK || list["status"] != "ok" {
			t.Fatalf("apps_host_list = %+v (HTTP %d), want ok on the online host", list, code)
		}
		for _, want := range []string{"apps_host_list", "apps_discover"} {
			if !strings.Contains(skill, want) || !strings.Contains(kbPage, want) {
				t.Errorf("guide or kb page does not lead the online state to %q", want)
			}
		}
	})

	t.Run("no paired host names exactly one next step", func(t *testing.T) {
		gw := &fakePairingGateway{state: stateUnpaired}
		srv := httptest.NewServer(http.HandlerFunc(gw.serve))
		defer srv.Close()

		var hosts struct {
			Hosts []fakeHostRow `json:"hosts"`
		}
		if code := getJSON(t, srv.URL+"/fake/hosts", &hosts); code != http.StatusOK || len(hosts.Hosts) != 0 {
			t.Fatalf("hosts = %+v (HTTP %d), want none", hosts, code)
		}
		var steps fakeNextSteps
		if code := getJSON(t, srv.URL+"/fake/next_steps", &steps); code != http.StatusOK || steps.Next == nil {
			t.Fatalf("next_steps = %+v (HTTP %d), want exactly one next step", steps, code)
		}
		// Exactly one next step: install bashy and pair, with the commands.
		if steps.Next.Step != "install bashy and pair this computer" ||
			!strings.Contains(strings.Join(steps.Next.How, "\n"), installCmd) ||
			!strings.Contains(strings.Join(steps.Next.How, "\n"), "outpost register --code <code>") {
			t.Fatalf("next step = %+v, want install + pair with commands", steps.Next)
		}
		// No tool pretends to work: the apps list refuses and nothing queues.
		var refusal map[string]any
		if code := getJSON(t, srv.URL+"/fake/apps_host_list", &refusal); code == http.StatusOK ||
			!strings.Contains(refusal["error"].(string), "no paired host") {
			t.Fatalf("apps_host_list = %+v (HTTP %d), want a no-paired-host refusal", refusal, code)
		}
		if n := gw.queuedCount(); n != 0 {
			t.Fatalf("queued %d calls with no paired host, want 0", n)
		}
		for _, text := range []struct{ name, body string }{{"skill", skill}, {"kb page", kbPage}} {
			// Markdown tables escape the install command's pipe.
			body := strings.ReplaceAll(text.body, `\|`, "|")
			for _, want := range []string{"exactly one next step", installCmd, "outpost register --code <code>"} {
				if !strings.Contains(body, want) {
					t.Errorf("%s does not name %q for the unpaired state", text.name, want)
				}
			}
		}
		if !strings.Contains(skill, "No app tool works until a host is paired") {
			t.Error("skill does not say no app tool works before pairing")
		}
	})

	t.Run("paired host offline says so and queues nothing", func(t *testing.T) {
		gw := &fakePairingGateway{state: statePairedOffline}
		srv := httptest.NewServer(http.HandlerFunc(gw.serve))
		defer srv.Close()

		var hosts struct {
			Hosts []fakeHostRow `json:"hosts"`
		}
		if code := getJSON(t, srv.URL+"/fake/hosts", &hosts); code != http.StatusOK || len(hosts.Hosts) != 1 || hosts.Hosts[0].Online {
			t.Fatalf("hosts = %+v (HTTP %d), want the paired host shown offline", hosts, code)
		}
		var steps fakeNextSteps
		if code := getJSON(t, srv.URL+"/fake/next_steps", &steps); code != http.StatusOK || steps.Next == nil ||
			!strings.Contains(steps.Next.Step, "back online") {
			t.Fatalf("next_steps = %+v (HTTP %d), want the bring-back step", steps, code)
		}
		how := strings.Join(steps.Next.How, " ")
		if !strings.Contains(how, "bashy outpost check") || !strings.Contains(how, "outpost restart") {
			t.Fatalf("bring-back how = %v, want bashy outpost check and outpost restart", steps.Next.How)
		}
		var refusal map[string]any
		if code := getJSON(t, srv.URL+"/fake/apps_host_list", &refusal); code == http.StatusOK ||
			!strings.Contains(refusal["error"].(string), "offline") ||
			!strings.Contains(refusal["error"].(string), "nothing was queued") {
			t.Fatalf("apps_host_list = %+v (HTTP %d), want an offline refusal that queues nothing", refusal, code)
		}
		if n := gw.queuedCount(); n != 0 {
			t.Fatalf("queued %d calls for an offline host, want 0", n)
		}
		for _, text := range []struct{ name, body string }{{"skill", skill}, {"kb page", kbPage}} {
			for _, want := range []string{"offline", "bashy outpost check", "outpost restart"} {
				if !strings.Contains(text.body, want) {
					t.Errorf("%s does not name %q for the offline state", text.name, want)
				}
			}
		}
		if !strings.Contains(skill, "Nothing is queued") {
			t.Error("skill does not say nothing is queued while the host is offline")
		}
	})
}

// The kb page covers install, pair and connect, and is indexed.
func TestPairFirstKBPageIsIndexed(t *testing.T) {
	const slug = "pair-first-then-connect-your-assistant"
	page := readRepoFile(t, "kb/defaults/pages/"+slug+".md")
	for _, want := range []string{
		"status: candidate",
		"curl -fsSL https://dhnt.io/install.sh",
		"outpost register --code <code>",
		"https://ai.dhnt.io/mcp",
		"next_steps", "apps_host_list",
		"offline", "bashy outpost check",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("kb page does not cover %q", want)
		}
	}
	if index := readRepoFile(t, "kb/defaults/index.md"); !strings.Contains(index, "pages/"+slug+".md") {
		t.Error("the kb page is not in kb/defaults/index.md (run `bashy kb --dir kb/defaults index`)")
	}
	// Reachable from the map, so it is not an orphan.
	if start := readRepoFile(t, "kb/defaults/pages/start-here.md"); !strings.Contains(start, slug) {
		t.Error("kb page start-here does not link the pairing page")
	}
}
