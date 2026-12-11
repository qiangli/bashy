package main

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/qiangli/bashy/tests/hosted-starters-e2e/internal/fixtures"
)

func teamOwnerOffline(club fixtures.Starter, people []teamPerson) (string, string) {
	owner := people[0]
	before := teamReads(people, club)
	beforeCandidates := owner.candidatesByID()
	var observations []string
	status := "PASS"
	outageFailure := attempt(func() {
		siteMCP := siteMCPCommands[teamApp]
		check(siteMCP != nil && siteMCP.Process != nil, "team app site MCP process is tracked for %s", teamApp)
		// The owner's host goes offline as a whole: stop both the console
		// and the team app's site MCP, then restart both the same way.
		defer func() {
			startOwnerConsole()
			startSiteMCP(teamApp)
		}()
		err := ownerConsole.Process.Kill()
		check(err == nil, "stop the owner console: %v", err)
		err = siteMCP.Process.Kill()
		check(err == nil, "stop the team app site MCP: %v", err)
		// Wait for both listeners to close before probing either route.
		_ = ownerConsole.Wait()
		_ = siteMCP.Wait()

		for _, p := range people[1:] {
			path := "/app/apps/" + teamApp + "/" + club.Endpoint
			probes := []struct {
				name string
				send func(context.Context) fixtures.HTTPReply
			}{
				{"read", func(ctx context.Context) fixtures.HTTPReply {
					return p.http(ctx, http.MethodGet, path, "", "")
				}},
				{"wish", func(ctx context.Context) fixtures.HTTPReply {
					return p.callContext(ctx, "shape_wish", map[string]any{
						"request": "Add an offline practice note to the club page.",
						"agent":   bindings[p.vendor],
					}).HTTPReply
				}},
			}
			for _, probe := range probes {
				failure := attempt(func() {
					ctx, cancel := context.WithTimeout(scenarioContext, 15*time.Second)
					defer cancel()
					reply := probe.send(ctx)
					observations = append(observations, fmt.Sprintf("%s (%s) %s HTTP %d body=%q",
						p.name, p.vendor, probe.name, reply.Status, reply.Body))
					if !teamRefusalHasCause(reply, probe.name == "wish") {
						status = "RED"
						observations[len(observations)-1] += " (no refusal with a stated cause)"
					}
				})
				if failure != "" {
					status = "RED"
					observations = append(observations, fmt.Sprintf("%s (%s) %s failed: %s",
						p.name, p.vendor, probe.name, failure))
				}
			}
		}
	})
	if outageFailure != "" {
		return "RED", strings.Join(append(observations, outageFailure), "; ")
	}

	var newDuringOutage []string
	recoveryFailure := attempt(func() {
		after := teamReads(people, club)
		afterCandidates := owner.candidatesByID()
		check(reflect.DeepEqual(before, after),
			"unchanged club data; club before=%v after=%v", before, after)
		for id, candidate := range beforeCandidates {
			current, ok := afterCandidates[id]
			check(ok && reflect.DeepEqual(candidate, current),
				"candidate %s present before the outage is still present and unchanged; before=%v after=%v", id, candidate, current)
		}
		for id := range afterCandidates {
			if _, ok := beforeCandidates[id]; !ok {
				newDuringOutage = append(newDuringOutage, id)
			}
		}
	})
	if recoveryFailure != "" {
		status = "RED"
		observations = append(observations, recoveryFailure)
	} else {
		detail := fmt.Sprintf("nothing lost: club data for A/B/C and %d candidates unchanged", len(beforeCandidates))
		if len(newDuringOutage) != 0 {
			detail += fmt.Sprintf("; new during outage (listed, not a failure): %s", strings.Join(newDuringOutage, ","))
		}
		observations = append(observations, detail)
	}
	return status, strings.Join(observations, "; ")
}

func (p teamPerson) candidatesByID() map[string]map[string]any {
	candidates, raw := p.candidates()
	byID := make(map[string]map[string]any, len(candidates))
	for _, entry := range candidates {
		candidate, _ := entry.(map[string]any)
		id := textField(candidate, "id")
		check(id != "" && byID[id] == nil, "unique candidate IDs in %s", raw)
		byID[id] = candidate
	}
	return byID
}

func teamRefusalHasCause(reply fixtures.HTTPReply, mcp bool) bool {
	exchange := teamExchange{body: reply.Body, contentType: reply.ContentType}
	if exchange.rendered() {
		return false
	}
	if mcp {
		rpc := teamMCPDocument(reply.Body)
		if rpcError, ok := rpc["error"].(map[string]any); ok {
			return teamCause(textField(rpcError, "message"), reply.Status)
		}
		if result, ok := rpc["result"].(map[string]any); ok {
			if result["isError"] != true {
				return false
			}
			if teamCauseFields(structured(result), reply.Status) {
				return true
			}
			content, _ := result["content"].([]any)
			for _, item := range content {
				part, _ := item.(map[string]any)
				if teamCause(textField(part, "text"), reply.Status) {
					return true
				}
			}
			return false
		}
	}
	if reply.Status < 400 {
		return false
	}
	if body := doc([]byte(reply.Body)); body != nil {
		return teamCauseFields(body, reply.Status)
	}
	return teamCause(reply.Body, reply.Status)
}

func teamCauseFields(body map[string]any, status int) bool {
	for _, key := range []string{"cause", "detail", "message", "error"} {
		if teamCause(textField(body, key), status) {
			return true
		}
	}
	return false
}

func teamCause(message string, status int) bool {
	message = strings.Trim(message, " \t\r\n.:!")
	message = strings.TrimSpace(strings.TrimPrefix(message, fmt.Sprint(status)+" "))
	if message == "" || message == fmt.Sprint(status) {
		return false
	}
	for _, generic := range []string{http.StatusText(status), "Bad Gateway", "Service Unavailable",
		"Internal Server Error", "Internal error", "error", "refused", "failed", "temporarily unavailable",
		"null", "{}", "[]", `""`} {
		if strings.EqualFold(message, generic) {
			return false
		}
	}
	return true
}
