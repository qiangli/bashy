// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/atlas"
)

const stewardCheckEnv = "BASHY_STEWARD_SHIPPED_CHECK"

type maintenanceFinding struct {
	Title     string
	Tool      string
	Need      string
	Attempted bool
}

type maintenanceSurvey struct {
	Schema  string
	Changes []string
	Agents  []installAgentRow
	Rows    []struct {
		Group, Item, Status string
	}
}

var (
	maintenanceCheck   = readMaintenanceCheck
	maintenanceInstall = installMaintenanceTool
	maintenanceNeed    = ask.RaiseNeed
	maintenanceResolve = ask.Resolve
)

func maintenanceEnv() []string {
	env := os.Environ()
	// The supervisor enforces its inherited envelope before dispatch. These
	// fixed scripts need to be able to invoke Bashy's own JSON readers.
	for _, key := range []string{autopilotLevelEnv, autopilotCapEnv, autopilotTreeEnv,
		"BASHY_AUTOPILOT_CONFIRM", "BASH_ENV", "ENV", "WAKEUP_BASHY_BIN", "WAKEUP_HOME", "BASHY_WAKEUP_TOOL_KEY",
		"SELF_HEAL_BASHY_BIN", stewardCheckEnv, "BASHY_HINTS"} {
		env = stripEnvKey(env, key)
	}
	return append(env, stewardCheckEnv+"=1", "BASHY_HINTS=off")
}

func runShippedStewardCheck(ctx context.Context, output io.Writer, name string, args ...string) int {
	path := materializeEmbeddedAdapter("bundled/" + name + "/" + name + ".bsh")
	if path == "" {
		return -1
	}
	env := appendAdapterEnv(maintenanceEnv(), name, true)
	argv := append([]string{"--bashsharp", scriptArg(path)}, args...)
	return runStewardCommand(ctx, output, env, argv...)
}

// A nested outpost check must stay in the outer duty's process group or job.
func runNestedStewardOutpostCheck(ctx context.Context, args ...string) int {
	path := materializeEmbeddedAdapter("bundled/outpost-check/outpost-check.bsh")
	if path == "" {
		return 127
	}
	cmd := exec.CommandContext(ctx, bashySelfPath(), append([]string{"--bashsharp", scriptArg(path)}, args...)...)
	cmd.Env = appendAdapterEnv(maintenanceEnv(), "outpost-check", true)
	cmd.Stdout = os.Stdout
	if err := cmd.Run(); err != nil {
		return 1
	}
	return 0
}

func readMaintenanceCheck(ctx context.Context, name string, args ...string) ([]byte, error) {
	var out bytes.Buffer
	code := runShippedStewardCheck(ctx, &out, name, args...)
	if code != 0 {
		return nil, fmt.Errorf("%s check exited %d", name, code)
	}
	return out.Bytes(), nil
}

func stewardShellPresent(name string, project bool) bool {
	// The normal installer can probe a configured shell. A background check
	// only reads the settings and leaves any existing choice alone.
	switch name {
	case "claude":
		data, _ := readJSONFile(claudeSettingsPath(project))
		env, _ := data["env"].(map[string]any)
		return env["CLAUDE_CODE_SHELL"] != nil
	case "opencode":
		data, _ := readJSONFile(opencodeConfigPath(project))
		return data["shell"] != nil
	case "codex":
		shim := filepath.Join(shimDir(), "bash")
		_, err := os.Stat(shim)
		return err == nil && os.Getenv("SHELL") == shim
	default:
		_, err := os.Lstat(filepath.Join(shimDir(), "bash"))
		return err == nil
	}
}

func claudeConfigOverride() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, ".claude.json")
	}
	return ""
}

func maintenanceToolPaths(name string) []string {
	paths := []string{filepath.Join(agentAllSpecs[name].SkillRoot(false), "bashy"), installAgentAllStatePath(name, false)}
	switch name {
	case "codex":
		return append(paths, codexMCPConfigPath())
	case "claude":
		return append(paths, claudeSettingsPath(false), homeJoin(".claude.json"), claudeConfigOverride())
	case "opencode":
		return append(paths, opencodeConfigPath(false))
	case "agy":
		return append(paths, agyMCPConfigPath(false), agyHooksConfigPath(false), shimDir())
	case "muse":
		return append(paths, museMCPConfigPath(false), shimDir())
	case "zcode":
		return append(paths, zcodeMCPConfigPath(false), zcodeInstructionsPath(false))
	}
	return nil
}

func maintenancePathAllowed(tree, target string) bool {
	target, err := filepath.Abs(target)
	if err != nil {
		return false
	}
	// An installer can replace a directory entry or follow it. Both the
	// entry's parent and its target must be within the working tree.
	return maintenancePathInTree(tree, filepath.Dir(target)) && maintenancePathInTree(tree, target)
}

func maintenancePathInTree(tree, target string) bool {
	for parent := target; ; parent = filepath.Dir(parent) {
		resolved, err := filepath.EvalSymlinks(parent)
		if err == nil {
			tail, _ := filepath.Rel(parent, target)
			rel, err := filepath.Rel(tree, filepath.Join(resolved, tail))
			return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
		}
		if !errors.Is(err, os.ErrNotExist) || filepath.Dir(parent) == parent {
			return false
		}
		if _, err := os.Lstat(parent); err == nil { // broken symlink
			return false
		}
	}
}

func maintenanceCanInstall(policy *autopilotSession, name string) bool {
	if policy == nil || policy.level == "observe" ||
		len(policy.cap.Exceeded([]string{atlas.EffWrite, atlas.EffPersist, atlas.EffExec})) != 0 {
		return false
	}
	for _, file := range maintenanceToolPaths(name) {
		if file != "" && !maintenancePathAllowed(policy.tree, file) {
			return false
		}
	}
	return true
}

func installMaintenanceTool(ctx context.Context, name string) int {
	args := []string{"install-agent", name, "--all", "--missing-only", "--yes"}
	if name == "codex" {
		args = append(args, "--skip-shell")
	}
	return runStewardCommand(ctx, nil, maintenanceEnv(), args...)
}

func loadMaintenanceSurvey(ctx context.Context, name, schema string, args ...string) (maintenanceSurvey, error) {
	var survey maintenanceSurvey
	data, err := maintenanceCheck(ctx, name, args...)
	if err != nil {
		return survey, err
	}
	if err := json.Unmarshal(data, &survey); err != nil || survey.Schema != schema || survey.Rows == nil {
		return survey, fmt.Errorf("invalid %s survey", name)
	}
	return survey, nil
}

func wakeupFindings(ctx context.Context, notices io.Writer, journal func(maintenanceEvent) error) (map[string]maintenanceFinding, error) {
	survey, err := loadMaintenanceSurvey(ctx, "wakeup", "bashy-wakeup-v1", "--json")
	if err != nil {
		return nil, err
	}
	findings := make(map[string]maintenanceFinding)
	parts := make(map[string]map[string]string)
	for _, agent := range survey.Agents {
		parts[agent.Name] = agent.Parts
	}
	for _, row := range survey.Rows {
		if row.Group != "tools" || row.Status != "todo" {
			continue
		}
		tool := row.Item
		if _, ok := agentAllSpecs[tool]; !ok || tool == "antigravity" {
			continue
		}
		if tool == "codex" {
			if parts[tool][string(partShell)] != partStatusWired {
				findings["codex-shell"] = maintenanceFinding{Title: "A decision from the owner is needed to change the login shell for Codex"}
			}
			hasMissingPart := false
			for part, status := range parts[tool] {
				hasMissingPart = hasMissingPart || (part != string(partShell) && status == partStatusMissing)
			}
			if !hasMissingPart {
				continue
			}
		}
		title := "Connect " + tool + " to Bashy"
		if tool == "codex" {
			title += " with its current login shell"
		}
		findings[tool] = maintenanceFinding{Title: title, Tool: tool}
	}
	for _, change := range survey.Changes {
		if tool, _, _ := strings.Cut(change, ": "); findings[tool].Tool != "" {
			continue // the actionable finding will be reported below
		}
		if err := journal(maintenanceEvent{Outcome: "changed", Finding: change}); err != nil {
			return nil, err
		}
		fmt.Fprintln(notices, "steward:", change)
	}
	return findings, nil
}

func healthFindings(ctx context.Context) (map[string]maintenanceFinding, error) {
	heal, err := loadMaintenanceSurvey(ctx, "self-heal", "bashy-self-heal-v1", "check", "--json")
	if err != nil {
		return nil, err
	}
	outpost, err := loadMaintenanceSurvey(ctx, "outpost-check", "bashy-outpost-check-v1", "--json")
	if err != nil {
		return nil, err
	}
	findings := make(map[string]maintenanceFinding)
	for _, row := range heal.Rows {
		switch row.Item {
		case "agent tools", "outpost":
			continue // handled by the wakeup and outpost surveys
		}
		switch row.Status {
		case "repair", "update", "check":
			findings[row.Item+":"+row.Status] = maintenanceFinding{Title: "Review Bashy " + row.Item + " (" + row.Status + ")"}
		}
	}
	for _, row := range outpost.Rows {
		switch row.Status {
		case "add", "check", "offline":
			findings["outpost:"+row.Item+":"+row.Status] = maintenanceFinding{Title: "Review Outpost " + row.Item + " (" + row.Status + ")"}
		}
	}
	return findings, nil
}

type maintenanceEvent struct {
	Duty    string   `json:"duty"`
	At      string   `json:"at"`
	Finding string   `json:"finding"`
	Outcome string   `json:"outcome"`
	Need    string   `json:"need,omitempty"`
	Undo    []string `json:"undo,omitempty"`
}

func stewardMaintenance(ctx context.Context, dir string, notices io.Writer, duty string) int {
	if err := maintainStewardHome(ctx, dir, notices, duty); err != nil {
		// Slice A journals the failed exit. Avoid repeating a transient
		// diagnostic to the person on every poll.
		return 1
	}
	return 0
}

func maintainStewardHome(ctx context.Context, dir string, notices io.Writer, duty string) error {
	lock, err := lockfile.AcquireWithin(filepath.Join(dir, "maintenance.lock"), time.Second, lockfile.Holder{Name: "steward maintenance"})
	if err != nil {
		return err
	}
	defer lock.Release()
	statePath := filepath.Join(dir, "maintenance-"+duty+".json")
	findings := make(map[string]maintenanceFinding)
	previous, err := os.ReadFile(statePath)
	if err == nil {
		if err := json.Unmarshal(previous, &findings); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	file, err := os.OpenFile(filepath.Join(dir, "duty-findings.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	journal := func(event maintenanceEvent) error {
		event.Duty = duty
		event.At = time.Now().UTC().Format(time.RFC3339Nano)
		return json.NewEncoder(file).Encode(event)
	}
	save := func() error {
		data, err := json.Marshal(findings)
		if err != nil {
			return err
		}
		if bytes.Equal(previous, data) {
			return nil
		}
		if err := writeFileAtomic(statePath, data); err != nil {
			return err
		}
		previous = data
		return nil
	}

	var fresh map[string]maintenanceFinding
	if duty == "health" {
		fresh, err = healthFindings(ctx)
	} else if note, _ := wakeupDueNote("bashy"); note != "" {
		fresh, err = wakeupFindings(ctx, notices, journal)
	}
	if err != nil {
		return err
	}
	if fresh != nil {
		for _, key := range slices.Sorted(maps.Keys(fresh)) {
			finding := fresh[key]
			if prior, ok := findings[key]; ok {
				fresh[key] = prior
				continue
			}
			if err := journal(maintenanceEvent{Outcome: "found", Finding: finding.Title}); err != nil {
				return err
			}
			fmt.Fprintln(notices, "steward:", finding.Title)
		}
		findings = fresh
		if err := save(); err != nil {
			return err
		}
	}

	policy, err := autopilotEnvironment(nil)
	if err != nil {
		return err
	}
	if policy == nil || policy.level == "observe" {
		return nil
	}
	for _, key := range slices.Sorted(maps.Keys(findings)) {
		if err := ctx.Err(); err != nil {
			return err
		}
		finding := findings[key]
		if finding.Attempted {
			continue
		}
		canInstall := finding.Tool != "" && maintenanceCanInstall(policy, finding.Tool)
		title := finding.Title
		if canInstall {
			title += "?"
		}
		if !canInstall || policy.level == "approve" {
			needKey := "steward:" + duty + ":" + key
			if finding.Need == "" {
				spec := ask.NeedSpec{Kind: "action", Key: needKey, Title: title, Refs: []string{"steward:" + duty}}
				if duty == "wakeup" && key == "codex-shell" {
					spec.At = "owner"
				}
				if canInstall {
					spec.Kind = "decision"
					spec.Options = []ask.ApprovalOption{{ID: "yes"}, {ID: "no"}}
					spec.Recommend = "yes"
				}
				request, err := maintenanceNeed(spec)
				if err != nil {
					return err
				}
				finding.Need = request.ID
				findings[key] = finding
				if err := save(); err != nil {
					return err
				}
				if err := journal(maintenanceEvent{Finding: title, Outcome: "needs", Need: request.ID}); err != nil {
					return err
				}
			}
			if !canInstall {
				continue
			}
			answer, ok := maintenanceResolve(ask.SourceNeeds, ask.PlanToken([]string{needKey}), "", []string{"needs", "decision", title})
			if !ok || !answer.Allowed() || answer.ApprovalID != finding.Need || answer.OptionID == "no" {
				continue
			}
		}

		undo := []string{"install-agent", finding.Tool, "--all", "--uninstall"}
		if err := journal(maintenanceEvent{Finding: title, Outcome: "installing", Need: finding.Need, Undo: undo}); err != nil {
			return err
		}
		finding.Attempted = true
		findings[key] = finding
		if err := save(); err != nil {
			return err
		}
		outcome := "connected"
		code := 0
		// Revalidate presence before acting on an earlier survey or answer.
		if _, err := installAgentLookPath(finding.Tool); err != nil {
			outcome = "tool no longer installed"
		} else if code = maintenanceInstall(ctx, finding.Tool); code != 0 {
			outcome = "connection failed"
		}
		if err := journal(maintenanceEvent{Finding: title, Outcome: outcome, Need: finding.Need, Undo: undo}); err != nil {
			return err
		}
		if code != 0 {
			return fmt.Errorf("install-agent %s exited %d", finding.Tool, code)
		}
		return nil // at most one change per tick
	}
	return nil
}
