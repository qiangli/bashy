// Package gitconformance parses TAP output from the unmodified git test suite
// into one line per test name (PASS, FAIL, REFUSED, SKIP) for Sprint 980.
package gitconformance

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// Status is the per-test classification recorded by the Sprint 980 baseline.
type Status string

const (
	StatusPass    Status = "PASS"
	StatusFail    Status = "FAIL"
	StatusRefused Status = "REFUSED"
	StatusSkip    Status = "SKIP"
)

// Result holds one test outcome keyed by script and test name.
type Result struct {
	Script string
	Name   string
	Status Status
}

// ParseTAP reads combined TAP output produced by tools/gitconformance/run.sh
// (delimited by "### SCRIPT <name>" lines) and returns one Result per test.
func ParseTAP(r io.Reader) []Result {
	var out []Result
	script := ""
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if after, ok := strings.CutPrefix(line, "### SCRIPT "); ok {
			script = strings.TrimSpace(after)
			continue
		}
		if strings.HasPrefix(line, "ok ") {
			name, directive := splitTAP(line[3:])
			st := StatusPass
			if strings.Contains(strings.ToLower(directive), "skip") {
				st = StatusSkip
			}
			out = append(out, Result{Script: script, Name: name, Status: st})
		} else if strings.HasPrefix(line, "not ok ") {
			name, directive := splitTAP(line[7:])
			st := StatusFail
			if strings.Contains(strings.ToLower(directive), "refused") {
				st = StatusRefused
			}
			out = append(out, Result{Script: script, Name: name, Status: st})
		}
	}
	return out
}

func splitTAP(rest string) (name, directive string) {
	// Drop leading test number.
	if i := strings.IndexByte(rest, ' '); i >= 0 {
		rest = strings.TrimSpace(rest[i+1:])
	}
	rest = strings.TrimPrefix(rest, "- ")
	if idx := strings.Index(rest, " # "); idx >= 0 {
		return strings.TrimSpace(rest[:idx]), strings.TrimSpace(rest[idx+3:])
	}
	return strings.TrimSpace(rest), ""
}

// Format renders one deterministic line per test result.
func Format(results []Result) string {
	var b strings.Builder
	for _, res := range results {
		fmt.Fprintf(&b, "%s | %s | %s\n", res.Script, res.Name, res.Status)
	}
	return b.String()
}
