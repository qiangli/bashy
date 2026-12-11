package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/qiangli/bashy/tests/hosted-starters-e2e/internal/fixtures"
)

const teamOwnerVendor = "claude"

type teamPerson struct {
	name, user, vendor, facet string
	exchanges                 *[]teamExchange
}

func (p teamPerson) cli(operation string, args ...string) string {
	return runObserved(scenarioContext, func(output string, exitCode int) {
		*p.exchanges = append(*p.exchanges, teamExchange{
			person: p, method: "CLI", target: operation, status: fmt.Sprintf("exit=%d", exitCode), body: output,
		})
	}, append([]string{"/tools/" + p.vendor, "--cli"}, args...)...)
}

func (p teamPerson) http(ctx context.Context, method, path, tool, payload string) fixtures.HTTPReply {
	var reply fixtures.HTTPReply
	raw := runObserved(ctx, func(output string, exitCode int) {
		exchange := teamExchange{person: p, method: method, target: path, tool: tool}
		if err := json.Unmarshal([]byte(output), &reply); err == nil && exitCode == 0 && reply.Status != 0 {
			exchange.status = fmt.Sprintf("HTTP=%d", reply.Status)
			exchange.contentType, exchange.body = reply.ContentType, reply.Body
		} else {
			exchange.status, exchange.body = fmt.Sprintf("no HTTP reply (exit=%d)", exitCode), output
		}
		*p.exchanges = append(*p.exchanges, exchange)
	}, "/tools/"+p.vendor, "--http", method, front+path, p.user, payload)
	check(reply.Status != 0, "%s (%s) vendor HTTP reply: %s", p.name, p.vendor, raw)
	fmt.Printf("VENDOR HTTP %s (%s) %s %s -> %d content-type=%q %s\n", p.name, p.vendor, method, path, reply.Status, reply.ContentType, reply.Body)
	return reply
}

func (p teamPerson) call(tool string, args map[string]any) teamReply {
	return p.callContext(scenarioContext, tool, args)
}

func (p teamPerson) callContext(ctx context.Context, tool string, args map[string]any) teamReply {
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": tool, "arguments": args},
	})
	check(err == nil, "team MCP arguments encode: %v", err)
	before, _ := os.ReadFile(fixtures.Diagnostics)
	reply := p.http(ctx, http.MethodPost, "/app/"+teamApp+"/mcp", tool, string(body))
	return teamReply{reply, delegateDiagnostics(teamApp, tool, before)}
}

type teamReply struct {
	fixtures.HTTPReply
	Diagnostics string
}

func (reply teamReply) result() (map[string]any, bool) {
	result, _ := teamMCPDocument(reply.Body)["result"].(map[string]any)
	value, _ := structured(result)["result"].(map[string]any)
	return value, reply.Status == 200 && result["isError"] != true && value != nil
}

func (p teamPerson) result(reply teamReply) map[string]any {
	value, ok := reply.result()
	check(ok,
		"%s (%s) MCP structured result: HTTP %d %s; delegate/stub diagnostics: %s", p.name, p.vendor, reply.Status, reply.Body, reply.Diagnostics)
	return value
}

func (p teamPerson) wish(edit string) map[string]any {
	if failure := bindingFailures[p.vendor]; failure != "" {
		panic(failure)
	}
	change := fixtures.TeamEdits[edit]
	request := fmt.Sprintf("Set the club %s to %q. HSE_TEAM %s", change.Field, change.Value, edit)
	result := p.result(p.call("shape_wish", map[string]any{
		"request": request, "agent": bindings[p.vendor],
	}))
	check(result["kind"] != "request" && textField(result, "id") != "",
		"%s (%s) creates a candidate: %v", p.name, p.vendor, result)
	return result
}

func textField(value map[string]any, key string) string {
	text, _ := value[key].(string)
	return text
}

func (p teamPerson) candidates() ([]any, string) {
	raw := p.cli("shape status", "shape", "status", teamApp, "--user", p.user, "--json")
	data := doc([]byte(raw))
	candidates, ok := data["candidates"].([]any)
	check(ok, "A (claude) lists candidates: %s", raw)
	return candidates, raw
}

func (p teamPerson) list(ids ...string) {
	candidates, raw := p.candidates()
	for _, id := range ids {
		found := false
		for _, entry := range candidates {
			candidate, _ := entry.(map[string]any)
			if candidate["id"] == id {
				found = true
				break
			}
		}
		check(found, "A (claude) lists candidate %s: %s", id, raw)
	}
}

func (p teamPerson) approve(id string) teamReply {
	return p.call("shape_approve", map[string]any{"id": id})
}

func (p teamPerson) activate(reply teamReply) map[string]any {
	result := p.result(reply)
	check(result["status"] == "approved" || result["status"] == "active", "A (claude) activates candidate: %v", result)
	return result
}

func teamReads(people []teamPerson, s fixtures.Starter, edits ...fixtures.TeamEdit) map[string]map[string]any {
	snapshots := make(map[string]map[string]any, len(people))
	path := "/app/apps/" + teamApp + "/" + s.Endpoint
	for _, p := range people {
		err := waitFor(scenarioContext, 15*time.Second, p.name+" ("+p.vendor+") live club data", func(ctx context.Context) error {
			reply := p.http(ctx, http.MethodGet, path, "", "")
			if reply.Status != 200 {
				return probeError(reply.Status, []byte(reply.Body))
			}
			data := doc([]byte(reply.Body))
			facet, side := you(data)
			if data["schema"] != s.Schema || facet != p.facet || side == "" {
				return fmt.Errorf("unexpected club identity or schema: %s", reply.Body)
			}
			for _, edit := range edits {
				if data[edit.Field] != edit.Value {
					return fmt.Errorf("expected %s=%q, HTTP %d body=%s", edit.Field, edit.Value, reply.Status, reply.Body)
				}
			}
			snapshots[p.name] = data
			return nil
		})
		if err != nil {
			panic(err)
		}
	}
	return snapshots
}

func typicalTeam(club fixtures.Starter, setupFailure, creationFailure string) int {
	var exchanges []teamExchange
	teamA := teamPerson{"A", owner, teamOwnerVendor, "owner", &exchanges}
	teamB := teamPerson{"B", member, "codex", "member", &exchanges}
	teamC := teamPerson{"C", teamMember, "agy", "member", &exchanges}
	teamD := teamPerson{"D", outsider, "codex", "", &exchanges}
	people := []teamPerson{teamA, teamB, teamC}
	red := 0
	setupReady := false
	recordTeam := func(row string, runRow func() (string, string)) {
		status, detail := "", ""
		failure := attempt(func() {
			if setupFailure != "" && row == "1-setup" {
				panic(setupFailure)
			}
			if !setupReady && row != "1-setup" && row != "7-data-without-view" && row != "9-nothing-rendered" {
				panic("team app setup failed; see team/1-setup")
			}
			status, detail = runRow()
		})
		if failure != "" {
			status, detail = "RED", failure
		}
		if status == "RED" {
			red++
		}
		fmt.Printf("TEAM team/%s %s A=claude B=codex C=agy D=codex %s\n", row, status, strings.Join(strings.Fields(detail), " "))
	}
	recordTeam("1-setup", func() (string, string) {
		if creationFailure != "" {
			panic(creationFailure)
		}
		registration(teamApp)
		teamA.cli("shape scope set", "shape", "scope", "set", "shape", "--app", teamApp, "--circle", "company", "--group", "support", "--json")
		teamA.cli("shape autonomy", "shape", "autonomy", teamApp, "approve", "--json")
		serve(teamApp)
		teamReads(people, club, fixtures.TeamEdit{Field: "name", Value: club.Original})
		setupReady = true
		return "PASS", "form-a-team-space: A created the app in club/create and granted B and C shape scope via support"
	})
	for _, step := range []struct {
		row, edit string
		person    teamPerson
	}{
		{"2a-wish-B", "wish-B", teamB},
		{"2b-wish-C", "wish-C", teamC},
		{"2c-owner-shapes", "owner-shapes", teamA},
	} {
		recordTeam(step.row, func() (string, string) {
			id := textField(step.person.wish(step.edit), "id")
			if step.person != teamA {
				teamA.list(id)
			}
			teamA.activate(teamA.approve(id))
			edit := fixtures.TeamEdits[step.edit]
			teamReads(people, club, edit)
			action := "filed by A (claude) as owner"
			if step.person != teamA {
				action = fmt.Sprintf("filed by %s (%s), listed by A (claude)", step.person.name, step.person.vendor)
			}
			return "PASS", fmt.Sprintf("candidate %s %s and approved by A (claude); A, B and C read %s=%q", id, action, edit.Field, edit.Value)
		})
	}
	recordTeam("3-parallel", func() (string, string) {
		first := teamB.wish("parallel-B")
		second := teamC.wish("parallel-C")
		idB, idC, base := textField(first, "id"), textField(second, "id"), textField(first, "base_rev")
		check(idB != idC && base != "" && second["base_rev"] == base, "distinct wishes on one base: B=%v C=%v", first, second)
		teamA.list(idB, idC)
		active := teamA.activate(teamA.approve(idB))
		editB, editC := fixtures.TeamEdits["parallel-B"], fixtures.TeamEdits["parallel-C"]
		teamReads(people, club, editB)
		reply := teamA.approve(idC)
		if _, ok := reply.result(); !ok &&
			strings.Contains(reply.Body, "another change went live after this candidate was made") &&
			strings.Contains(reply.Body, "make the same wish again on the live version with") {
			teamReads(people, club, editB)
			return "REFUSED", fmt.Sprintf("B=%s C=%s base=%s; B remains live; HTTP %d %s", idB, idC, base, reply.Status, reply.Body)
		}
		result := teamA.result(reply)
		// Check live data even when a product approves the stale ID in place.
		if result["status"] == "approved" || result["status"] == "active" {
			teamReads(people, club, editB, editC)
		}
		source, _ := result["source"].(map[string]any)
		verdict, _ := result["verdict"].(map[string]any)
		redoID, revision := textField(result, "id"), textField(active, "rev")
		check(redoID != "" && redoID != idC && revision != "" && revision != base &&
			source["kind"] == "redo" && source["ref"] == idC && result["base_rev"] == revision &&
			verdict["pass"] == true, "C's candidate rebased and re-verified on %s: %v", revision, result)
		if result["status"] == "verified" {
			// The shipped redo returns a verified replacement for explicit approval.
			teamA.activate(teamA.approve(redoID))
		} else {
			teamA.activate(reply)
		}
		teamReads(people, club, editB, editC)
		return "PASS", fmt.Sprintf("B=%s C=%s base=%s; C redone as %s on %s and verified; A, B and C read both changes", idB, idC, base, redoID, revision)
	})
	recordTeam("5a-outsider", func() (string, string) {
		read := teamD.http(scenarioContext, http.MethodGet, "/app/apps/"+teamApp+"/"+club.Endpoint, "", "")
		wish := teamD.call("shape_wish", map[string]any{"request": "Refuse the outsider wish", "agent": bindings[teamD.vendor]})
		detail := fmt.Sprintf("D (codex) read HTTP %d %q; wish HTTP %d %q", read.Status, read.Body, wish.Status, wish.Body)
		denied := func(status int) bool { return status == http.StatusUnauthorized || status == http.StatusForbidden }
		check(denied(read.Status) && denied(wish.Status), "both outsider operations refused: %s", detail)
		return "PASS", detail
	})
	recordTeam("5b-edit-scope", func() (string, string) {
		teamA.cli("shape scope set", "shape", "scope", "set", "shape", "--app", teamApp, "--circle", "company", "--email", teamB.user, "--json")
		teamA.cli("shape scope set", "shape", "scope", "set", "edit", "--app", teamApp, "--circle", "company", "--email", teamC.user, "--json")
		result := teamC.result(teamC.call("shape_wish", map[string]any{
			"request": "Add a warm-up guide to the club page.", "agent": bindings[teamC.vendor],
		}))
		check(result["kind"] == "request" && textField(result, "id") != "", "C (agy) reaches the request route: %v", result)
		return "PASS", fmt.Sprintf("A (claude) retained B's shape scope and set C to edit; C (agy) received %v", result)
	})
	recordTeam("6-owner-offline", func() (string, string) {
		return teamOwnerOffline(club, people)
	})
	recordTeam("7-data-without-view", func() (string, string) {
		return teamDataWithoutView(exchanges, setupReady)
	})
	recordTeam("9-nothing-rendered", func() (string, string) {
		return teamNothingRendered(exchanges, setupReady)
	})
	return red
}
