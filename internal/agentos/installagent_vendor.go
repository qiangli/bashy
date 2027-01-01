// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/qiangli/yoke/pkg/fleet"
)

// Status must not provision anything. Explicit launch overrides take precedence
// even when broken. A standalone CLI can also be wired before first launch.
func vendorCLIPath(name string) (string, bool) {
	if t, ok := fleet.New().Tool(name); ok {
		if path, override := t.ManagedOverride(os.Getenv); override {
			p, err := installAgentLookPath(path)
			return p, err == nil
		}
		if path, cached := t.ManagedCached(); cached {
			if p, err := installAgentLookPath(path); err == nil {
				return p, true
			}
		}
		name = t.Binary()
	}
	p, err := installAgentLookPath(name)
	return p, err == nil
}

func vendorCLIInstalled(name string) bool {
	_, ok := vendorCLIPath(name)
	return ok
}

func copilotDir(project bool) string {
	if project {
		return ".github"
	}
	if dir := os.Getenv("COPILOT_HOME"); dir != "" {
		return dir
	}
	return homeJoin(".copilot")
}

func grokDir(project bool) string {
	if project {
		return ".grok"
	}
	if dir := os.Getenv("GROK_HOME"); dir != "" {
		return dir
	}
	return homeJoin(".grok")
}

func grokMCPConfigPath(project bool) string {
	return filepath.Join(grokDir(project), "config.toml")
}

func copilotMCPConfigPath(project bool) string {
	if project {
		return filepath.Join(copilotDir(true), "mcp.json")
	}
	return filepath.Join(copilotDir(false), "mcp-config.json")
}

func copilotMCPWriter() mcpWriter {
	return jsonMCPWriterWithApproval("copilot", copilotMCPConfigPath, func() map[string]any {
		return stdioMCPServerEntry(true, map[string]any{"type": "local", "tools": []string{"*"}})
	}, nil)
}

// Both vendors load hooks/*.json. Copilot uses flat command entries and a
// top-level additionalContext response. Grok ignores passive hook output,
// but its PreToolUse dispatcher accepts hookSpecificOutput.additionalContext.
// Keep a dedicated file, preserving unrelated events and commands in it.
func vendorInboxHookWriter(name string) hookWriter {
	dir := grokDir
	events := []string{"PreToolUse"}
	if name == "copilot" {
		dir = copilotDir
		events = []string{"sessionStart", "userPromptSubmitted"}
	}
	path := func(project bool) string { return filepath.Join(dir(project), "hooks", "bashy-inbox.json") }
	entry := func(shell, as, event string) map[string]any {
		if name == "copilot" {
			cmd := inboxHookCommandWithFormat(shell, inboxHookFormatCopilot, event, as)
			return map[string]any{"type": "command", "bash": cmd}
		}
		return claudeInboxHookEntry(inboxHookCommand(shell, event, as))
	}
	ours := func(raw any, event string) bool {
		el, _ := raw.(map[string]any)
		if name == "copilot" {
			cmd, _ := el["bash"].(string)
			return el["type"] == "command" && strings.Contains(cmd, " inbox-hook --format "+inboxHookFormatCopilot+" --for "+event)
		}
		group, _ := el["hooks"].([]any)
		return len(group) == 1 && claudeHookElementIsInbox(el)
	}
	update := func(doc map[string]any, shell, as string, remove bool) (bool, error) {
		if doc == nil {
			return false, fmt.Errorf("%s: expected hook file to be a JSON object", name)
		}
		hooks, ok := doc["hooks"].(map[string]any)
		if !ok {
			if doc["hooks"] != nil {
				return false, fmt.Errorf("%s: expected hooks object", name)
			}
			hooks = map[string]any{}
		}
		changed := false
		for _, event := range events {
			list, ok := hooks[event].([]any)
			if !ok && hooks[event] != nil {
				return false, fmt.Errorf("%s: expected hooks.%s array", name, event)
			}
			match := func(v any) bool { return ours(v, event) }
			if remove {
				kept := slices.DeleteFunc(list, match)
				if len(kept) == len(list) {
					continue
				}
				if len(kept) == 0 {
					delete(hooks, event)
				} else {
					hooks[event] = kept
				}
				changed = true
			} else if !slices.ContainsFunc(list, match) {
				hooks[event] = append(list, entry(shell, as, event))
				changed = true
			}
		}
		if len(hooks) > 0 {
			doc["hooks"] = hooks
		} else {
			delete(doc, "hooks")
		}
		if !remove && name == "copilot" && doc["version"] == nil {
			doc["version"] = 1
			changed = true
		}
		return changed, nil
	}
	apply := func(remove bool) func(string, string, bool) (string, error) {
		return func(shell, as string, project bool) (string, error) {
			file := path(project)
			if remove {
				if _, err := os.Stat(file); os.IsNotExist(err) {
					return name + ": no inbox hooks", nil
				}
			}
			err := updateJSONFile(file, func(doc map[string]any) (bool, error) { return update(doc, shell, as, remove) })
			if err != nil {
				return "", err
			}
			verb := "configured"
			if remove {
				verb = "removed"
			}
			return fmt.Sprintf("%s: %s inbox hooks in %s", name, verb, file), nil
		}
	}
	return hookWriter{
		entry: func(shell, as string, project bool) string {
			doc := map[string]any{}
			_, _ = update(doc, shell, as, false)
			b, _ := json.MarshalIndent(doc, "", "  ")
			return fmt.Sprintf("# merge into %s\n%s\n", path(project), b)
		},
		install: apply(false), uninstall: apply(true),
		check: func(shell, as string, project bool) error {
			doc, err := readJSONFile(path(project))
			if err != nil {
				return err
			}
			changed, err := update(doc, shell, as, false)
			if err != nil {
				return err
			}
			if changed {
				return fmt.Errorf("%s has missing inbox hooks", path(project))
			}
			return nil
		},
	}
}
