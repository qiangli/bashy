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
	for _, line := range strings.Split(body, "\n") {
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			body = data
		}
	}
	return doc([]byte(body))
}

func (e teamExchange) mediaType() string {
	kind, _, _ := mime.ParseMediaType(e.contentType)
	return kind
}

func (e teamExchange) rendered() bool {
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
	if e.method == "CLI" || kind == "application/json" || strings.HasSuffix(kind, "+json") {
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
