// Copyright (c) 2026 qiangli
// See LICENSE for licensing information
package workflow

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// Sprint 934. Exercise the Bash# workflow and provider together. The
// approval door and service are fixtures, all state is per developer.
func TestFreelancerBidLifecycle(t *testing.T) {
	var writes atomic.Int32
	venue := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("freelancer-oauth-v1")
		fmt.Fprint(w, `{"status":"success","result":`)
		switch r.Method + " " + r.URL.Path {
		case "GET /projects/0.1/projects/active/":
			if r.URL.Query().Get("query") != "Bike & import" || token != "55" {
				t.Errorf("wrong search %s", r.URL)
			}
			fmt.Fprint(w, `{"projects":[{"id":101}]}`)
		case "GET /users/0.1/self/":
			fmt.Fprintf(w, `{"id":%s}`, token)
		case "GET /projects/0.1/projects/101/":
			status := "active"
			if token == "57" {
				status = "closed"
			}
			fmt.Fprintf(w, `{"id":101,"type":"FIXED","owner_id":77,"status":%q,"currency":{"code":"USD"},"budget":{"minimum":400,"maximum":9000}}`, status)
		case "GET /projects/0.1/projects/101/bids/":
			fmt.Fprint(w, `{"bids":[]}`)
		case "POST /projects/0.1/bids/":
			writes.Add(1)
			var bid map[string]any
			if err := json.NewDecoder(r.Body).Decode(&bid); err != nil {
				t.Error(err)
				return
			}
			if fmt.Sprint(bid["bidder_id"]) != token || bid["project_id"] != float64(101) || bid["amount"] != float64(6719) || bid["period"] != float64(5) ||
				bid["description"] != "I can do this.\nScope: Price import\nSelected work: Bike shop" {
				t.Errorf("wrong bid %v", bid)
			}
			if token == "56" {
				return
			} // lost acknowledgement after write
			bid["id"] = 7
			json.NewEncoder(w).Encode(bid)
		default:
			t.Errorf("unexpected venue call %s", r.URL)
		}
		fmt.Fprint(w, "}")
	}))
	defer venue.Close()
	bin := bashyBin(t)
	for _, tc := range []struct{ name, account, token string }{
		{"one approved send", "55", "55"},
		{"interrupted", "56", "56"},
		{"changed account", "55", "56"},
		{"closed project", "57", "57"},
		{"manual", "58", "58"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			before := writes.Load()
			put := func(name, value string) string {
				t.Helper()
				p := filepath.Join(home, name)
				if err := os.WriteFile(p, []byte(value), 0700); err != nil {
					t.Fatal(err)
				}
				return p
			}
			door := put("fixture", `#!/bin/sh
set -eu
cd "$BASHY_HOME"
case "$1 $2" in
  "approve request")
    shift 6
    printf '{"id":"go","state":"allow","decision":{"via":"human"},"expires":"2099-01-01T00:00:00Z","argv":[' >grant
    sep=''
    for a; do printf '%s"%s"' "$sep" "$a" >>grant; sep=,; done
    printf ']}' >>grant
    echo '{"id":"go"}' ;;
  "approve show") if test -f deny; then echo '{"state":"deny"}'; else cat grant; fi ;;
  "freelancer bid"|"freelancer search") shift; exec "$FIXTURE_BIN" --bashsharp "$PROVIDER" "$@" ;;
  *) exit 98 ;;
esac
`)
			env := []string{"WORKFLOW_BASHY_BIN=" + door, "FIXTURE_BIN=" + bin, "FREELANCER_API=" + venue.URL, "FREELANCER_TOKEN=" + tc.token,
				"PROVIDER=" + filepath.Join(moduleRoot(t), "examples", "freelancer", "freelancer.bsh"), "BASHY_OFFLINE=1", "GOPROXY=off", "GOWORK=off"}
			if tc.name == "one approved send" {
				cmd := exec.Command(bin, "--bashsharp", filepath.Join(moduleRoot(t), "examples", "paid-work", "paid-work.bsh"), "work", "find", "Bike & import", "--venue", "freelancer")
				cmd.Env = append(append(os.Environ(), "BASHY_HOME="+home, "BASHY_HINTS=off", "PAID_WORK_BASHY="+door), env...)
				if out, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != `{"projects":[{"id":101}]}` {
					t.Fatalf("find %v: %s", err, out)
				}
			}
			run := func(args ...string) (string, int) {
				return runWithEnv(t, home, env, append([]string{"submit"}, args...)...)
			}
			call := func(ok bool, args ...string) string {
				t.Helper()
				out, code := run(args...)
				if ok != (code == 0) || ok && !json.Valid([]byte(out)) {
					t.Fatalf("%v exit %d %s", args, code, out)
				}
				return out
			}
			route := "api"
			if tc.name == "manual" {
				route = "sheet"
			}
			pack := put("pack.json", fmt.Sprintf(`[{"id":"freelancer","adapter":"freelancer-bid","route":%q,"url":"https://www.freelancer.com/projects/101","terms":"https://www.freelancer.com/about/terms","fields":["account","project","amount","currency","days","scope","proposal","samples"]}]`, route))
			src := fmt.Sprintf(`{"account":%q,"project":"101","amount":"6719","currency":"USD","days":"5","scope":"Price import","proposal":"I can do this.","samples":"Bike shop","private":"hidden circle"}`, tc.account)
			if tc.name == "manual" {
				listing := put("public.json", `[{"person":"profile-1","app":"bike-shop","offers":[{"skills":[{"sentence":"Import pricing"},{"sentence":"Unselected skill"}]}],"bio":"hidden circle","profile_url":"https://example.invalid"}]`)
				src = strings.Replace(src, `"samples":"Bike shop"`, fmt.Sprintf(`"samples":"bike-shop","listing":%q,"person":"profile-1","skill":"Import pricing"`, listing), 1)
			}
			path := put("bid.json", src)
			draft := func(ok bool) string {
				return call(ok, "draft", "--source", path, "--pack", pack, "--target", "freelancer")
			}
			if tc.name == "one approved send" {
				put("bid.json", strings.Replace(src, "Bike shop", "mail@example.invalid", 1))
				draft(false)
				put("bid.json", src)
			}
			var rows []struct{ ID string }
			out := draft(true)
			if json.Unmarshal([]byte(out), &rows) != nil || len(rows) != 1 || strings.Contains(out, "hidden circle") {
				t.Fatal(out)
			}
			if tc.name == "manual" && (!strings.Contains(out, "bike-shop - Import pricing") || strings.Contains(out, "Unselected skill") || strings.Contains(out, "example.invalid")) {
				t.Fatal(out)
			}
			id := rows[0].ID
			call(true, "request", "--id", id)
			switch tc.name {
			case "one approved send":
				put("bid.json", strings.Replace(src, "6719", "7913", 1))
				call(false, "send", "--id", id)
				put("bid.json", src)
				put("deny", "yes")
				call(false, "send", "--id", id)
				os.Remove(filepath.Join(home, "deny"))
				type response struct {
					out  string
					code int
				}
				results := make(chan response, 2)
				for range 2 {
					go func() {
						out, code := run("send", "--id", id)
						results <- response{out, code}
					}()
				}
				a, b := <-results, <-results
				if (a.code == 0) == (b.code == 0) || writes.Load() != before+1 {
					t.Fatalf("concurrent sends %+v %+v", a, b)
				}
			case "manual":
				if !strings.Contains(call(true, "send", "--id", id), "handoff") || writes.Load() != before {
					t.Fatal("unexpected manual delivery")
				}
				call(false, "record", "--id", id, "--url", "https://example.invalid/")
				call(true, "record", "--id", id, "--url", "https://www.freelancer.com/projects/101#bid-7")
			case "interrupted":
				call(false, "send", "--id", id)
				call(false, "send", "--id", id)
				if writes.Load() != before+1 {
					t.Fatal("lost bid or replay")
				}
				call(true, "record", "--id", id, "--url", "https://www.freelancer.com/projects/101#bid-7")
			default:
				call(false, "send", "--id", id)
				if writes.Load() != before {
					t.Fatal("unexpected bid")
				}
				return
			}
			call(false, "send", "--id", id)
			r, err := os.ReadFile(filepath.Join(home, "apps", "orders", id+".json"))
			if err != nil || !strings.Contains(string(r), "#bid-7") || strings.Contains(string(r), "6719") {
				t.Fatalf("receipt %s %v", r, err)
			}
		})
	}
}
