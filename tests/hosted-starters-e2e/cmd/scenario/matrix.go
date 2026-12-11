package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/qiangli/bashy/tests/hosted-starters-e2e/internal/fixtures"
)

type row struct{ starter, step, result, detail string }

var rows []row
var defaultsAttempted bool
var defaultsFailure string
var installFailures = map[string]string{}
var mounted = map[string]bool{}

func appNames() []string {
	var names []string
	for _, s := range fixtures.Starters {
		names = append(names, s.Name, "created-"+s.Name)
	}
	return names
}

// Assertions unwind only the current row. Infrastructure failures are copied
// into every applicable row, so the lifecycle denominator is always thirty, plus the defaults setup row.
func attempt(f func()) (failure string) {
	defer func() {
		if v := recover(); v != nil {
			failure = fmt.Sprint(v)
		}
	}()
	f()
	return ""
}
func record(s, step, result, detail string) {
	if s != "all" && result != "NOT_APPLICABLE" && defaultsFailure != "" {
		detail += "; ran from source: defaults step unavailable"
	}
	detail = strings.Join(strings.Fields(detail), " ")
	rows = append(rows, row{s, step, result, detail})
	fmt.Printf("ROW starter=%s step=%s result=%s detail=%s\n", s, step, result, detail)
}
func na(s, step string) string {
	if s == "today" {
		switch step {
		case "create":
			return "today is a personal page; its shipped command has no source DIR verb"
		case "share":
			return "personal today has no member facet; group Today is a separately installed audience, not sharing the personal page"
		}
	}
	return ""
}

func main() {
	var cancelScenario context.CancelFunc
	scenarioContext, cancelScenario = context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancelScenario()
	http.DefaultClient.Timeout = 80 * time.Second
	for i, s := range fixtures.Starters {
		mcpPorts[s.Name] = fmt.Sprint(18884 + i)
	}
	setupFailure := attempt(infrastructure)
	if !defaultsAttempted {
		record("all", "defaults", "FAIL", "defaults not reached: "+setupFailure)
	}
	for i, s := range fixtures.Starters {
		ownerVendor := fixtures.Vendors[i%len(fixtures.Vendors)]
		memberVendor := fixtures.Vendors[(i+1)%len(fixtures.Vendors)]
		for _, step := range []string{"start", "create", "shape", "share", "today"} {
			if reason := na(s.Name, step); reason != "" {
				record(s.Name, step, "NOT_APPLICABLE", reason)
				continue
			}
			if setupFailure != "" {
				record(s.Name, step, "FAIL", "infrastructure: "+setupFailure)
				continue
			}
			detail := "completed"
			failure := attempt(func() {
				if err := scenarioContext.Err(); err != nil {
					panic(fmt.Sprintf("before %s/%s: %v", s.Name, step, err))
				}
				switch step {
				case "start":
					if failure := installFailures[s.Name]; failure != "" {
						panic(failure)
					}
					registration(s.Name)
					serve(s.Name)
					readStarter(s, s.Name, owner, ownerVendor)
					if s.Name == "today" {
						code, raw := as(owner, "GET", "/app/apps/today/data.json", "", nil)
						check(code == 200 && doc(raw)["schema"] == "dhnt.today/v1", "owner reads personal Today data")
					}
					detail = "shipped install; shaped server; console and owner data via " + ownerVendor
				case "create":
					dir := filepath.Join(os.TempDir(), "created-"+s.Name)
					starterCommand(s.Name, "source", dir)
					name := "created-" + s.Name
					run("bashy", "app", "add", name, "--type", "shaped", "--source", dir)
					registration(name)
					raw := readStarter(s, name, owner, ownerVendor)
					check(strings.Contains(string(raw), s.Original), "new app retains starter data")
					detail = "shipped source; new shaped app " + name + " serves starter data"
				case "shape":
					serve(s.Name)
					before := readStarter(s, s.Name, owner, ownerVendor)
					id := wish(s, "owner", owner, ownerVendor)
					verified := shapeResult(owner, s.Name, "shape_verify", map[string]any{"id": id})
					verdict, _ := verified["verdict"].(map[string]any)
					check(verdict["pass"] == true, "trusted verifier passed: %v", verified)
					preview := shapeResult(owner, s.Name, "shape_preview", map[string]any{"id": id})
					previewURL, _ := preview["url"].(string)
					u, err := url.Parse(previewURL)
					check(err == nil && u.Path != "" && strings.Contains(u.Path, "/preview/"+id+"/"), "candidate preview URL: %v", preview)
					u.Path = strings.TrimRight(u.Path, "/") + "/" + s.Endpoint
					code, raw := as(owner, "GET", "/app/apps"+u.RequestURI(), "", nil)
					check(code == 200 && strings.Contains(string(raw), s.Changed("owner")), "isolated preview serves changed data")
					approve(s.Name, id)
					awaitData(s, owner, s.Changed("owner"))
					shapeResult(owner, s.Name, "shape_undo", map[string]any{})
					awaitRestore(s, before)
					detail = "wish via " + ownerVendor + "; verify; preview data; approve live; undo restored"
				case "share":
					serve(s.Name)
					readStarter(s, s.Name, member, memberVendor)
					for _, user := range []string{outsider, ""} {
						code, _ := as(user, "GET", "/app/apps/"+s.Name+"/"+s.Endpoint, "", nil)
						check(code == 401 || code == 403, "non-member/anonymous read refused")
						_, code = mcp(user, s.Name, "shape_wish", map[string]any{"request": "refuse this", "agent": bindings[memberVendor]})
						check(code == 401 || code == 403, "non-member/anonymous wish refused")
					}
					run("bashy", "shape", "scope", "set", "shape", "--app", s.Name, "--circle", "company", "--group", "support")
					id := wish(s, "member", member, memberVendor)
					approve(s.Name, id)
					awaitData(s, member, s.Changed("member"))
					raw := readStarter(s, s.Name, member, memberVendor)
					check(strings.Contains(string(raw), s.Changed("member")), "member vendor reads approved edit")
					detail = "support group admitted; owner=" + ownerVendor + " member=" + memberVendor + "; candidate approved; changed member read; outsiders refused"
				case "today":
					if s.Name == "today" {
						raw := starterCommand("today", "--json")
						check(doc([]byte(raw))["schema"] == "dhnt.today/v1", "personal Today JSON contract")
					} else {
						for _, person := range []struct{ user, facet string }{{owner, "owner"}, {member, "member"}} {
							code, raw := as(person.user, "GET", "/app/apps/"+s.Name+"/today.json", "", nil)
							d := doc(raw)
							list, ok := d["rows"].([]any)
							app, _ := d["app"].(string)
							check(code == 200 && d["schema"] == "dhnt.today.app/v1" && d["facet"] == person.facet && app != "" && ok && len(list) > 0, "Today contract for %s at /app/apps/%s/today.json: HTTP %d body=%q", person.facet, s.Name, code, firstLine(raw))
						}
					}
					detail = "Today contract shows the person's side"
				}
			})
			if failure != "" {
				record(s.Name, step, "FAIL", failure)
			} else {
				record(s.Name, step, "PASS", detail)
			}
		}
	}
	fmt.Println("SUMMARY starter step result detail")
	failed := 0
	for _, r := range rows {
		fmt.Printf("%-12s %-7s %-14s %s\n", r.starter, r.step, r.result, r.detail)
		if r.result == "FAIL" {
			failed++
		}
	}
	if failed > 0 {
		fmt.Printf("FAIL hosted starters across vendors: %d row(s) failed\n", failed)
		os.Exit(1)
	}
	fmt.Println(pass)
}

func registration(name string) {
	d := doc([]byte(run("bashy", "app", "show", name, "--json")))
	check(d["name"] == name && d["type"] == "shaped", "%s registered as shaped: %v", name, d)
	shaping, _ := d["shaping"].(map[string]any)
	check(shaping["kind"] == nil || shaping["kind"] == "" || shaping["kind"] == "web", "registration retains web shaping")
	source, _ := d["source"].(string)
	raw, err := os.ReadFile(filepath.Join(source, "shaped.json"))
	server, _ := doc(raw)["server"].(map[string]any)
	check(err == nil && server["main"] == "cmd/server", "registered source declares its shipped server")
	args, _ := server["args"].([]any)
	check(len(args) >= 2 && args[0] == "-addr" && args[1] == "$ADDR", "shipped server address contract retained")
	if name != "today" {
		check(len(args) == 4 && args[2] == "-data" && args[3] == "$DATA" && server["data"] == "app", "shipped server persistent-data contract retained")
	}
}
func serve(name string) {
	if mounted[name] {
		return
	}
	port := mcpPorts[name]
	run("outpost", "apps", "add", name, "--url", "http://"+console+"/"+name, "--require-login", "--trust-cloud-identity", "--mcp-port", port)
	start("bashy", "mcp", "serve", "--transport", "http", "--tools", "site", "--outpost", "--site-app", name, "--listen", "127.0.0.1:"+port)
	ready("127.0.0.1:" + port)
	mounted[name] = true
}
func readStarter(s fixtures.Starter, name, user, vendor string) []byte {
	code, body := as(user, "GET", "/app/apps/"+name+"/", "", nil)
	check(code == 200 && strings.Contains(strings.ToLower(string(body)), "<html"), "console serves %s HTML: HTTP %d body=%q", name, code, firstLine(body))
	raw := []byte(run("/tools/"+vendor, "--read", front+"/app/apps/"+name+"/"+s.Endpoint, user))
	d := doc(raw)
	check(d != nil, "%s vendor reads JSON: HTTP 200 body=%q", vendor, firstLine(raw))
	if s.Name != "today" {
		facet, side := you(d)
		expected := "owner"
		if user == member {
			expected = "member"
		}
		check(d["schema"] == s.Schema && facet == expected && side != "", "%s reads %s as %s (%s)", vendor, name, facet, side)
		// On first install and source export, the fixture's original literal must
		// actually be present. Live shape reads deliberately accept the edit.
		check(strings.Contains(string(raw), s.Original) || strings.Contains(string(raw), s.Changed("owner")) || strings.Contains(string(raw), s.Changed("member")), "starter data is present")
	}
	return raw
}
func shapeResult(user, app, tool string, args map[string]any) map[string]any {
	before, _ := os.ReadFile(fixtures.Diagnostics)
	res, code := mcp(user, app, tool, args)
	after, _ := os.ReadFile(fixtures.Diagnostics)
	diagnostics := "(no delegate/stub output)"
	if len(after) > len(before) {
		diagnostics = string(after[len(before):])
		fmt.Printf("DELEGATE %s/%s\n%s\n", app, tool, diagnostics)
	}
	result, _ := structured(res)["result"].(map[string]any)
	if code != 200 || res["isError"] == true || result == nil {
		panic(fmt.Sprintf("expected %s HTTP 200, isError=false and structured result; received HTTP %d result=%v; delegate/stub diagnostics: %s", tool, code, res, diagnostics))
	}
	return result
}
func wish(s fixtures.Starter, role, user, vendor string) string {
	if failure := bindingFailures[vendor]; failure != "" {
		panic(failure)
	}
	result := shapeResult(user, s.Name, "shape_wish", map[string]any{"request": "Rename the title or name to " + s.Changed(role) + ". HSE_EDIT " + s.Name + " " + role + " " + vendor, "agent": bindings[vendor]})
	id, _ := result["id"].(string)
	check(id != "" && result["kind"] != "request", "%s wish is a candidate: %v", role, result)
	return id
}
func approve(app, id string) {
	r := shapeResult(owner, app, "shape_approve", map[string]any{"id": id})
	check(r["status"] == "approved" || r["status"] == "active", "owner activated candidate: %v", r)
}
func awaitData(s fixtures.Starter, user, expected string) {
	err := waitFor(scenarioContext, 15*time.Second, fmt.Sprintf("live %s to show %q", s.Name, expected), func(ctx context.Context) error {
		code, raw := asContext(ctx, user, "GET", "/app/apps/"+s.Name+"/"+s.Endpoint, "", nil)
		if code == 200 && strings.Contains(string(raw), expected) {
			return nil
		}
		return fmt.Errorf("HTTP %d: %s", code, firstLine(raw))
	})
	if err != nil {
		panic(err)
	}
}
func awaitRestore(s fixtures.Starter, before []byte) {
	// The shared apps also expose volatile records/timestamps. Pin the name
	// edited by this fixture; Today has only its static view configuration.
	err := waitFor(scenarioContext, 15*time.Second, "undo to restore "+s.Name, func(ctx context.Context) error {
		code, raw := asContext(ctx, owner, "GET", "/app/apps/"+s.Name+"/"+s.Endpoint, "", nil)
		restored := strings.Contains(string(raw), s.Original) && !strings.Contains(string(raw), s.Changed("owner"))
		if s.Name == "today" {
			var a, b any
			errA := json.Unmarshal(before, &a)
			errB := json.Unmarshal(raw, &b)
			restored = errA == nil && errB == nil && a != nil && reflect.DeepEqual(a, b)
		}
		if code == 200 && restored {
			return nil
		}
		return fmt.Errorf("HTTP %d: %s", code, firstLine(raw))
	})
	if err != nil {
		panic(err)
	}
}
