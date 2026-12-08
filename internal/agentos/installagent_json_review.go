// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
)

func jsonMCPWriterWithApproval(name string, pathFn func(bool) string, serverFn func() map[string]any, root map[string]any) mcpWriter {
	writer := jsonMCPWriter(name, pathFn, serverFn, root)
	writer.approvalUser = func(user string, allowUpgrade bool) (mcpWriter, func() error) {
		reviewServer := func() map[string]any {
			server := serverFn()
			server["args"] = []string{"mcp", "serve", "--app-approval-user", user}
			return server
		}
		review := jsonMCPWriter(name, pathFn, reviewServer, root)
		update := func(doc map[string]any) (bool, error) {
			if doc == nil {
				return false, fmt.Errorf("expected a JSON object in %s", pathFn(false))
			}
			servers, ok := doc["mcpServers"].(map[string]any)
			if servers == nil {
				if raw := doc["mcpServers"]; raw != nil && !ok {
					return false, fmt.Errorf("fix the mcpServers object in %s", pathFn(false))
				}
				servers = map[string]any{}
			}
			if current, exists := servers[mcpServerName]; exists {
				// Compare serialized entries so the decoded args and env have
				// the same representation as the generated entry.
				got, _ := json.Marshal(current)
				want, _ := json.Marshal(reviewServer())
				if bytes.Equal(got, want) {
					return false, nil
				}
				standard, _ := json.Marshal(serverFn())
				if !bytes.Equal(got, standard) {
					return false, fmt.Errorf("resolve the custom mcpServers.%s entry in %s before configuring app approval review", mcpServerName, pathFn(false))
				}
				if !allowUpgrade {
					return false, fmt.Errorf("use %s --mcp --app-approval-user to upgrade a Bashy MCP entry installed separately from --all", name)
				}
			}
			for key, value := range root {
				if _, exists := doc[key]; !exists {
					doc[key] = value
				}
			}
			servers[mcpServerName] = reviewServer()
			doc["mcpServers"] = servers
			return true, nil
		}
		apply := func(write bool) error {
			if _, err := installAgentPrefsProjection(); err != nil {
				return err
			}
			path := pathFn(false)
			data, err := os.ReadFile(path)
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			if len(bytes.TrimSpace(data)) == 0 {
				doc := map[string]any{}
				if _, err := update(doc); err != nil || !write {
					return err
				}
				out, err := json.MarshalIndent(doc, "", "  ")
				if err != nil {
					return err
				}
				return writeFileAtomic(path, append(out, '\n'))
			}
			if write {
				return updateJSONFile(path, update)
			}
			var doc map[string]any
			if err := json.Unmarshal(data, &doc); err != nil {
				return fmt.Errorf("fix the JSON config in %s: %w", path, err)
			}
			_, err = update(doc)
			return err
		}
		review.install = func(bool) (string, error) {
			if err := apply(true); err != nil {
				return "", err
			}
			return fmt.Sprintf("%s: configured trusted app approval review in %s", name, pathFn(false)), nil
		}
		return review, func() error { return apply(false) }
	}
	return writer
}
