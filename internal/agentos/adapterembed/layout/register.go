// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package layout

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// The shapes a shipped register.sh spells `commands add` in. Anything else
// is a parser miss, which shipped_test.go reports by file so a new shape is
// added here rather than silently dropped from the index.
var (
	reCommandsAdd  = regexp.MustCompile(`commands add\s+("?\$\{?[A-Za-z_][A-Za-z0-9_]*\}?"?|[a-z0-9][a-z0-9._-]*)`)
	reLiteralName  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	reDefaultParam = regexp.MustCompile(`(?m)^\s*([A-Za-z_][A-Za-z0-9_]*)=\$\{1:-([a-z0-9][a-z0-9._-]*)\}`)
	reAssignment   = regexp.MustCompile(`(?m)^\s*([A-Za-z_][A-Za-z0-9_]*)=([a-z0-9][a-z0-9._-]*)\s*$`)
	reForSpec      = regexp.MustCompile(`(?s)for spec in ([^;]+);\s*do.*?IFS=: read -r ([A-Za-z_][A-Za-z0-9_]*)`)
	reWrapperFn    = regexp.MustCompile(`(?m)^([a-z_][a-z0-9_]*)\(\)\s*\{\s*\n\s*([A-Za-z_][A-Za-z0-9_]*)=\$1`)
	// VAR=$(reader "$here/LIST.yaml" …) … while IFS=… read -r NAME … done <<< "$VAR"
	reYamlRead = regexp.MustCompile(`(?m)^\s*([A-Za-z_][A-Za-z0-9_]*)=\$\([a-z_]+ "\$here/([a-z0-9_-]+\.yaml)"`)
	reYamlName = regexp.MustCompile(`(?m)^-\s+name:\s*([a-z0-9][a-z0-9._-]*)\s*$`)
)

// RegisterScriptNames extracts the names a register.sh registers through
// `commands add`. It reads the script statically, so it is portable and
// never runs anything; the shapes are the ones the shipped scripts use.
func RegisterScriptNames(data []byte) []string {
	return RegisterScriptNamesWith(data, nil)
}

// RegisterScriptNamesWith is RegisterScriptNames with the script's sibling
// data files (name → content) for the shape that reads its names from a
// YAML list beside it.
func RegisterScriptNamesWith(data []byte, siblings map[string][]byte) []string {
	text := string(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))
	seen := map[string]bool{}
	var names []string
	add := func(n string) {
		if reLiteralName.MatchString(n) && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for _, m := range reCommandsAdd.FindAllStringSubmatch(text, -1) {
		tok := m[1]
		if reLiteralName.MatchString(tok) {
			add(tok)
			continue
		}
		variable := strings.Trim(tok, `"${}`)
		for _, n := range resolveRegisterVariable(text, variable, siblings) {
			add(n)
		}
	}
	return names
}

func resolveRegisterVariable(text, variable string, siblings map[string][]byte) []string {
	var out []string
	for _, m := range reDefaultParam.FindAllStringSubmatch(text, -1) {
		if m[1] == variable {
			out = append(out, m[2])
		}
	}
	for _, m := range reAssignment.FindAllStringSubmatch(text, -1) {
		if m[1] == variable {
			out = append(out, m[2])
		}
	}
	for _, m := range reForSpec.FindAllStringSubmatch(text, -1) {
		if m[2] != variable {
			continue
		}
		for _, word := range strings.Fields(m[1]) {
			first, _, _ := strings.Cut(word, ":")
			out = append(out, first)
		}
	}
	for _, m := range reWrapperFn.FindAllStringSubmatch(text, -1) {
		if m[2] != variable {
			continue
		}
		call := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(m[1]) + `\s+([a-z0-9][a-z0-9._-]*)`)
		for _, c := range call.FindAllStringSubmatch(text, -1) {
			out = append(out, c[1])
		}
	}
	if len(out) == 0 {
		loop := regexp.MustCompile(`(?s)while IFS=\S* read -r ` + regexp.QuoteMeta(variable) + `\b.*?done <<< "\$([A-Za-z_][A-Za-z0-9_]*)"`)
		for _, l := range loop.FindAllStringSubmatch(text, -1) {
			for _, m := range reYamlRead.FindAllStringSubmatch(text, -1) {
				if m[1] != l[1] {
					continue
				}
				if yaml, ok := siblings[m[2]]; ok {
					for _, y := range reYamlName.FindAllStringSubmatch(string(yaml), -1) {
						out = append(out, y[1])
					}
				}
			}
		}
	}
	return out
}

// GenerateExamplesIndex walks repoRoot/examples and returns the sorted
// name|examples/.../register.sh index for all shipped register.sh scripts in
// examples/. Returns ("", nil) when examples/ is absent or empty.
func GenerateExamplesIndex(repoRoot string) (string, error) {
	exDir := filepath.Join(repoRoot, "examples")
	info, err := os.Stat(exDir)
	if os.IsNotExist(err) || (err == nil && !info.IsDir()) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	entries := map[string]string{} // name -> relSlash
	found := false
	err = filepath.WalkDir(exDir, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(repoRoot, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if !IsShippedRegisterScript(relSlash) {
			return nil
		}
		found = true
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		siblings := map[string][]byte{}
		dirEntries, err := os.ReadDir(filepath.Dir(p))
		if err == nil {
			for _, e := range dirEntries {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
					continue
				}
				if raw, rerr := os.ReadFile(filepath.Join(filepath.Dir(p), e.Name())); rerr == nil {
					siblings[e.Name()] = raw
				}
			}
		}
		for _, name := range RegisterScriptNamesWith(data, siblings) {
			// Skip bundled apps if any legacy copy still sits under examples/.
			first, _, _ := strings.Cut(strings.TrimPrefix(relSlash, "examples/"), "/")
			if BundledExamples[first] {
				continue
			}
			entries[name] = relSlash
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if !found {
		return "", nil
	}
	names := make([]string, 0, len(entries))
	for n := range entries {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("# Generated by internal/agentos/adapterembed/sync.go from examples/**/register.sh.\n")
	b.WriteString("# Format: name|examples/.../register.sh\n")
	for _, n := range names {
		fmt.Fprintf(&b, "%s|%s\n", n, path.Clean(entries[n]))
	}
	return b.String(), nil
}
