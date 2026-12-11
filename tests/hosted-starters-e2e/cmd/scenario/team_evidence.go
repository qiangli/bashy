package main

import (
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"strings"
)

type teamExchange struct {
	person                                          teamPerson
	method, target, tool, status, contentType, body string
}

func teamMCPDocument(body string) map[string]any {
	var fallback map[string]any
	sawData := false
	for _, line := range strings.Split(body, "\n") {
		data, ok := strings.CutPrefix(strings.TrimSuffix(line, "\r"), "data:")
		if !ok {
			continue
		}
		sawData = true
		data = strings.TrimSpace(data)
		if parsed := doc([]byte(data)); parsed != nil {
			if _, hasResult := parsed["result"]; hasResult {
				return parsed
			}
			if _, hasError := parsed["error"]; hasError {
				return parsed
			}
			if fallback == nil {
				fallback = parsed
			}
		}
	}
	if sawData {
		return fallback
	}
	return doc([]byte(body))
}

func isJSONRPCObject(parsed map[string]any) bool {
	if parsed == nil {
		return false
	}
	if parsed["jsonrpc"] != "2.0" {
		// Accept envelopes that carry a result or error even when the
		// version field is omitted by a transport wrapper.
		_, hasResult := parsed["result"]
		_, hasError := parsed["error"]
		if !hasResult && !hasError {
			return false
		}
	}
	_, hasResult := parsed["result"]
	_, hasError := parsed["error"]
	return hasResult || hasError
}

func mcpBodyIsJSONRPC(body, contentType string) bool {
	kind, _, _ := mime.ParseMediaType(contentType)
	if kind == "text/event-stream" {
		saw := false
		for _, line := range strings.Split(body, "\n") {
			data, ok := strings.CutPrefix(strings.TrimSuffix(line, "\r"), "data:")
			if !ok {
				continue
			}
			data = strings.TrimSpace(data)
			if data == "" {
				continue
			}
			saw = true
			if !isJSONRPCObject(doc([]byte(data))) {
				return false
			}
		}
		return saw
	}
	return isJSONRPCObject(doc([]byte(body)))
}

func (e teamExchange) mediaType() string {
	kind, _, _ := mime.ParseMediaType(e.contentType)
	return kind
}

func (e teamExchange) rendered() bool {
	trimmed := strings.TrimSpace(strings.TrimPrefix(e.body, "\ufeff"))
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "<!doctype") || strings.HasPrefix(lower, "<html") {
		return true
	}
	return e.mediaType() == "text/html" ||
		strings.HasPrefix(http.DetectContentType([]byte(e.body)), "text/html")
}

func (e teamExchange) result() map[string]any {
	if e.tool == "" {
		return nil
	}
	result, _ := teamMCPDocument(e.body)["result"].(map[string]any)
	return result
}

func (e teamExchange) isJSON() bool {
	if e.rendered() {
		return false
	}
	kind := e.mediaType()
	if e.method == "CLI" {
		return json.Valid([]byte(e.body))
	}
	if e.tool != "" {
		// MCP over streamable HTTP: application/json carrying JSON (a
		// JSON-RPC envelope, or a stated-cause JSON refusal in front of
		// it), or text/event-stream whose data: lines are JSON-RPC.
		// A JSON-RPC error or an isError result still counts as data.
		if kind == "text/event-stream" {
			return mcpBodyIsJSONRPC(e.body, e.contentType)
		}
		if kind == "application/json" || strings.HasSuffix(kind, "+json") || kind == "" {
			if json.Valid([]byte(e.body)) {
				return true
			}
			return mcpBodyIsJSONRPC(e.body, e.contentType)
		}
		return mcpBodyIsJSONRPC(e.body, e.contentType)
	}
	if kind == "application/json" || strings.HasSuffix(kind, "+json") {
		return json.Valid([]byte(e.body))
	}
	return structured(e.result()) != nil
}

func (e teamExchange) detail() string {
	target := e.target
	if e.tool != "" {
		target += " " + e.tool
	}
	return fmt.Sprintf("%s (%s) %s %s %s content-type=%q body=%q",
		e.person.name, e.person.vendor, e.method, target, e.status, e.contentType, e.body)
}

func teamDataWithoutView(exchanges []teamExchange, setupReady bool) (string, string) {
	counts := map[string]int{}
	var nonJSON []string
	for _, e := range exchanges {
		if e.person.name == "D" {
			continue
		}
		counts[e.person.name]++
		if !e.isJSON() {
			nonJSON = append(nonJSON, e.detail())
		}
	}
	detail := fmt.Sprintf("replies A=%d B=%d C=%d; non-JSON=%d", counts["A"], counts["B"], counts["C"], len(nonJSON))
	if len(nonJSON) != 0 {
		return "RED", detail + ": " + strings.Join(nonJSON, "; ")
	}
	if !setupReady {
		return "RED", detail + "; team setup incomplete"
	}
	return "PASS", detail
}

func teamNothingRendered(exchanges []teamExchange, setupReady bool) (string, string) {
	var toolResults, candidates, requests, clubData, other int
	var rendered []string
	for _, e := range exchanges {
		if e.person.name == "A" {
			continue
		}
		if e.rendered() {
			rendered = append(rendered, e.detail())
			continue
		}
		if result := e.result(); result != nil {
			toolResults++
			value, _ := structured(result)["result"].(map[string]any)
			switch {
			case value["kind"] == "request" && textField(value, "id") != "":
				requests++
			case e.tool == "shape_wish" && textField(value, "id") != "":
				candidates++
			}
		} else if e.method == http.MethodGet && doc([]byte(e.body))["schema"] != nil {
			clubData++
		} else if strings.HasPrefix(e.status, "HTTP=") {
			other++
		}
	}
	detail := fmt.Sprintf("to B/C/D: tool results=%d (candidates=%d requests=%d), club data=%d, other replies=%d; rendered=%d",
		toolResults, candidates, requests, clubData, other, len(rendered))
	if len(rendered) != 0 {
		return "RED", detail + ": " + strings.Join(rendered, "; ")
	}
	if !setupReady {
		return "RED", detail + "; team setup incomplete"
	}
	return "PASS", detail
}
