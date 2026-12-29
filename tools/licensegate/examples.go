// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	exampleScope    = "internal/agentos/adapterembed/examples-scope.txt"
	defaultCommands = "bundled/defaults/bashy-defaults.bsh"
)

var recheckDate = regexp.MustCompile(`(?i)read again by (\d{4}-\d{2}-\d{2})`)

// checkExamples reads the line that every example bashy sets up by name, and
// every row of the default commands, must have: "record" with the file that holds what was read, "none" with the
// reason why nothing needs a record, or "out" with the reason why a new
// computer does not get it. A missing line, record or name in the record, and
// a record past its recheck date, are findings. So is a default command marked
// "out" without the "+" that keeps it off a new computer, or the reverse. A tree
// without examples has none.
func checkExamples(root string, now time.Time) ([]Finding, error) {
	index, err := os.ReadFile(filepath.Join(root, "internal", "agentos", "adapterembed", "examples-index.txt"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	scope, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(exampleScope)))
	if err != nil {
		return nil, err
	}
	var found []Finding
	bad := func(name, format string, args ...any) {
		found = append(found, Finding{
			Module: "example", File: name, Path: exampleScope, License: "no record", Class: LicenseUnknown,
			Error: fmt.Sprintf(format, args...),
		})
	}
	lines := func(data []byte) []string {
		return strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	}
	mark := map[string]string{}
	for _, line := range lines(scope) {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.SplitN(line, "|", 3)
		if len(f) != 3 || f[2] == "" || mark[f[0]] != "" {
			bad(f[0], "want one line NAME|record, none or out|TEXT, got %q", line)
			continue
		}
		mark[f[0]] = f[1]
		switch f[1] {
		case "none", "out":
		case "record":
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f[2])))
			if err != nil {
				bad(f[0], "cannot read its record: %v", err)
				continue
			}
			if !strings.Contains(string(data), "`"+f[0]+"`") {
				bad(f[0], "%s does not name it: read its licences and terms at the source and add them", f[2])
			}
			m := recheckDate.FindStringSubmatch(string(data))
			if m == nil {
				bad(f[0], "%s has no line \"Read again by YYYY-MM-DD\"", f[2])
			} else if by, err := time.Parse(time.DateOnly, m[1]); err != nil || now.After(by.AddDate(0, 0, 1)) {
				bad(f[0], "%s is out of date (%s): read the sources again and set a new date", f[2], m[1])
			}
		default:
			bad(f[0], "unknown mark %q; use record, none or out", f[1])
		}
	}
	for _, line := range lines(index) {
		if name, _, ok := strings.Cut(line, "|"); ok && !strings.HasPrefix(line, "#") && mark[name] == "" {
			bad(name, "no line in %s: read its licences and terms first, then add one", exampleScope)
		}
	}
	defaults, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(defaultCommands)))
	if err != nil {
		return nil, err
	}
	_, rows, ok := strings.Cut(strings.ReplaceAll(string(defaults), "\r\n", "\n"), "DEFAULT_COMMANDS=\"")
	rows, _, closed := strings.Cut(rows, "\"\n")
	if !ok || !closed || rows == "" {
		return nil, fmt.Errorf("no DEFAULT_COMMANDS list in %s", defaultCommands)
	}
	for _, row := range strings.Split(rows, "\n") {
		name, _, _ := strings.Cut(row, "|")
		name, onRequest := strings.CutPrefix(name, "+")
		switch {
		case name == "":
		case mark[name] == "":
			bad(name, "no line in %s: read its licences and terms first, then add one", exampleScope)
		case onRequest != (mark[name] == "out"):
			bad(name, "marked %s, but its row in %s says otherwise: a row starts with + when, and only when, its mark is out", mark[name], defaultCommands)
		}
	}
	return found, nil
}
