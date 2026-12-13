package agentos

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/qiangli/yoke/pkg/agentlaunch"
	"github.com/qiangli/yoke/pkg/fleet"
)

func zcodeSkillRoot(project bool) string {
	if project {
		return filepath.Join(".agents", "skills")
	}
	return homeJoin(".zcode", "skills")
}

func zcodeInstructionsPath(project bool) string {
	if project {
		return "AGENTS.md"
	}
	return homeJoin(".zcode", "AGENTS.md")
}

func zcodeMCPConfigPath(project bool) string {
	if project {
		return filepath.Join(".zcode", "config.json")
	}
	return homeJoin(".zcode", "cli", "config.json")
}

func zcodeInstalled() bool {
	launch, err := agentlaunch.Resolve("zcode-glm-5.3", agentlaunch.Options{DryRun: true})
	if err != nil {
		return false
	}
	binary := launch.SetupWrapped
	if binary == "" {
		binary = launch.Tool
	}
	_, err = exec.LookPath(binary)
	return err == nil
}

const zcodeMCPKey = "mcp.servers"

func zcodeMCPWriter() mcpWriter {
	server := func() map[string]any {
		return stdioMCPServerEntry(false, map[string]any{"type": "stdio"})
	}
	update := func(project, install bool) (string, error) {
		path := zcodeMCPConfigPath(project)
		err := updateJSONFile(path, func(doc map[string]any) (bool, error) {
			features, _ := doc["features"].(map[string]any)
			if install && features["mcp"] == false {
				return false, fmt.Errorf("MCP is disabled in %s (features.mcp)", path)
			}
			mcp, err := zcodeConfigObject(doc, "mcp", install)
			if err != nil {
				return false, err
			}
			servers, err := zcodeConfigObject(mcp, "servers", install)
			if err != nil {
				return false, err
			}
			if install {
				entry, exists := servers[mcpServerName]
				if exists {
					existing, _ := entry.(map[string]any)
					if !localFromStdioEntry(existing) || existing["type"] != "stdio" {
						return false, fmt.Errorf("%s already defines a different %s.%s server", path, zcodeMCPKey, mcpServerName)
					}
					if existing["enabled"] == false {
						return false, fmt.Errorf("%s disables %s.%s", path, zcodeMCPKey, mcpServerName)
					}
					return false, nil
				}
				servers[mcpServerName] = server()
				return true, nil
			}
			entry, _ := servers[mcpServerName].(map[string]any)
			if !localFromStdioEntry(entry) || entry["type"] != "stdio" {
				return false, nil
			}
			delete(servers, mcpServerName)
			if len(servers) == 0 {
				delete(mcp, "servers")
			}
			if len(mcp) == 0 {
				delete(doc, "mcp")
			}
			return true, nil
		})
		if err != nil {
			return "", err
		}
		if install {
			return fmt.Sprintf("zcode: configured %s.%s in %s", zcodeMCPKey, mcpServerName, path), nil
		}
		return fmt.Sprintf("zcode: removed local %s.%s from %s if present", zcodeMCPKey, mcpServerName, path), nil
	}
	return mcpWriter{
		check: func(project bool) (bool, bool) {
			return checkJSONServers(zcodeMCPConfigPath(project), zcodeMCPKey, "")
		},
		entry: func(project bool) string {
			doc := map[string]any{"mcp": map[string]any{"servers": map[string]any{mcpServerName: server()}}}
			data, _ := json.MarshalIndent(doc, "", "  ")
			return fmt.Sprintf("# merge into %s:\n%s\n", zcodeMCPConfigPath(project), data)
		},
		install:   func(project bool) (string, error) { return update(project, true) },
		uninstall: func(project bool) (string, error) { return update(project, false) },
	}
}

func zcodeConfigObject(doc map[string]any, key string, create bool) (map[string]any, error) {
	raw, present := doc[key]
	if !present {
		if !create {
			return nil, nil
		}
		child := map[string]any{}
		doc[key] = child
		return child, nil
	}
	child, ok := raw.(map[string]any)
	if !ok || child == nil {
		return nil, fmt.Errorf("zcode MCP configuration expects %q to be an object", key)
	}
	return child, nil
}

const (
	instructionBegin = "<!-- BEGIN bashy install-agent -->"
	instructionEnd   = "<!-- END bashy install-agent -->"
	instructionBlock = instructionBegin + "\n" +
		"Use the bashy skill for Bashy commands and workspace workflows. The bashy MCP server exposes these commands to this session.\n" +
		instructionEnd + "\n"
)

func instructionWired(path string) bool {
	data, err := os.ReadFile(path)
	return err == nil && strings.Contains(string(data), instructionBlock)
}

func installAgentInstructionWrite(path string) (string, error) {
	return updateInstructionBlock(path, true)
}

func removeInstructionBlock(path string) (string, error) {
	return updateInstructionBlock(path, false)
}

func updateInstructionBlock(path string, install bool) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	content := string(data)
	before, after, found := strings.Cut(content, instructionBegin)
	if found {
		_, after, closed := strings.Cut(after, instructionEnd)
		if !closed || strings.Contains(after, instructionBegin) {
			return "", fmt.Errorf("invalid bashy instruction block in %s", path)
		}
		content = strings.TrimSuffix(before, "\n") + strings.TrimPrefix(after, "\n")
	}
	if install {
		if content != "" {
			content += "\n"
		}
		content += instructionBlock
	}
	if content != string(data) {
		if err := writeFileAtomic(path, []byte(content)); err != nil {
			return "", err
		}
	}
	if install {
		return "instructions: installed the bashy block in " + path, nil
	}
	return "instructions: removed the bashy block from " + path + " if present", nil
}

// The pinned CLI requires the rule-based personal provider document and an
// explicit model selection. Keep the provider fix as a sparse fleet overlay
// so the Yoke pin, credential mapping, and operator overrides remain in force.
// See ZCode's apps/zcode-cli/docs/usage/03-config.md at the pinned revision.
//
//go:embed installagent_zcode_launch.yaml
var zcodeLaunchOverlay []byte

func zcodeLaunchPath() string {
	return filepath.Join(fleet.New().NounDir("tools"), "zcode.yaml")
}

func zcodeLaunchNeedsFix() bool {
	tool, ok := fleet.New().Tool("zcode")
	return ok && strings.Contains(tool.CLI.Launch.Setup, `"providers":[`)
}

func installZcodeLaunch() (string, error) {
	path := zcodeLaunchPath()
	if !zcodeLaunchNeedsFix() {
		return "zcode: launch setup already configured", nil
	}
	if _, err := os.Lstat(path); err == nil {
		return "", fmt.Errorf("update the legacy personal provider setup in %s before running ZCode", path)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := writeFileAtomic(path, zcodeLaunchOverlay); err != nil {
		return "", err
	}
	return "zcode: installed the personal provider setup in " + path, nil
}

func uninstallZcodeLaunch() (string, error) {
	path := zcodeLaunchPath()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) || (err == nil && !bytes.Equal(data, zcodeLaunchOverlay)) {
		return "zcode: kept the existing launch setup", nil
	}
	if err != nil {
		return "", err
	}
	if err := os.Remove(path); err != nil {
		return "", err
	}
	return "zcode: removed the personal provider setup from " + path, nil
}
