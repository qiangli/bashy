package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/qiangli/bashy/tests/hosted-starters-e2e/internal/fixtures"
)

type row struct{ starter, step, result, detail string }

var rows []row
var rowStarted time.Time
var candidateUsers = map[string]string{}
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
	fmt.Printf("ROW starter=%s step=%s result=%s dur=%.3fs detail=%s\n", s, step, result, time.Since(rowStarted).Seconds(), detail)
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

const teamApp = "created-club"

var siteMCPCommands = map[string]*exec.Cmd{}

func main() {
	var cancelScenario context.CancelFunc
	scenarioContext, cancelScenario = context.WithTimeout(context.Background(), 24*time.Minute) // under the runner's 25-minute cap
	defer cancelScenario()
	mcpPorts[teamApp] = "18890"
	http.DefaultClient.Timeout = 80 * time.Second
	for i, s := range fixtures.Starters {
		mcpPorts[s.Name] = fmt.Sprint(18884 + i)
	}
	rowStarted = time.Now()
	setupFailure := attempt(infrastructure)
	if !defaultsAttempted {
		record("all", "defaults", "FAIL", "defaults not reached: "+setupFailure)
	}
	var club fixtures.Starter
	var clubCreationFailure string
	for i, s := range fixtures.Starters {
		if s.Name == "club" {
			club = s
		}
		ownerVendor := fixtures.Vendors[i%len(fixtures.Vendors)]
		memberVendor := fixtures.Vendors[(i+1)%len(fixtures.Vendors)]
		for _, step := range []string{"start", "create", "shape", "share", "today"} {
			rowStarted = time.Now()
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
						if code != 200 || doc(raw)["schema"] != "dhnt.today/v1" {
							diagnostic := todayDiagnostic()
							panic(fmt.Sprintf("GET /app/apps/today/data.json -> HTTP %d body=%q; %s", code, raw, diagnostic))
						}
					}
					detail = "shipped install; shaped server; console and owner data via " + ownerVendor
				case "create":
					dir := filepath.Join(os.TempDir(), "created-"+s.Name)
					name := "created-" + s.Name
					if name == teamApp {
						clubCreationFailure = attempt(func() {
							run(append([]string{"/tools/" + teamOwnerVendor, "--cli"}, starterArgs("club", "source", dir)...)...)
							run("/tools/"+teamOwnerVendor, "--cli", "app", "add", name, "--type", "shaped", "--source", dir)
						})
						if clubCreationFailure != "" {
							panic(clubCreationFailure)
						}
					} else {
						starterCommand(s.Name, "source", dir)
						run("bashy", "app", "add", name, "--type", "shaped", "--source", dir)
					}
					registration(name)
					readVendor := ownerVendor
					if name == teamApp {
						readVendor = teamOwnerVendor
					}
					raw := readStarter(s, name, owner, readVendor)
					check(strings.Contains(string(raw), s.Original), "new app retains starter data")
					detail = "shipped source; new shaped app " + name + " serves starter data"
				case "shape":
					serve(s.Name)
					before := readStarter(s, s.Name, owner, ownerVendor)
					id := wish(s, "owner", owner, ownerVendor)
					verifyCandidate(s.Name, id)
					var results []string
					failed := false
					sub := func(name string, f func()) {
						started := time.Now()
						failure := attempt(f)
						result := "PASS"
						if failure != "" {
							result = "FAIL"
							failed = true
						}
						fmt.Printf("SUBSTEP %s/shape %s result=%s dur=%.3fs detail=%s\n", s.Name, name, result, time.Since(started).Seconds(), failure)
						results = append(results, name+"="+result+" "+failure)
					}
					sub("preview", func() { previewCandidate(s, id) })
					sub("approve", func() { approve(s.Name, id) })
					sub("live read", func() {
						failure := attempt(func() { awaitData(s, owner, s.Changed("owner")) })
						if failure != "" && s.Name == "today" {
							code, last := as(owner, "GET", "/app/apps/today/"+s.Endpoint, "", nil)
							failure += fmt.Sprintf("; live before the wish=%q, live now HTTP %d %q; the preview serves the edit, so the live server did not pick up the activated version's view.json", firstLine(before), code, firstLine(last))
							panic(failure)
						}
						if failure != "" {
							panic(failure)
						}
					})
					sub("undo", func() { shapeResult(owner, s.Name, "shape_undo", map[string]any{}) })
					sub("undo read", func() { awaitRestore(s, before) })
					detail = "wish via " + ownerVendor + "; verify=PASS; " + strings.Join(results, "; ")
					if failed {
						panic(detail)
					}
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
						var raw string
						failure := attempt(func() { raw = starterCommand("today", "--json") })
						if failure != "" {
							panic(defaultsConsequence(failure))
						}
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
	failed, consequences := 0, 0
	for _, r := range rows {
		fmt.Printf("%-12s %-7s %-14s %s\n", r.starter, r.step, r.result, r.detail)
		if r.result == "FAIL" {
			failed++
			if strings.Contains(r.detail, "consequence of the defaults row") {
				consequences++
			}
		}
	}
	if defaultsFailure != "" {
		fmt.Printf("SUMMARY defaults consequences: %d FAIL row(s) are consequences of the defaults row (included in %d total FAIL rows)\n", consequences, failed)
	}
	failed += typicalTeam(club, setupFailure, clubCreationFailure)
	failed += typicalCopy(club)
	if failed > 0 {
		fmt.Printf("FAIL hosted starters across vendors: %d row(s) failed\n", failed)
		os.Exit(1)
	}
	fmt.Println(pass)
}

func registration(name string) {
	defer logDuration("registration " + name)()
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
	defer logDuration("serve " + name)()
	if mounted[name] {
		return
	}
	port := mcpPorts[name]
	run("outpost", "apps", "add", name, "--url", "http://"+console+"/"+name, "--require-login", "--trust-cloud-identity", "--mcp-port", port)
	startSiteMCP(name)
	mounted[name] = true
}

func startSiteMCP(name string) {
	port := mcpPorts[name]
	siteMCPCommands[name] = start("bashy", "mcp", "serve", "--transport", "http", "--tools", "site", "--outpost", "--site-app", name, "--listen", "127.0.0.1:"+port)
	ready("127.0.0.1:" + port)
}
func readStarter(s fixtures.Starter, name, user, vendor string) []byte {
	defer logDuration("read " + name + " via " + vendor)()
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
func delegateDiagnostics(app, tool string, before []byte) string {
	after, _ := os.ReadFile(fixtures.Diagnostics)
	diagnostics := "(no delegate/stub output)"
	if len(after) > len(before) {
		diagnostics = string(after[len(before):])
		fmt.Printf("DELEGATE %s/%s\n%s\n", app, tool, diagnostics)
	}
	return diagnostics
}

func shapeResult(user, app, tool string, args map[string]any) map[string]any {
	before, _ := os.ReadFile(fixtures.Diagnostics)
	res, code := mcp(user, app, tool, args)
	diagnostics := delegateDiagnostics(app, tool, before)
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
	candidateUsers[id], _ = result["principal"].(string)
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
		return probeError(code, raw)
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
		return probeError(code, raw)
	})
	if err != nil {
		panic(err)
	}
}

// Verification errors can discard the structured candidate at the MCP layer.
// Fetch it again so the verdict includes the check name and captured output.
func verifyCandidate(app, id string) {
	defer logDuration("verify candidate " + app)()
	failure := attempt(func() {
		verified := shapeResult(owner, app, "shape_verify", map[string]any{"id": id})
		verdict, _ := verified["verdict"].(map[string]any)
		check(verdict["pass"] == true, "trusted verifier passed: %v", verified)
	})
	if failure == "" {
		return
	}
	var candidate map[string]any
	showFailure := attempt(func() { candidate = shapeResult(owner, app, "shape_show", map[string]any{"id": id}) })
	raw, _ := json.Marshal(candidate)
	fmt.Printf("CANDIDATE after failed verify %s/%s: %s; show error=%s\n", app, id, raw, showFailure)
	cliDetail := ""
	if app == "today" {
		for _, verb := range []string{"show", "verify"} {
			output := ""
			cliFailure := attempt(func() {
				user := candidateUsers[id]
				check(user != "", "candidate records the MCP principal for CLI diagnostics")
				args := []string{"bashy", "shape", verb, app, id, "--user", user}
				if verb == "show" {
					args = append(args, "--json")
				}
				output = run(args...)
			})
			cliDetail += fmt.Sprintf("; CLI %s output=%s error=%s", verb, output, cliFailure)
		}
	}
	panic(defaultsConsequence(fmt.Sprintf("%s; shape_show=%s; show error=%s%s", failure, raw, showFailure, cliDetail)))
}

func previewCandidate(s fixtures.Starter, id string) {
	// The owner on the host previews with the CLI and gets the console's
	// loopback URL. Through the outpost (site MCP) every caller, the owner
	// included, gets the app-route address instead (Sprint 840, 87336fb2);
	// the member probe below covers that path.
	user := candidateUsers[id]
	check(user != "", "candidate records the wisher's principal for the on-host preview")
	preview := doc([]byte(run("bashy", "shape", "preview", s.Name, id, "--user", user, "--json")))
	raw, _ := json.Marshal(preview)
	fmt.Printf("PREVIEW %s/%s: %s\n", s.Name, id, raw)
	address, _ := preview["url"].(string)
	u, err := url.Parse(address)
	check(err == nil && u.Path != "" && strings.HasSuffix(u.Path, "/"), "preview returns a directory URL: %s", raw)
	check(u.Scheme == "http" && u.Host == console, "preview uses configured console: %s", raw)
	endpoint := *u
	endpoint.Path += s.Endpoint
	endpoint.RawPath = ""
	// Both probes run once. A refusal is evidence, not a reason to poll.
	probe := func(name string, get func(string) (int, []byte), root, document string) string {
		started := time.Now()
		var evidence []string
		failed := false
		for i, address := range []string{root, document} {
			failure := attempt(func() {
				code, body := get(address)
				evidence = append(evidence, fmt.Sprintf("GET %s -> HTTP %d body=%q", address, code, body))
				valid := code == 200
				if i == 0 {
					valid = valid && strings.Contains(strings.ToLower(string(body)), "<html")
				}
				if i == 1 {
					valid = valid && doc(body) != nil && strings.Contains(string(body), s.Changed("owner"))
				}
				if !valid {
					failed = true
				}
			})
			if failure != "" {
				failed = true
				evidence = append(evidence, failure)
			}
		}
		result := "PASS"
		if failed {
			result = "FAIL"
		}
		detail := strings.Join(evidence, "; ")
		fmt.Printf("SUBSTEP %s/shape %s result=%s dur=%.3fs detail=%s\n", s.Name, name, result, time.Since(started).Seconds(), detail)
		if failed {
			return detail
		}
		return ""
	}
	failure := probe("preview-owner", localOwnerGet, address, endpoint.String())
	// Through the mount: a member's shape_preview answers with the app's
	// outpost route, never the loopback console address; that route serves
	// the candidate to the member and refuses the outsider with cause and fix.
	mountStarted := time.Now()
	mountFailure := attempt(func() {
		run("bashy", "shape", "scope", "set", "edit", "--app", s.Name, "--circle", "company", "--group", "support")
		memberPreview := shapeResult(member, s.Name, "shape_preview", map[string]any{"id": id})
		memberRaw, _ := json.Marshal(memberPreview)
		fmt.Printf("PREVIEW member %s/%s: %s\n", s.Name, id, memberRaw)
		appRoute, _ := memberPreview["url"].(string)
		check(appRoute != "" && strings.Contains(appRoute, ".shape/preview/"+id+"/"), "member preview returns an app-route URL: %s", memberRaw)
		check(!strings.Contains(appRoute, console+"/shape/") && !strings.Contains(appRoute, "/shape/"+s.Name+"/preview/"), "member preview is not the loopback console URL: %s", appRoute)
		mountPath := appRoute
		if parsed, err := url.Parse(appRoute); err == nil && parsed.Host != "" {
			mountPath = parsed.Path
		}
		if !strings.HasPrefix(mountPath, "/") {
			mountPath = "/app/" + s.Name + "/" + strings.TrimPrefix(mountPath, "./")
		}
		if strings.HasPrefix(mountPath, "/shape/") {
			mountPath = "/app/" + s.Name + "/.shape/preview/" + id + "/"
		}
		check(strings.Contains(mountPath, "/app/"+s.Name+"/.shape/preview/"+id+"/"), "member preview route is the app mount: %s", mountPath)
		if !strings.HasSuffix(mountPath, "/") {
			mountPath += "/"
		}
		code, body := as(member, "GET", mountPath, "", nil)
		check(code == 200 && strings.Contains(strings.ToLower(string(body)), "<html"), "member preview page through the mount: HTTP %d body=%q", code, firstLine(body))
		code, body = as(member, "GET", mountPath+s.Endpoint, "", nil)
		check(code == 200 && doc(body) != nil && strings.Contains(string(body), s.Changed("owner")), "member preview JSON through the mount: HTTP %d body=%q", code, firstLine(body))
		code, body = as(outsider, "GET", mountPath, "", nil)
		// An outsider is refused by the outpost before the console's preview
		// gate (not admitted to the app; invitation fix), a member without
		// edit scope by the console (preview needs edit scope). Either way
		// the body names the cause and the fix.
		refusal := string(body)
		check((code == 401 || code == 403) && strings.Contains(refusal, "Fix:") &&
			(strings.Contains(refusal, "not admitted to app") || strings.Contains(refusal, "candidate preview")),
			"outsider preview refused with cause and fix: HTTP %d body=%q", code, firstLine(body))
	})
	mountResult := "PASS"
	if mountFailure != "" {
		mountResult = "FAIL"
	}
	fmt.Printf("SUBSTEP %s/shape %s result=%s dur=%.3fs detail=%s\n", s.Name, "preview-through-mount", mountResult, time.Since(mountStarted).Seconds(), mountFailure)
	check(failure == "", "candidate preview at returned URL; shape_preview=%s; %s", raw, failure)
	check(mountFailure == "", "candidate preview through the app mount; %s", mountFailure)
}

// Only attribute a downstream failure when it names an unregistered command
// that the defaults script supplies. A failed defaults row alone is not proof.
func defaultsConsequence(detail string) string {
	if defaultsFailure == "" {
		return detail
	}
	if missingCommand(detail, "apps") {
		return detail + "; consequence of the defaults row: apps is registered by defaults"
	}
	return detail
}

func todayDiagnostic() string {
	var output string
	failure := attempt(func() {
		output = starterCommand("today", "--json")
	})
	command := "bashy today --json"
	if defaultsFailure != "" {
		command = "source " + command
	}
	detail := defaultsConsequence(command + " succeeded: " + output)
	if failure != "" {
		detail = defaultsConsequence(command + ": " + failure)
	}
	// The server invokes the registered command, even when the harness installs
	// from source. Distinguish that missing entry point from a failing source.
	if defaultsFailure != "" {
		registrationFailure := attempt(func() { run("bashy", "commands", "show", "today", "--json") })
		if registrationFailure != "" {
			detail += "; Today server entry point: " + registrationFailure
			if missingCommand(registrationFailure, "today") {
				detail += "; consequence of the defaults row: server calls bashy today, which defaults registers"
			}
		}
	}
	return detail
}

func missingCommand(detail, command string) bool {
	// Keep the command adjacent to the refusal: unrelated command errors and
	// app paths in a candidate dump do not establish defaults causality.
	name := regexp.QuoteMeta(command)
	pattern := `(?i)((?:unknown command|no command)[ :'"]+` + name + `\b|\b` + name +
		`['": ]+(command not found|not found|not registered)|exec: ['"]` + name +
		`['"]: executable file not found)`
	return regexp.MustCompile(pattern).MatchString(detail)
}
