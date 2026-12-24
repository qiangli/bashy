// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/qiangli/bashy/tests/hosted-starters-e2e/internal/fixtures"
)

const (
	memberCopy     = "member-club"
	memberConsole  = "127.0.0.1:22750"
	copyEvent      = "member-copy-run"
	copyEventTitle = "Member copy relay run"
)

type copyHost struct {
	home, identity, vendor string
}

func newCopyHost(identity string) copyHost {
	dir, err := os.MkdirTemp(home, "copy-host-")
	check(err == nil, "isolated host home: %v", err)
	cfg := filepath.Join(dir, ".config", "outpost")
	err = os.MkdirAll(cfg, 0700)
	check(err == nil, "isolated pairing directory: %v", err)
	raw, _ := json.Marshal(map[string]string{"oauth2_email": identity})
	err = os.WriteFile(filepath.Join(cfg, "agent.json"), raw, 0600)
	check(err == nil, "isolated pairing: %v", err)
	// Reuse the runner's immutable adapters and toolchain. App registrations,
	// shape state, data, pairing and console session remain in the new home.
	cache := filepath.Join(dir, ".cache", "bashy")
	err = os.MkdirAll(cache, 0700)
	check(err == nil, "isolated host cache: %v", err)
	for _, name := range []string{"adapters", "bin"} {
		err = os.Symlink(filepath.Join(home, ".cache", "bashy", name), filepath.Join(cache, name))
		check(err == nil, "isolated host has offline %s: %v", name, err)
	}
	return copyHost{dir, identity, "codex"}
}

func (h copyHost) env(cmd *exec.Cmd) {
	if h.home != "" {
		cmd.Env = append(os.Environ(), "HOME="+h.home, "XDG_CONFIG_HOME="+filepath.Join(h.home, ".config"),
			"BASHY_HOME="+filepath.Join(h.home, ".bashy"), "BASHY_PRINCIPAL="+h.identity,
			"BASHY_APP_OPERATOR="+h.identity)
	}
}

func (h copyHost) serve(interval string) func() {
	cmd := exec.Command("bashy", "app", "serve", "--port", strings.Split(memberConsole, ":")[1])
	h.env(cmd)
	cmd.Env = append(cmd.Env, "BASHY_SHAPE_UPSTREAM_INTERVAL_SECONDS="+interval)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	err := cmd.Start()
	check(err == nil, "start member console: %v", err)
	return func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
}

// Capture the stub's stdout separately so refusals can carry both a JSON result
// and the CLI error. App add has a text response in this build.
type copyCLIResult struct {
	Exit   int    `json:"exit"`
	Output string `json:"stdout"`
	Error  string `json:"stderr"`
}

func (h copyHost) cli(parent context.Context, args ...string) copyCLIResult {
	return h.run(parent, true, args...)
}

func (h copyHost) run(parent context.Context, attended bool, args ...string) copyCLIResult {
	ctx, cancel := context.WithTimeout(parent, 80*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/tools/"+h.vendor, append([]string{"--cli"}, args...)...)
	h.env(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = &stdout, &stderr, time.Second
	if attended {
		done, err := onTerminal(cmd)
		check(err == nil, "a terminal for %s: %v", h.vendor, err)
		defer done()
	}
	err := cmd.Run()
	result := copyCLIResult{Output: stdout.String(), Error: stderr.String()}
	result.Exit = cmd.ProcessState.ExitCode()
	raw, _ := json.Marshal(result)
	fmt.Printf("COPY CLI %s %s %s\n", h.vendor, strings.Join(args, " "), raw)
	if ctx.Err() != nil || result.Exit < 0 || (result.Exit == 0 && err != nil) {
		panic(fmt.Sprintf("copy CLI failed: %v (context: %v); %s", err, ctx.Err(), raw))
	}
	return result
}

func (r copyCLIResult) object() map[string]any {
	value := doc([]byte(r.Output))
	check(r.Exit == 0 && value != nil, "CLI succeeded with JSON: %+v", r)
	return value
}

func (h copyHost) fetch(ctx context.Context, method, address, identity, mediaType, body string) (int, string) {
	args := []string{"fetch", "--json", "-X", method}
	if identity != "" {
		args = append(args, "-H", "X-Periscope-User: "+identity, "-H", "X-Forwarded-Prefix: /app/apps")
	}
	if body != "" {
		args = append(args, "-H", "Content-Type: "+mediaType, "-d", body)
	}
	reply := h.cli(ctx, append(args, address)...).object()
	status, ok := reply["status_code"].(float64)
	check(ok, "CLI HTTP status: %v", reply)
	return int(status), textField(reply, "body")
}

func copyRead(h copyHost, address, identity string, want ...string) string {
	status, body := h.fetch(scenarioContext, http.MethodGet, address, identity, "", "")
	check(status == http.StatusOK, "HTTP 200 from %s: %d %s", address, status, body)
	for _, value := range want {
		check(strings.Contains(body, value), "%s contains %q: %s", address, value, body)
	}
	return body
}

func (h copyHost) shape(principal, verb, app string, args ...string) map[string]any {
	argv := []string{"shape", verb, app, "--user", principal, "--json"}
	return h.cli(scenarioContext, append(argv, args...)...).object()
}

func (h copyHost) approveEdit(principal, app, edit string) map[string]any {
	change := fixtures.TeamEdits[edit]
	request := fmt.Sprintf("Set the club %s to %q. HSE_TEAM %s", change.Field, change.Value, edit)
	wish := h.shape(principal, "wish", app, request, "--agent", bindings[h.vendor])
	id := textField(wish, "id")
	check(id != "" && wish["kind"] != "request", "local wish created a candidate: %v", wish)
	verified := h.shape(principal, "verify", app, id)
	copyVerified(verified)
	approved := h.shape(principal, "approve", app, id)
	check(approved["status"] == "approved" && textField(approved, "rev") != "", "candidate approved: %v", approved)
	return approved
}

func copyVerified(candidate map[string]any) {
	verdict, _ := candidate["verdict"].(map[string]any)
	check(verdict["pass"] == true, "candidate has a passing trusted verdict: %v", candidate)
}

func noCopyData(dir string) {
	root := filepath.Join(dir, ".bashy", "shape", memberCopy)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() && entry.Name() == "data" {
			files, err := os.ReadDir(path)
			if err != nil {
				return err
			}
			if len(files) != 0 {
				return fmt.Errorf("member data directory contains %v", files)
			}
			return filepath.SkipDir
		}
		return nil
	})
	check(err == nil, "member has no persisted shared records: %v", err)
}

// The console saves a structured refusal for a specific upstream revision.
func (h copyHost) upstreamRefusal(upstream, previous string) map[string]any {
	pattern := filepath.Join(h.home, ".bashy", "shape-work", ".locks", memberCopy+"-*.upstream-refusal.json")
	paths, err := filepath.Glob(pattern)
	check(err == nil, "locate upstream refusal: %v", err)
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		result, _ := doc(raw)["result"].(map[string]any)
		if upstream != "" && previous != "" && result["status"] == "refused" &&
			result["upstream_revision"] == upstream && result["previous_revision"] == previous &&
			result["revision"] == previous && textField(result, "cause") != "" && textField(result, "fix") != "" {
			return result
		}
	}
	return nil
}

func typicalCopy(club fixtures.Starter) int {
	a := copyHost{vendor: teamOwnerVendor}
	var b copyHost
	var stop func()
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	ownerRoute := front + "/app/apps/" + teamApp
	copyRoute := "http://" + memberConsole + "/" + memberCopy
	snapshotRoute := front + "/app/" + teamApp
	var principal string
	var red int
	var taken, shaped, reapplied bool
	recordCopy := func(row string, probe func() (string, string)) {
		var status, detail string
		if failure := attempt(func() { status, detail = probe() }); failure != "" {
			status, detail = "RED", failure
		}
		if status == "RED" {
			red++
		}
		detail = strings.Join(strings.Fields(detail), " ")
		fmt.Printf("COPY copy/%s %s %s\n", row, status, detail)
		if row == "3-shape-local" {
			fmt.Printf("TEAM team/8-own-view %s A=claude B=codex C=agy D=codex %s\n", status, detail)
		}
	}
	needCopy := func() { check(taken, "member copy is registered (see copy/1-take)") }
	readView := func(h copyHost, address, identity, about string) {
		raw := copyRead(h, address+"/"+club.Endpoint, identity)
		data := doc([]byte(raw))
		check(data["schema"] == club.Schema && data["about"] == about, "%s club view about=%q: %s", address, about, raw)
	}
	recordCopy("1-take", func() (string, string) {
		local, err := user.Current()
		check(err == nil, "resolve local console principal: %v", err)
		principal = "os:" + local.Username
		b = newCopyHost(member)
		binding := b.cli(scenarioContext, "tools", "set", b.vendor, "--set", "cli.binary=/tools/"+b.vendor)
		check(binding.Exit == 0, "member Codex binding: %+v", binding)
		created := b.cli(scenarioContext, "app", "add", memberCopy, "--type", "shaped", "--source", snapshotRoute)
		check(created.Exit == 0, "one app add request took the copy: %+v", created)
		app := b.cli(scenarioContext, "app", "show", memberCopy, "--json").object()
		check(app["name"] == memberCopy && app["type"] == "shaped" && app["upstream"] == snapshotRoute,
			"copy registry retains the owning route: %v", app)
		// Keep manual pulls independent of the console timer.
		stop = b.serve("3600")
		ready(memberConsole)
		raw := copyRead(b, "http://"+memberConsole+"/api/apps", "", memberCopy)
		check(json.Valid([]byte(raw)), "member console published a JSON registry: %s", raw)
		taken = true

		d := newCopyHost(outsider)
		denied := d.cli(scenarioContext, "app", "add", "denied-club", "--type", "shaped", "--source", snapshotRoute)
		cause, fix, hasFix := strings.Cut(denied.Error, "Fix:")
		check(denied.Exit > 0 && hasFix && strings.TrimSpace(fix) != "" &&
			(strings.Contains(cause, "401") || strings.Contains(cause, "403") || strings.Contains(strings.ToLower(cause), "forbidden") ||
				strings.Contains(strings.ToLower(cause), "denied") || strings.Contains(strings.ToLower(cause), "does not admit")) &&
			strings.Contains(fix, "bashy member accept"),
			"outsider take refused with an access cause and fix: %+v", denied)
		return "PASS", "one Codex app add registered the copy on B's console; outsider refused: " + denied.Error
	})
	recordCopy("2-run-owner-data", func() (string, string) {
		needCopy()
		event := fmt.Sprintf(`{"id":%q,"title":%q,"date":%q}`, copyEvent, copyEventTitle, time.Now().UTC().AddDate(0, 0, 14).Format(time.DateOnly))
		status, body := a.fetch(scenarioContext, http.MethodPost, ownerRoute+"/api/events", owner, "application/json", event)
		check(status == http.StatusCreated && json.Valid([]byte(body)), "A created an event in the original app: HTTP %d %s", status, body)
		copyRead(b, copyRoute+"/", "", "<html", copyEventTitle)
		raw := copyRead(b, copyRoute+"/"+club.Endpoint, "", copyEvent, copyEventTitle)
		check(doc([]byte(raw))["schema"] == club.Schema, "copy serves shipped club JSON: %s", raw)

		formType := "application/x-www-form-urlencoded"
		join := url.Values{"name": {"Copy Member"}, "contact": {member}}.Encode()
		status, body = a.fetch(scenarioContext, http.MethodPost, ownerRoute+"/api/join", member, formType, join)
		check(status == http.StatusCreated && json.Valid([]byte(body)), "B joined on the owner's app: HTTP %d %s", status, body)
		rsvp := url.Values{"event": {copyEvent}, "contact": {member}, "status": {"going"}}.Encode()
		status, body = b.fetch(scenarioContext, http.MethodPost, copyRoute+"/api/rsvp", "", formType, rsvp)
		receipt := doc([]byte(body))
		id := textField(receipt, "id")
		check(status == http.StatusCreated && receipt["schema"] == "dhnt.order/v1" && receipt["status"] == "going" && id != "",
			"B's copy issued a going receipt: HTTP %d %s", status, body)
		ownerRSVPs := copyRead(a, ownerRoute+"/api/rsvps", owner, copyEvent, id)
		check(json.Valid([]byte(ownerRSVPs)), "A's records contain the same RSVP: %s", ownerRSVPs)
		noCopyData(b.home)
		return "PASS", fmt.Sprintf("event %s read in HTML and club.json; receipt %s written through B and read on A; B's app data is empty", copyEvent, id)
	})

	baseEdit := fixtures.TeamEdits["copy-move"].Value
	localEdit := fixtures.TeamEdits["copy-local"].Value
	ownerHeading := fixtures.TeamEdits["copy-reapply"].Value
	recordCopy("4-pull-unchanged", func() (string, string) {
		needCopy()
		previous := textField(b.shape(principal, "status", memberCopy), "active")
		approved := a.approveEdit(principal, teamApp, "copy-move")
		result := b.cli(scenarioContext, "shape", "pull", memberCopy, "--json").object()
		check(previous != "" && result["status"] == "moved" && result["previous_revision"] == previous &&
			result["revision"] != previous && result["upstream_revision"] == approved["rev"], "untouched copy moved to A's new version: %v", result)
		readView(b, copyRoute, "", baseEdit)
		return "PASS", fmt.Sprint(result)
	})
	recordCopy("3-shape-local", func() (string, string) {
		needCopy()
		beforeA := copyRead(a, ownerRoute+"/"+club.Endpoint, owner)
		beforeC := copyRead(copyHost{vendor: "agy"}, ownerRoute+"/"+club.Endpoint, teamMember)
		beforeData := copyRead(a, ownerRoute+"/organizer/api/records", owner)
		beforeQueue := a.shape(principal, "status", teamApp)["candidates"]
		approved := b.approveEdit(principal, memberCopy, "copy-local")
		readView(b, copyRoute, "", localEdit)
		copyRead(b, copyRoute+"/", "", localEdit)
		afterA := copyRead(a, ownerRoute+"/"+club.Endpoint, owner)
		afterC := copyRead(copyHost{vendor: "agy"}, ownerRoute+"/"+club.Endpoint, teamMember)
		afterData := copyRead(a, ownerRoute+"/organizer/api/records", owner)
		afterQueue := a.shape(principal, "status", teamApp)["candidates"]
		check(doc([]byte(beforeA)) != nil && doc([]byte(beforeC)) != nil && doc([]byte(beforeData)) != nil &&
			reflect.DeepEqual(doc([]byte(beforeA)), doc([]byte(afterA))) &&
			reflect.DeepEqual(doc([]byte(beforeC)), doc([]byte(afterC))) &&
			reflect.DeepEqual(doc([]byte(beforeData)), doc([]byte(afterData))) &&
			reflect.DeepEqual(beforeQueue, afterQueue),
			"A and C retained their views, A retained its records and queue: A=%s C=%s records=%s queue=%v", afterA, afterC, afterData, afterQueue)
		shaped = true
		return "PASS", fmt.Sprintf("B approved %s and sees %q; A's and C's views and A's records and queue are unchanged", approved["id"], localEdit)
	})
	recordCopy("5-pull-reapplied", func() (string, string) {
		check(shaped, "B has a local edit (see copy/3-shape-local)")
		approved := a.approveEdit(principal, teamApp, "copy-reapply")
		result := b.cli(scenarioContext, "shape", "pull", memberCopy, "--json").object()
		id := textField(result, "candidate")
		check(result["status"] == "reapplied" && result["upstream_revision"] == approved["rev"] && id != "",
			"member edit reapplied on the new owner version: %v", result)
		copyVerified(b.shape(principal, "show", memberCopy, id))
		readView(b, copyRoute, "", localEdit)
		copyRead(b, copyRoute+"/", "", localEdit, ownerHeading)
		reapplied = true
		return "PASS", fmt.Sprintf("%v; B's about text and A's new heading are visible", result)
	})
	recordCopy("6-pull-refused", func() (string, string) {
		check(reapplied, "verified combined version is live (see copy/5-pull-reapplied)")
		previous := textField(b.shape(principal, "status", memberCopy), "active")
		approved := a.approveEdit(principal, teamApp, "copy-conflict")
		raw := b.cli(scenarioContext, "shape", "pull", memberCopy, "--json")
		result := doc([]byte(raw.Output))
		cause, fix := textField(result, "cause"), textField(result, "fix")
		check(raw.Exit > 0 && result["status"] == "refused" && result["upstream_revision"] == approved["rev"] &&
			strings.Contains(cause, "reapply member changes") && fix != "" &&
			previous != "" && result["previous_revision"] == previous && result["revision"] == previous,
			"same-field conflict refused with cause and fix and retained the active revision: %+v", raw)
		current := b.shape(principal, "status", memberCopy)
		check(current["active"] == previous, "B retained the same active revision: %v", current)
		readView(b, copyRoute, "", localEdit)
		copyRead(b, copyRoute+"/", "", localEdit, ownerHeading)
		return "REFUSED", fmt.Sprintf("%s Fix: %s; B still serves %s", cause, fix, previous)
	})
	recordCopy("7-automatic", func() (string, string) {
		check(reapplied, "verified combined version is live (see copy/5-pull-reapplied)")
		previous := textField(b.shape(principal, "status", memberCopy), "active")
		stop()
		stop = nil
		stop = b.serve("3")
		ready(memberConsole)
		// Approve a brand-new owner view after the short-interval console starts.
		// The original about text restores the base of B's local patch.
		ownerRevision := textField(a.approveEdit(principal, teamApp, "copy-automatic"), "rev")
		autoHeading := fixtures.TeamEdits["copy-automatic"].Value
		var refusal map[string]any
		err := waitFor(scenarioContext, 50*time.Second, "member console automatic pull", func(ctx context.Context) error {
			status, page := b.fetch(ctx, http.MethodGet, copyRoute+"/", "", "", "")
			if status == http.StatusOK && strings.Contains(page, localEdit) {
				if strings.Contains(page, autoHeading) {
					refusal = nil
					return nil
				}
				if refusal = b.upstreamRefusal(ownerRevision, previous); refusal != nil && strings.Contains(page, ownerHeading) {
					return nil
				}
			}
			return fmt.Errorf("HTTP %d: expected B's about and the new A heading or a recorded refusal: %s", status, page)
		})
		check(err == nil, "copy updated without a pull request: %v", err)
		active := b.shape(principal, "status", memberCopy)
		if refusal != nil {
			check(active["active"] == previous, "automatic refusal retained B's active revision: %v", active)
			raw, _ := json.Marshal(refusal)
			fmt.Printf("COPY automatic refusal %s\n", raw)
			return "REFUSED", fmt.Sprintf("%s Fix: %s; B still serves %s", refusal["cause"], refusal["fix"], previous)
		}
		check(textField(active, "active") != "" && active["active"] != previous, "automatic pull changed B's active revision: %v", active)
		return "PASS", fmt.Sprintf("A approved %s; console polling activated %s with both edits visible", ownerRevision, active["active"])
	})
	recordCopy("8-detached-refused", func() (string, string) {
		needCopy()
		previous := textField(b.shape(principal, "status", memberCopy), "active")
		change := fixtures.TeamEdits["copy-local"]
		request := fmt.Sprintf("Set the club %s to %q. HSE_TEAM copy-local", change.Field, change.Value)
		raw := b.run(scenarioContext, false, "shape", "wish", memberCopy, "--user", principal, "--json", request, "--agent", bindings[b.vendor])
		const remedy = "Reopen the assistant in your terminal"
		check(raw.Exit > 0 && strings.Contains(raw.Output+raw.Error, "unattributed agent session") &&
			strings.Contains(raw.Output+raw.Error, remedy), "a wish without a terminal is refused with the way back: %+v", raw)
		current := b.shape(principal, "status", memberCopy)
		check(previous != "" && current["active"] == previous, "the refused wish left B's version alone: %v", current)
		return "REFUSED", "the same wish without a terminal: " + remedy
	})
	return red
}
