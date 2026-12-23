//go:build !windows

package agentos

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/agentlaunch"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/secrets"
)

func setupZcodeTestHome(t *testing.T) string {
	t.Helper()
	home := setupAllHome(t)
	t.Setenv("BASHY_FLEET_DIR", filepath.Join(home, "fleet"))
	t.Setenv("BASHY_FLEET_SEEDS", "")
	for _, kind := range []string{"TOOLS", "AGENTS", "MODELS"} {
		t.Setenv("BASHY_"+kind+"_DIR", "")
		t.Setenv("BASHY_"+kind+"_PATH", "")
	}
	return home
}

func TestInstallAgentZcodeLifecycle(t *testing.T) {
	home := setupZcodeTestHome(t)
	fakeAllShell(t)
	config := filepath.Join(home, ".zcode", "cli", "config.json")
	instructions := filepath.Join(home, ".zcode", "AGENTS.md")
	skill := filepath.Join(home, ".zcode", "skills", "bashy", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(config), 0o755); err != nil {
		t.Fatal(err)
	}
	const originalInstructions = "# Personal instructions\r\nUse the project conventions."
	originalConfig := map[string]any{
		"features": map[string]any{"mcp": true},
		"mcp": map[string]any{"servers": map[string]any{
			"other": map[string]any{"type": "stdio", "command": "other"},
		}},
	}
	if err := writeJSONForTest(config, originalConfig); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(instructions, []byte(originalInstructions), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(want int, args ...string) string {
		t.Helper()
		out, got := captureInstallAgentStdout(t, func() int {
			return dispatchInstallAgent(append([]string{"zcode"}, args...))
		})
		if got != want {
			t.Fatalf("install-agent zcode %v exit %d, want %d\n%s", args, got, want, out)
		}
		return out
	}
	run(1, "--check")
	run(0, "--dry-run")
	if _, err := os.Stat(skill); !os.IsNotExist(err) {
		t.Fatalf("dry run created the skill: %v", err)
	}

	run(0, "--yes")
	run(0, "--all", "--yes")
	if out := run(0, "--check"); !strings.Contains(out, "instructions: wired") {
		t.Fatalf("check omitted instructions: %s", out)
	}
	run(0, "--check", "--json")
	if zcodeLaunchNeedsFix() {
		t.Fatal("installed launch still uses the obsolete ZCode provider format")
	}
	if data, err := os.ReadFile(skill); err != nil || !strings.Contains(string(data), "name: bashy") {
		t.Fatalf("ZCode skill was not exported: %v", err)
	}
	data, err := os.ReadFile(instructions)
	if err != nil || !strings.HasPrefix(string(data), originalInstructions) || strings.Count(string(data), instructionBegin) != 1 {
		t.Fatalf("instructions missing, duplicated, or overwritten: %q (%v)", data, err)
	}
	doc, err := readJSONFile(config)
	if err != nil {
		t.Fatal(err)
	}
	servers := doc["mcp"].(map[string]any)["servers"].(map[string]any)
	entry := servers["bashy"].(map[string]any)
	if entry["type"] != "stdio" || !localFromStdioEntry(entry) {
		t.Fatalf("invalid ZCode stdio entry: %+v", entry)
	}
	entry["enabled"] = false
	if err := writeJSONForTest(config, doc); err != nil {
		t.Fatal(err)
	}
	run(1, "--check")
	delete(entry, "enabled")
	if err := writeJSONForTest(config, doc); err != nil {
		t.Fatal(err)
	}

	run(0, "--uninstall")
	run(1, "--check")
	if _, err := os.Stat(zcodeLaunchPath()); !os.IsNotExist(err) {
		t.Fatalf("uninstall left the provider overlay: %v", err)
	}
	if _, err := os.Stat(skill); !os.IsNotExist(err) {
		t.Fatalf("uninstall left skill: %v", err)
	}
	data, err = os.ReadFile(instructions)
	if err != nil || string(data) != originalInstructions {
		t.Fatalf("uninstall changed personal instructions: %q (%v)", data, err)
	}
	doc, err = readJSONFile(config)
	if err != nil || !reflect.DeepEqual(doc, originalConfig) {
		t.Fatalf("uninstall changed existing MCP settings: %+v (%v)", doc, err)
	}
}

func TestInstallAgentZcodePreservesPreexistingSkill(t *testing.T) {
	setupZcodeTestHome(t)
	fakeAllShell(t)
	root := zcodeSkillRoot(false)
	if _, err := installAgentSkillExport(root); err != nil {
		t.Fatal(err)
	}
	for _, flags := range []string{"--yes", "--uninstall"} {
		if code := dispatchInstallAgent([]string{"zcode", flags}); code != 0 {
			t.Fatalf("install-agent zcode %s exited %d", flags, code)
		}
	}
	if !skillWired(root) || instructionWired(zcodeInstructionsPath(false)) {
		t.Fatal("uninstall must retain the preexisting skill and remove the managed instructions")
	}
}

func TestZcodeGLMRoutingAndCredentialProjection(t *testing.T) {
	setupZcodeTestHome(t)
	t.Setenv("BASHY_TOOL_BINARY_ZCODE", "")
	t.Setenv("BASHY_HOME", t.TempDir())
	// ZAI_API_KEY is the source already used by the explicit OpenCode GLM binding.
	const key = "fixture-glm-key"
	for _, request := range []string{"glm", "glm:glm-5.3", "zcode-glm-5.3", "opencode-glm-5.3"} {
		t.Run(request, func(t *testing.T) {
			launch, err := agentlaunch.Resolve(request, agentlaunch.Options{DryRun: true})
			if err != nil {
				t.Fatal(err)
			}
			tool, target := "zcode", "ZCODE_API_KEY"
			if request == "opencode-glm-5.3" {
				tool, target = "opencode", "ZHIPU_API_KEY"
			}
			model := "glm-5.3"
			if request == "glm" {
				model = "glm-5.4" // The unversioned alias follows the current fleet default.
			}
			if launch.ToolName != tool || launch.ModelName != model {
				t.Fatalf("resolved %s/%s, want %s/%s", launch.ToolName, launch.ModelName, tool, model)
			}
			parentEnv := []string{"ZAI_API_KEY=" + key, "UNRELATED_API_KEY=unrelated"}
			childEnv := secrets.ProjectAgentEnvFor(launch.Nick, secrets.ScrubAgentEnv(parentEnv), parentEnv, launch.PreserveEnv, launch.CredentialEnvAliases)
			if got := strings.Join(childEnv, "\n"); got != target+"="+key {
				t.Fatal("credential projection must pass only the selected tool's key")
			}
			if strings.Contains(strings.Join(launch.Args, "\n"), key) || strings.Contains(strings.Join(launch.Env, "\n"), key) {
				t.Fatal("credential appeared in the resolved launch metadata")
			}
		})
	}
}

func TestInstallAgentZcodeLaunchDocument(t *testing.T) {
	setupZcodeTestHome(t)
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("standalone jq is unavailable")
	}
	if _, err := installZcodeLaunch(); err != nil {
		t.Fatal(err)
	}
	tool, ok := fleet.New().Tool("zcode")
	if !ok || !tool.IsManaged() {
		t.Fatal("the provider overlay must retain the Yoke pin")
	}
	state := filepath.Join(t.TempDir(), "state dir")
	provider := filepath.Join(state, "provider_config.json")
	// This script emulates Bashy's jq entry point while exercising the exact
	// setup from the installed tool record.
	launcher := filepath.Join(t.TempDir(), "bashy")
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\nexec \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	const model = "glm-5.3"
	const endpoint = "https://example.test/coding/v4"
	const key = "fixture-key-with-a-quote-\""
	setup := tool.SetupScript(fleet.LaunchVars{Model: model, BaseURL: endpoint, StateDir: state})
	cmd := exec.Command("/bin/sh", "-c", "BASH=\"$1\"\n"+setup, "zcode-setup", launcher)
	cmd.Env = append(os.Environ(), "ZCODE_API_KEY="+key, "ZCODE_PERSONAL_PROVIDER_CONFIG_FILE="+provider)
	if out, err := cmd.CombinedOutput(); err != nil || len(out) != 0 {
		t.Fatalf("provider setup must be silent and successful (error %v, %d output bytes)", err, len(out))
	}
	data, err := os.ReadFile(provider)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		SchemaVersion int
		Config        struct {
			DefaultModelSelection struct {
				ProviderID string
				ModelID    string
			}
			ProviderConfigRules struct {
				ProviderRules []struct {
					ProviderID string
					Config     struct {
						Access           struct{ APIKey string }
						API              struct{ BaseURL string }
						PersonalModelIDs []string
					}
				}
			}
		}
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal("invalid provider config")
	}
	selection := doc.Config.DefaultModelSelection
	rules := doc.Config.ProviderConfigRules.ProviderRules
	if doc.SchemaVersion != 1 || len(rules) != 1 || selection.ProviderID != rules[0].ProviderID || selection.ModelID != model {
		t.Fatal("missing ZCode provider rule or explicit default model selection")
	}
	config := rules[0].Config
	if config.Access.APIKey != key || config.API.BaseURL != endpoint || !reflect.DeepEqual(config.PersonalModelIDs, []string{model}) {
		t.Fatal("ZCode provider rule did not preserve the key, endpoint and model")
	}
	info, err := os.Stat(provider)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("provider config containing credentials must be private")
	}
}
