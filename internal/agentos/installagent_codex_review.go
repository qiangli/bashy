// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/lens"
)

var codexMCPTable = regexp.MustCompile(`(?m)^[ \t]*\[mcp_servers(?:\]|\.)`)
var codexMCPInline = regexp.MustCompile(`(?m)^[ \t]*(?:mcp_servers|"mcp_servers"|'mcp_servers')[ \t]*=`)

func codexMCPArgsLine(reviewUser string) string {
	return codexMCPArgsLineOf(mcpServeArgs(), reviewUser)
}

func codexMCPArgsLineOf(base []string, reviewUser string) string {
	words := make([]string, len(base))
	for i, w := range base {
		q, _ := json.Marshal(w)
		words[i] = string(q)
	}
	standard := "args = [" + strings.Join(words, ", ")
	if reviewUser == "" {
		return standard + "]"
	}
	user, _ := json.Marshal(reviewUser)
	return standard + `, "--app-approval-user", ` + string(user) + "]"
}

func codexMCPReviewDocument(data []byte) (map[string]any, error) {
	parsed, err := lens.Convert(context.Background(), lens.Request{From: "toml", To: "json", Data: data})
	if err != nil {
		return nil, errors.New("could not parse Codex config to set up app approval review")
	}
	var doc map[string]any
	if err := json.Unmarshal(parsed.Data, &doc); err != nil {
		return nil, errors.New("could not read Codex config to set up app approval review")
	}
	return doc, nil
}

// codexMCPReviewConfig edits only the generated default stanza. Parse both
// documents to distinguish real tables from text in multiline TOML values
// and verify that only Bashy's args change. Write the original bytes rather
// than reserializing the operator's config.
func codexMCPReviewConfig(data []byte, entry, reviewUser string, allowUpgrade bool) (string, error) {
	doc, err := codexMCPReviewDocument(data)
	if err != nil {
		return "", err
	}
	servers, _ := doc["mcp_servers"].(map[string]any)
	current, exists := servers[mcpServerName]
	if !exists {
		// An inline map cannot be extended by appending a table, even if
		// the TOML reader happens to accept that combination.
		if _, configured := doc["mcp_servers"]; configured && (!codexMCPTable.Match(data) || codexMCPInline.Match(data)) {
			return "", errors.New("cannot add Bashy app approval review to the existing Codex MCP config")
		}
		out := string(data)
		if out != "" {
			if !strings.HasSuffix(out, "\n") {
				out += "\n"
			}
			out += "\n"
		}
		out += entry
		if _, err := codexMCPReviewDocument([]byte(out)); err != nil {
			return "", errors.New("cannot add Bashy app approval review to the existing Codex MCP config")
		}
		return out, nil
	}
	custom := errors.New("cannot set up app approval review for a custom [mcp_servers.bashy] entry")
	server, ok := current.(map[string]any)
	if !ok || server["command"] != mcpServerCommand() {
		return "", custom
	}
	if env, present := server["env"]; present {
		prefs, ok := env.(map[string]any)
		if !ok || len(server) != 3 || len(prefs) != 1 {
			return "", custom
		}
		if _, ok := prefs[fleet.EnvBashyPrefs].(string); !ok {
			return "", custom
		}
	} else if len(server) != 2 {
		return "", custom
	}
	args, _ := server["args"].([]any)
	want := []any{}
	for _, a := range append(mcpServeArgs(), "--app-approval-user", reviewUser) {
		want = append(want, a)
	}
	if slices.Equal(args, want) {
		return string(data), nil
	}
	// An entry from before the lean profile upgrades to lean + review.
	var base []string
	for _, candidate := range [][]string{mcpServeArgs(), mcpServeArgsLegacy()} {
		if slices.Equal(stringsFromAny(args), candidate) {
			base = candidate
		}
	}
	if base == nil {
		return "", custom
	}
	if !allowUpgrade {
		return "", errors.New("use codex --mcp --app-approval-user to upgrade a Bashy MCP entry installed separately from --all")
	}
	server["args"] = want
	standard := strings.Replace(codexMCPServerEntry(), codexMCPArgsLine(""), codexMCPArgsLineOf(base, ""), 1)
	updated := strings.Replace(standard, codexMCPArgsLineOf(base, ""), codexMCPArgsLine(reviewUser), 1)
	for _, ending := range []string{"\n", "\r\n"} {
		before := strings.ReplaceAll(standard, "\n", ending)
		if strings.Count(string(data), before) != 1 {
			continue
		}
		after := strings.ReplaceAll(updated, "\n", ending)
		out := strings.Replace(string(data), before, after, 1)
		if actual, err := codexMCPReviewDocument([]byte(out)); err == nil && reflect.DeepEqual(doc, actual) {
			return out, nil
		}
	}
	return "", custom
}

// preflightCodexMCPReview validates the plan before --all attempts any other
// changes. The MCP writer checks the config again before applying the plan.
func preflightCodexMCPReview(entry, reviewUser string, allowUpgrade bool) error {
	if _, err := installAgentPrefsProjection(); err != nil {
		return err
	}
	data, err := os.ReadFile(codexMCPConfigPath())
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	_, err = codexMCPReviewConfig(data, entry, reviewUser, allowUpgrade)
	return err
}
