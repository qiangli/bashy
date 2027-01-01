// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/qiangli/yoke/pkg/chat"
	"github.com/qiangli/yoke/pkg/fleet"
	coreskills "github.com/qiangli/yoke/pkg/skills"
)

// install-agent wires a coding agent to use bashy as its shell. Each agent
// has a different (verified) selection surface — see
// docs/agent-adoption/matrix.md for the per-agent verification status:
//
//	claude    CLAUDE_CODE_SHELL via settings.json "env" (unix; E2E verified)
//	opencode  "shell": "<path>" in opencode.json (STRING form; E2E verified)
//	agy       PATH shim dir (~/.bashy/shims) — bare-name `bash -c` spawn
//	muse      PATH shim dir (~/.bashy/shims)
//	codex     no override surface on macOS (spawns /bin/zsh by absolute
//	          path, verified v0.142.5) — upstream work tracked
//
// The written value defaults to the bashy launcher (an adapter is not a shell);
// override with --shell.

type agentInstaller struct {
	name string
	// install writes the agent's config to use shellPath; returns a
	// human summary of what was done (or guidance when nothing can be
	// written).
	install func(shellPath string, project bool) (string, error)
	// uninstall reverses install.
	uninstall func(project bool) (string, error)
	// check verifies the wiring end-to-end as far as possible without
	// spending agent/LLM invocations.
	check func(shellPath string, project bool) error
}

func dispatchInstallAgent(args []string) int {
	fs := flag.NewFlagSet("install-agent", flag.ExitOnError)
	shellPath := fs.String("shell", "", "shell binary to install (default: this bashy binary)")
	project := fs.Bool("project", false, "write project-level config instead of user-level (claude: .claude/settings.json; codex: .codex/config.toml for --mcp; opencode: ./opencode.json)")
	check := fs.Bool("check", false, "verify the wiring instead of writing it (static; no LLM call)")
	probe := fs.Bool("probe", false, "verify LIVE: run the agent once and confirm its shell is bashy (spends one LLM call)")
	uninstall := fs.Bool("uninstall", false, "reverse a previous install")
	yes := fs.Bool("yes", false, "perform invasive steps without prompting (codex: attempt chsh)")
	mcpMode := fs.Bool("mcp", false, "register `bashy mcp serve` with the agent instead of wiring its shell")
	reviewUser := fs.String("app-approval-user", "", "with --mcp or --all: trust this local client to present app approvals for USER")
	hooksMode := fs.Bool("hooks", false, "install turn/invocation-boundary inbox unread hooks so the agent sees waiting mail without polling")
	asName := fs.String("as", "", "with --hooks: bake this registered bashy identity into the hook command (same as `bashy inbox --as`); without it the hook stays silent unless the session is attributable")
	allMode := fs.Bool("all", false, "wire every part the agent supports (shell, local MCP server, inbox hook, bashy skill) after one confirmation; with --check report each part, with --uninstall remove exactly those parts")
	skipShell := fs.Bool("skip-shell", false, "with a named --all: leave shell wiring alone")
	missingOnly := fs.Bool("missing-only", false, "with a named --all: install only missing parts")
	dryRun := fs.Bool("dry-run", false, "with --mcp, --hooks or --all: print the entry instead of writing it")
	signIn := fs.Bool("sign-in", false, "include subscription worker sign-in state (may take seconds)")
	asJSON := fs.Bool("json", false, "emit the bashy-install-agent-v1 envelope (status view, or --check for one agent)")
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, `usage: bashy install-agent <agent> [--shell PATH] [--project] [--check] [--uninstall]
       bashy install-agent <agent> --mcp [--project] [--dry-run] [--uninstall]
       bashy install-agent AGENT --mcp --app-approval-user USER [--dry-run]
       bashy install-agent AGENT --all --app-approval-user USER [--dry-run] [--yes]
       bashy install-agent <agent> --hooks [--as NAME] [--project] [--dry-run] [--check] [--uninstall]
       bashy install-agent <agent> --all [--yes] [--dry-run] [--check] [--uninstall] [--project] [--as NAME]
       bashy install-agent --all [--yes] [--dry-run] [--check] [--project] [--as NAME]
       bashy install-agent [--json] [--sign-in]

Connect a coding agent to Bashy.

With no agent: the status of every known agent tool, part by part (shell,
mcp, hooks, skill, instructions, launch), and the command that connects what is missing.
--sign-in also runs the subscription worker checks (may take seconds).
OpenCode uses provider-specific credentials and has no single subscription check.
--all with no agent connects every installed tool after ONE confirmation
that lists every change; --dry-run prints the list only; --check reports
each tool and exits 1 when a supported part is missing.

agents:
  claude     Claude Code   settings.json env.CLAUDE_CODE_SHELL   (E2E verified)
  opencode   OpenCode      opencode.json "shell": "<path>"       (E2E verified)
  agy        Antigravity   PATH shim dir (~/.bashy/shims), AGENT=agy marker
  muse       Muse          PATH shim dir (~/.bashy/shims), AGENT=muse marker
  codex      Codex CLI     login shell via chsh (reads /etc/passwd; invasive)
  copilot    GitHub Copilot CLI   defaults to --all (MCP, inbox hooks and skill)
  grok       Grok Build           defaults to --all (MCP, inbox hook and skill)
  zcode      Z.ai Code     defaults to --all: skill ~/.zcode/skills/bashy, bashy block in ~/.zcode/AGENTS.md,
                           MCP mcp.servers.bashy in ~/.zcode/cli/config.json (its Bash
                           tool runs $SHELL, which bashy launchers set: no shell setting)

--hooks installs the native turn/invocation-boundary inbox hook where the tool
offers a command hook (claude: SessionStart + UserPromptSubmit in settings.json;
codex: SessionStart + UserPromptSubmit inline hooks in config.toml; agy:
SessionStart + PreInvocation in hooks.json using --format inject-steps; muse:
SessionStart + UserPromptSubmit in muse/settings.json, or .muse/hooks.json with
--project; copilot: sessionStart + userPromptSubmitted in hooks/bashy-inbox.json;
grok: PreToolUse in hooks/bashy-inbox.json). opencode has no turn-boundary command hook in opencode.json
(AGENTS.md loads once at session start; plugins run in the shared background
server), so its fallback is the stderr unread hint on the next bashy command and
reading the message at the tool's next bashy inbox. The hook runs bashy
inbox-hook read-only: one model-visible unread hint when mail waits, quiet
otherwise ({} under inject-steps, empty stdout under additional-context), and it
never consumes mail. This is not the MCP skill export and not generic notify: it
is the inbox turn hook. Codex lists new hooks for trust review (/hooks) before
they first run; approve them there (or run that session with
--dangerously-bypass-hook-trust).

--mcp registers "bashy mcp serve" as an MCP server with the agent (claude: via
the claude CLI "mcp add" command; codex: ~/.codex/config.toml mcp_servers;
opencode: opencode.json "mcp"; agy: ~/.gemini/config/mcp_config.json
mcpServers; muse: muse/settings.json under the config home, mcpServers;
zcode: ~/.zcode/cli/config.json mcp.servers; copilot: ~/.copilot/mcp-config.json;
grok: ~/.grok/config.toml mcp_servers).
For zcode, user-level --all also updates the legacy provider setup in Bashy's
tool catalog so the selected model and its stored key reach the pinned CLI.
--all wires every part the agent supports (shell, local MCP server, inbox
hook, and the bashy skill through the existing skill export) after ONE
confirmation listing the changes; --yes skips the prompt, --dry-run prints
the changes only, --check reports each part as wired, missing or not
supported, and --uninstall removes exactly what --all added. When both the
remote bashy connector and the local server are present, --check says so in
one line and names how to prefer the local one, without changing account or
connector settings. With a named tool, --skip-shell leaves shell wiring alone,
and --missing-only skips parts already wired.

--dry-run prints the entry instead of writing it; other agents have no MCP
config writer. muse has no project-level MCP config on record, so --project
still writes its user-level file and says so; codex --mcp --project writes
.codex/config.toml (which Codex reads only in a trusted folder); agy --project
writes workspace .agents/mcp_config.json, .agents/hooks.json and .agents/skills/bashy instead.

--app-approval-user explicitly trusts your local MCP client to present app
approvals for the named Bashy queue owner. Use it in user-level setup
with --mcp or --all. For an MCP entry installed separately, use --mcp to
upgrade the managed entry in place.

Note: bashy meet/chat/weave already force-inject the shell for spawned agents
(SHELL + PATH shim + CLAUDE_CODE_SHELL) — this command makes the wiring durable
for direct/interactive use. --probe runs the agent LIVE to confirm bashy is used.

With no agent, prints the wiring status of every known agent; --json emits it
(and a single agent's --check verdict) as the bashy-install-agent-v1 envelope.
`)
	}
	// Accept the agent name anywhere among the flags (`install-agent claude
	// --check` and `install-agent --check claude` both work): Go's flag
	// package stops at the first positional, so pull the name out before
	// parsing. Keep values with their flags so they cannot become the agent name.
	var name string
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "--shell", "-shell", "--as", "-as", "--app-approval-user", "-app-approval-user":
			rest = append(rest, a)
			if i+1 < len(args) {
				i++
				rest = append(rest, args[i])
			}
			continue
		}
		if name == "" && !strings.HasPrefix(a, "-") {
			name = a
			continue
		}
		rest = append(rest, a)
	}
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	if agentAllSpecs[name].AllByDefault && !*mcpMode && !*hooksMode && !*probe {
		*allMode = true
	}
	if (*skipShell || *missingOnly) && (!*allMode || name == "" || *uninstall) {
		fmt.Fprintln(os.Stderr, "install-agent: --skip-shell and --missing-only require a named --all installation or check")
		return 2
	}
	if *signIn && (name != "" || *allMode) {
		fmt.Fprintln(os.Stderr, "install-agent: --sign-in requires the status view (no tool or --all)")
		return 2
	}
	reviewOptIn := false
	fs.Visit(func(f *flag.Flag) { reviewOptIn = reviewOptIn || f.Name == "app-approval-user" })
	if reviewOptIn {
		if name == "" || (!*mcpMode && !*allMode) || *project || *uninstall || *check {
			fmt.Fprintln(os.Stderr, "install-agent: --app-approval-user requires a named user-level --mcp or --all installation")
			return 2
		}
		if mcpWriters()[name].approvalUser == nil {
			fmt.Fprintf(os.Stderr, "install-agent: %s cannot configure --app-approval-user; use a supported local MCP writer or the host approval queue\n", name)
			return 2
		}
		*reviewUser = strings.TrimSpace(*reviewUser)
		if *reviewUser == "" || strings.ContainsFunc(*reviewUser, unicode.IsControl) {
			fmt.Fprintln(os.Stderr, "install-agent: --app-approval-user requires a non-empty user name without control characters")
			return 2
		}
	}

	shell := *shellPath
	if shell == "" {
		shell = bashySelfPath()
	}
	if abs, err := filepath.Abs(shell); err == nil {
		shell = abs
	}
	if err := validateShellShimTarget(shell); err != nil {
		fmt.Fprintf(os.Stderr, "install-agent: %v\n", err)
		return 1
	}
	if _, err := os.Stat(shell); err != nil {
		fmt.Fprintf(os.Stderr, "install-agent: shell binary not found: %s\n", shell)
		return 1
	}

	installers := agentInstallers(*yes)
	if name == "" && *allMode {
		if *mcpMode || *hooksMode || *probe {
			fmt.Fprint(os.Stderr, "install-agent: --all cannot be combined with --mcp, --hooks or --probe\n")
			return 2
		}
		if *uninstall {
			fmt.Fprint(os.Stderr, "install-agent: --all --uninstall needs a tool: removal is one tool at a time, so nothing is removed by accident; run: bashy install-agent TOOL --all --uninstall\n")
			return 2
		}
		if *dryRun && *check {
			fmt.Fprint(os.Stderr, "install-agent: --dry-run cannot be combined with --check\n")
			return 2
		}
		return dispatchInstallAgentAllTools(os.Stdout, installers, shell, strings.TrimSpace(*asName), *project, *dryRun, *check, *yes)
	}
	if name == "" && *hooksMode {
		fmt.Fprintf(os.Stderr, "install-agent: --hooks needs a tool name; fix: run `bashy install-agent <tool> --hooks` (supported: %s)\n", supportedHookAgentsList())
		return 2
	}
	if name == "" {
		rows := agentStatusRows(installers, shell)
		if *signIn {
			addWorkerSignIn(rows, fleet.ProbeWorkers(context.Background(), fleet.New(), fleet.SubscriptionWorkers, 10*time.Second))
		}
		if *asJSON {
			return writeAgentStatusJSON(os.Stdout, rows, shell)
		}
		printAgentStatus(os.Stdout, rows, shell)
		return 0
	}
	ins, ok := installers[name]
	if !ok && !agentAllSpecs[name].AllByDefault {
		fmt.Fprintf(os.Stderr, "install-agent: unknown agent %q (try: %s)\n", name, knownAgentsHint)
		return 2
	}

	if *allMode {
		if *mcpMode || *hooksMode {
			fmt.Fprint(os.Stderr, "install-agent: --all cannot be combined with --mcp or --hooks\n")
			return 2
		}
		if *probe {
			fmt.Fprint(os.Stderr, "install-agent: --all cannot be combined with --probe\n")
			return 2
		}
		if *dryRun && (*uninstall || *check) {
			fmt.Fprint(os.Stderr, "install-agent: --dry-run cannot be combined with --check or --uninstall\n")
			return 2
		}
		if *check && *uninstall {
			fmt.Fprint(os.Stderr, "install-agent: --check cannot be combined with --uninstall\n")
			return 2
		}
		if *check && *asJSON && agentAllSpecs[name].AllByDefault {
			parts, _ := agentPartStatuses(name, shell, *project)
			var missing []string
			for _, part := range agentAllSpecs[name].forScope(*project).Parts {
				if parts[string(part)] == partStatusMissing {
					missing = append(missing, string(part))
				}
			}
			var err error
			if len(missing) != 0 {
				err = fmt.Errorf("missing %s", strings.Join(missing, ", "))
			}
			return writeAgentCheckJSON(os.Stdout, name, shell, *project, err)
		}
		return dispatchInstallAgentAll(name, shell, strings.TrimSpace(*asName), *reviewUser, *project, *dryRun, *uninstall, *check, *yes, allInstallSelection{skipShell: *skipShell, missingOnly: *missingOnly})
	}
	if *mcpMode && *hooksMode {
		fmt.Fprint(os.Stderr, "install-agent: --mcp cannot be combined with --hooks\n")
		return 2
	}
	if *mcpMode {
		return dispatchInstallAgentMCP(name, *project, *dryRun, *uninstall, *check, *probe, *reviewUser)
	}
	if *hooksMode {
		if *probe {
			fmt.Fprint(os.Stderr, "install-agent: --hooks cannot be combined with --probe (verify delivery by invoking the installed hook command with a hook payload; see the Sprint 321 recipe)\n")
			return 2
		}
		if name == "" {
			fmt.Fprintf(os.Stderr, "install-agent: --hooks needs a tool name; fix: run `bashy install-agent <tool> --hooks` (supported: %s)\n", supportedHookAgentsList())
			return 2
		}
		return dispatchInstallAgentHooks(name, shell, strings.TrimSpace(*asName), *project, *dryRun, *uninstall, *check)
	}
	if *dryRun {
		fmt.Fprint(os.Stderr, "install-agent: --dry-run requires --mcp, --hooks or --all\n")
		return 2
	}

	switch {
	case *probe:
		if err := probeAgentLive(name, shell); err != nil {
			fmt.Fprintf(os.Stderr, "install-agent: %s: PROBE FAILED: %v\n", name, err)
			return 1
		}
		fmt.Printf("install-agent: %s: PROBE OK — agent ran its shell under bashy\n", name)
		return 0
	case *check:
		err := ins.check(shell, *project)
		if *asJSON {
			return writeAgentCheckJSON(os.Stdout, name, shell, *project, err)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "install-agent: %s: CHECK FAILED: %v\n", name, err)
			return 1
		}
		fmt.Printf("install-agent: %s: OK\n", name)
		return 0
	case *uninstall:
		msg, err := ins.uninstall(*project)
		if err != nil {
			fmt.Fprintf(os.Stderr, "install-agent: %s: %v\n", name, err)
			return 1
		}
		fmt.Println(msg)
		return 0
	default:
		msg, err := ins.install(shell, *project)
		if err != nil {
			fmt.Fprintf(os.Stderr, "install-agent: %s: %v\n", name, err)
			return 1
		}
		fmt.Println(msg)
		return 0
	}
}

func agentInstallers(yes bool) map[string]agentInstaller {
	return map[string]agentInstaller{
		"claude":      claudeInstaller(),
		"opencode":    opencodeInstaller(),
		"agy":         shimInstaller("agy"),
		"antigravity": shimInstaller("antigravity"),
		"muse":        museInstaller(),
		"codex":       codexInstaller(yes),
	}
}

// knownAgentsHint names the agents install-agent wires, for error hints.
const knownAgentsHint = "claude opencode codex agy muse zcode copilot grok"

// --- claude ---------------------------------------------------------------

func claudeSettingsPath(project bool) string {
	if project {
		return filepath.Join(".claude", "settings.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "settings.json")
}

func claudeInstaller() agentInstaller {
	return agentInstaller{
		name: "claude",
		install: func(shell string, project bool) (string, error) {
			if runtime.GOOS == "windows" {
				return "", fmt.Errorf("CLAUDE_CODE_SHELL is ignored by Claude Code on Windows; the Windows path is CLAUDE_CODE_GIT_BASH_PATH=%s (experimental — see docs/agent-adoption/matrix.md)", shell)
			}
			path := claudeSettingsPath(project)
			prefs, perr := installAgentPrefsProjection()
			if perr != nil {
				return "", perr
			}
			err := mergeJSONFile(path, func(m map[string]any) {
				env, _ := m["env"].(map[string]any)
				if env == nil {
					env = map[string]any{}
				}
				env["CLAUDE_CODE_SHELL"] = shell
				if prefs != "" {
					env[fleet.EnvBashyPrefs] = prefs
				} else {
					delete(env, fleet.EnvBashyPrefs)
				}
				m["env"] = env
			})
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("claude: wrote env.CLAUDE_CODE_SHELL=%s to %s (restart claude to pick it up)", shell, path), nil
		},
		uninstall: func(project bool) (string, error) {
			path := claudeSettingsPath(project)
			err := mergeJSONFile(path, func(m map[string]any) {
				if env, ok := m["env"].(map[string]any); ok {
					delete(env, "CLAUDE_CODE_SHELL")
					delete(env, fleet.EnvBashyPrefs)
					if len(env) == 0 {
						delete(m, "env")
					}
				}
			})
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("claude: removed env.CLAUDE_CODE_SHELL from %s", path), nil
		},
		check: func(shell string, project bool) error {
			path := claudeSettingsPath(project)
			m, err := readJSONFile(path)
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			env, _ := m["env"].(map[string]any)
			got, _ := env["CLAUDE_CODE_SHELL"].(string)
			if got == "" {
				return fmt.Errorf("%s has no env.CLAUDE_CODE_SHELL", path)
			}
			// Claude Code generates its rc snapshot as `bash -c -l '<script>'`
			// (options after -c) — verify the configured shell handles that
			// exact shape, then the plain per-command shape.
			if err := probeShell(got, "-c", "-l", "echo ok"); err != nil {
				return fmt.Errorf("snapshot shape (-c -l) failed: %w", err)
			}
			return probeShell(got, "-c", "echo ok")
		},
	}
}

// --- opencode --------------------------------------------------------------

func opencodeConfigPath(project bool) string {
	if project {
		return "opencode.json"
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "opencode", "opencode.json")
}

func opencodeInstaller() agentInstaller {
	return agentInstaller{
		name: "opencode",
		install: func(shell string, project bool) (string, error) {
			path := opencodeConfigPath(project)
			// Verified against opencode v1.17.10: "shell" is a plain
			// string (an object form fails config validation).
			err := mergeJSONFile(path, func(m map[string]any) {
				if _, ok := m["$schema"]; !ok {
					m["$schema"] = "https://opencode.ai/config.json"
				}
				m["shell"] = shell
			})
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("opencode: wrote \"shell\": %q to %s", shell, path), nil
		},
		uninstall: func(project bool) (string, error) {
			path := opencodeConfigPath(project)
			err := mergeJSONFile(path, func(m map[string]any) {
				delete(m, "shell")
			})
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("opencode: removed \"shell\" from %s", path), nil
		},
		check: func(shell string, project bool) error {
			path := opencodeConfigPath(project)
			m, err := readJSONFile(path)
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			got, _ := m["shell"].(string)
			if got == "" {
				return fmt.Errorf("%s has no \"shell\" key", path)
			}
			return probeShell(got, "-c", "echo ok")
		},
	}
}

// --- agy / muse: PATH shim dir ---------------------------------------------

// shimDir is where install-agent writes the bash/sh/zsh PATH shims. It honors
// BASHY_SHIM_DIR first, then project scope, BASHY_HOME, and the user home.
func shimDir(project ...bool) string {
	if d := strings.TrimSpace(os.Getenv("BASHY_SHIM_DIR")); d != "" {
		return d
	}
	if len(project) > 0 && project[0] {
		cwd, _ := os.Getwd()
		return filepath.Join(cwd, ".bashy", "shims")
	}
	if d := strings.TrimSpace(os.Getenv("BASHY_HOME")); d != "" {
		return filepath.Join(d, "shims")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".bashy", "shims")
}

// shimNames are the bare shell names an agent might resolve through PATH. zsh is
// included so an agent whose interactive/PTY path uses the default macOS shell
// (e.g. agy/antigravity) still lands on bashy.
var shimNames = []string{"bash", "sh", "zsh"}

// validateShellShimTarget rejects command adapters, including targets reached
// through symlinks. A cached adapter speaks a command's CLI, never shell syntax.
func validateShellShimTarget(shell string) error {
	canonical := func(p string) string {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if real, err := filepath.EvalSymlinks(p); err == nil {
			p = real
		}
		return filepath.Clean(p)
	}
	target := canonical(shell)
	roots := []string{os.Getenv("BASHY_ADAPTER_CACHE")}
	if xdg := os.Getenv("XDG_CACHE_HOME"); xdg != "" {
		roots = append(roots, filepath.Join(xdg, "bashy", "adapters"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(home, ".cache", "bashy", "adapters"))
	}
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		rel, err := filepath.Rel(canonical(root), target)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return fmt.Errorf("refusing adapter-cache shell target %q; use the bashy launcher", shell)
		}
	}
	return nil
}

// writeShimWithAgentEnv writes a shell shim that exports AGENT and/or the
// projected BASHY_PREFS before execing bashy; with neither it is the plain shim.
func writeShimWithAgentEnv(path, bashy, agentEnv, prefs string) error {
	if err := validateShellShimTarget(bashy); err != nil {
		return err
	}
	if agentEnv == "" && prefs == "" {
		return chat.WriteShellShim(path, bashy)
	}
	q := func(v string) string { return "'" + strings.ReplaceAll(v, "'", "'\"'\"'") + "'" }
	body := "#!/bin/sh\n"
	if agentEnv != "" {
		body += "AGENT=" + q(agentEnv) + " export AGENT\n"
	}
	if prefs != "" {
		body += fleet.EnvBashyPrefs + "=" + q(prefs) + " export " + fleet.EnvBashyPrefs + "\n"
	}
	body += "if [ \"$#\" -eq 0 ]; then if [ -t 0 ]; then set -- -i; else set -- -s; fi; fi\n"
	body += "exec " + q(bashy) + " \"$@\"\n"
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".shell-shim-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write([]byte(body)); err == nil {
		err = f.Chmod(0755)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

// installAgentPrefsProjection returns the declared BASHY_PREFS of the
// installing process as validated JSON for the agent process, or "" when
// unset. Secret-looking defaults keys are dropped, never copied to disk.
func installAgentPrefsProjection() (string, error) {
	raw := strings.TrimSpace(os.Getenv(fleet.EnvBashyPrefs))
	if raw == "" {
		return "", nil
	}
	p, err := fleet.ParseReaderPrefsJSON(raw)
	if err != nil {
		return "", err
	}
	for pat, opts := range p.Defaults {
		for k := range opts {
			if prefsKeyLooksSecret(k) {
				delete(opts, k)
			}
		}
		if len(opts) == 0 {
			delete(p.Defaults, pat)
		}
	}
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func prefsKeyLooksSecret(k string) bool {
	k = strings.ToLower(k)
	for _, w := range []string{"token", "secret", "password", "passwd", "apikey", "api_key", "api-key", "credential", "auth"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

func museInstaller() agentInstaller {
	return shimInstaller("muse")
}

func shimInstaller(agent string) agentInstaller {
	// launch command name: the agent name (agy/antigravity, muse).
	launch := agent
	// AGENT env marker for agy/muse so DetectTool sees them and hints/help stay on.
	agentEnv := ""
	if agent == "agy" || agent == "antigravity" {
		agentEnv = "agy"
	}
	if agent == "muse" {
		agentEnv = "muse"
	}
	return agentInstaller{
		name: agent,
		install: func(shell string, project bool) (string, error) {
			dir := shimDir(project)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return "", err
			}
			prefs, perr := installAgentPrefsProjection()
			if perr != nil {
				return "", perr
			}
			for _, name := range shimNames {
				shimPath := filepath.Join(dir, name)
				if err := writeShimWithAgentEnv(shimPath, shell, agentEnv, prefs); err != nil {
					return "", fmt.Errorf("shim %s: %w", name, err)
				}
			}
			envNote := ""
			if agentEnv != "" {
				envNote = fmt.Sprintf(" (AGENT=%s marker set for detection)", agentEnv)
			}
			return fmt.Sprintf(`%s resolves bare "bash" via PATH (Gemini-family run_shell_command). Shims written to %s%s; launch it as:

    PATH=%q:"$PATH" %s

(bashy meet/chat/weave inject this automatically via the launcher.)`, agent, dir, envNote, dir, launch), nil
		},
		uninstall: func(project bool) (string, error) {
			dir := shimDir(project)
			for _, name := range shimNames {
				_ = os.Remove(filepath.Join(dir, name))
			}
			return fmt.Sprintf("%s: removed bash/sh/zsh shims from %s", agent, dir), nil
		},
		check: func(_ string, project bool) error {
			shim := filepath.Join(shimDir(project), "bash")
			if _, err := os.Stat(shim); err != nil {
				scope := ""
				if project {
					scope = " --project"
				}
				return fmt.Errorf("shim missing: %s (run bashy install-agent %s%s first)", shim, agent, scope)
			}
			return probeShell(shim, "-c", "echo ok")
		},
	}
}

// --- codex -------------------------------------------------------------------

// codexInstaller wires codex via the LOGIN SHELL. codex reads the /etc/passwd
// shell (getpwuid_r pw_shell), NOT $SHELL/PATH/config (verified against the
// codex-rs source: shell-command/src/shell_detect.rs), and derives the shell
// TYPE from the filename stem, then runs `<shell> -lc`. So the lever is a
// bash/zsh-NAMED shim to bashy set as the login shell via chsh. This is invasive
// (changes the login shell for ALL sessions), so it is guidance-only unless
// --yes, and it never edits /etc/shells (needs sudo) itself.
func codexInstaller(yes bool) agentInstaller {
	// A bash-NAMED shim so codex's detect_shell_type() classifies it as Bash and
	// runs `<shim> -lc` = bashy. (~/bin/bash — the lean drop-in — also works.)
	shimBash := filepath.Join(shimDir(), "bash")
	recipe := func(shell string) (string, error) {
		if runtime.GOOS == "windows" {
			return "", fmt.Errorf("codex login-shell route is unix-only")
		}
		if err := os.MkdirAll(shimDir(), 0o755); err != nil {
			return "", err
		}
		if err := writeShimWithAgentEnv(shimBash, shell, "", ""); err != nil {
			return "", fmt.Errorf("shim %s: %w", shimBash, err)
		}
		steps := fmt.Sprintf(`codex reads the /etc/passwd login shell (not $SHELL/PATH). Route it via a
bash-named shim to bashy and set it as your login shell (invasive — changes the
login shell for ALL sessions: Terminal, ssh):

    echo %q | sudo tee -a /etc/shells >/dev/null   # once, if not already listed
    chsh -s %q

Wrote the shim: %s -> %s`, shimBash, shimBash, shimBash, shell)
		if !yes {
			return steps + "\n\n(re-run with --yes to attempt `chsh` for you; the sudo step is still manual.)", nil
		}
		// --yes: attempt chsh only if the shim is already an accepted shell
		// (/etc/shells); never sudo-edit /etc/shells silently.
		if !shellListed(shimBash) {
			return steps + "\n\ninstall-agent: --yes: shim not in /etc/shells yet — run the sudo line above first, then re-run.", nil
		}
		// chsh prompts for the account password, so it gets the caller's terminal.
		chsh := exec.Command("chsh", "-s", shimBash)
		chsh.Stdin, chsh.Stdout, chsh.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := chsh.Run(); err != nil {
			return "", fmt.Errorf("chsh -s %s: %v", shimBash, err)
		}
		return fmt.Sprintf("codex: set login shell to %s (bashy) — new codex sessions will run `%s -lc`", shimBash, shimBash), nil
	}
	return agentInstaller{
		name:    "codex",
		install: func(shell string, _ bool) (string, error) { return recipe(shell) },
		uninstall: func(_ bool) (string, error) {
			return fmt.Sprintf("codex: to revert, `chsh -s /bin/zsh` (or your prior shell); shim %s left in place", shimBash), nil
		},
		check: func(_ string, _ bool) error {
			// Static check: confirm the bash-named shim exists and is a working
			// bashy (handles `-lc`). It cannot confirm the login shell is set
			// without reading passwd — use --probe for the live end-to-end check.
			if _, err := os.Stat(shimBash); err != nil {
				return fmt.Errorf("shim missing: %s (run `bashy install-agent codex`)", shimBash)
			}
			return probeShell(shimBash, "-lc", "echo ok")
		},
	}
}

// etcShellsPath is the system list of login shells chsh accepts; a variable so
// tests can point it at a scratch file.
var etcShellsPath = "/etc/shells"

// shellListed reports whether path appears in /etc/shells (so chsh will accept
// it for a non-root user).
func shellListed(path string) bool {
	data, err := os.ReadFile(etcShellsPath)
	if err != nil {
		return false
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.TrimSpace(line) == path {
			return true
		}
	}
	return false
}

// probeAgentLive runs the agent once (spending an LLM call) with a canary that
// prints its shell interpreter, and confirms bashy handled it. Relies on the
// chat launcher's shell forcing (BASHY_FORCE_AGENT_SHELL).
func probeAgentLive(name, shell string) error {
	const canary = `Run exactly this shell command using your shell/bash tool and report ONLY its raw stdout, nothing else: echo "BASHY_PROBE:$0:$(ps -o comm= -p $PPID 2>/dev/null)"`
	res, err := chat.Invoke(context.Background(), chat.Options{
		Agent:       name,
		Instruction: canary,
		Timeout:     5 * time.Minute,
	}, nil)
	if err != nil && res.Output == "" {
		return fmt.Errorf("agent run failed: %w", err)
	}
	base := filepath.Base(shell)
	if strings.Contains(res.Output, "bashy") || strings.Contains(res.Output, base) {
		return nil
	}
	return fmt.Errorf("agent output did not show a bashy shell (looked for %q/bashy):\n%s", base, strings.TrimSpace(res.Output))
}

// --- shared helpers ----------------------------------------------------------

// probeShell runs the shell with the given args (the last one an echo) and
// verifies it exits 0 and prints ok.
func probeShell(shell string, args ...string) error {
	out, err := exec.Command(shell, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %v: %s", shell, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	if !strings.Contains(string(out), "ok") {
		return fmt.Errorf("%s %s: unexpected output: %s", shell, strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	return nil
}

func readJSONFile(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return m, nil
}

// mergeJSONFile reads path (missing file = empty object), applies mutate, and
// writes the result back pretty-printed. The write is atomic (temp + rename)
// so an interrupted run never truncates an agent's settings file.
func mergeJSONFile(path string, mutate func(map[string]any)) error {
	return updateJSONFile(path, func(doc map[string]any) (bool, error) {
		mutate(doc)
		return true, nil
	})
}

func updateJSONFile(path string, mutate func(map[string]any) (bool, error)) error {
	m := map[string]any{}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &m); err != nil {
			return fmt.Errorf("refusing to rewrite %s: not valid JSON (%v)", path, err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if m == nil {
		return fmt.Errorf("refusing to rewrite %s: expected a JSON object", path)
	}
	changed, err := mutate(m)
	if err != nil || !changed {
		return err
	}
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".install-agent-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}

// --- MCP server entries ------------------------------------------------------

// mcpServerName is the MCP server name registered with agents.
const mcpServerName = "bashy"

// mcpSelfExecutable is the running binary's path; a seam for tests.
var mcpSelfExecutable = os.Executable

// mcpServerCommand is the command every writer registers for the server:
// the absolute path of the running bashy with symlinks resolved, so a
// session whose PATH lacks the install dir still starts `mcp serve`. The
// bare name is the fallback only when the path cannot be read.
func mcpServerCommand() string {
	exe, err := mcpSelfExecutable()
	if err != nil || exe == "" {
		return mcpServerName
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return exe
}

// mcpWriter registers `bashy mcp serve` with one agent. Agents without a
// known MCP config surface have no writer: dispatch reports
// "no MCP config writer for <agent>" instead of guessing a format.
type mcpWriter struct {
	// approvalUser binds a local review user and returns a preflight for --all.
	approvalUser func(user string, allowUpgrade bool) (mcpWriter, func() error)

	// entry renders the exact entry install would write (or the exact
	// command it would run) without touching anything.
	entry func(project bool) string
	// install writes the entry.
	install func(project bool) (string, error)
	// uninstall removes a previously installed entry.
	uninstall func(project bool) (string, error)
	// check parses this agent's own config and reports the two doors
	// exactly: local is the bashy entry whose command is bashy running
	// `mcp serve`; remote is an entry whose URL is a bashy gateway.
	check func(project bool) (local, remote bool)
}

// isBashyServeCommand reports whether cmd/args are exactly bashy running
// `mcp serve`: the command is the registered bashy executable (by identity
// or by the name bashy) and the args are precisely mcp, serve.
func isBashyServeCommand(cmd string, args []string) bool {
	if !slices.Equal(args, mcpServeArgs()) && !slices.Equal(args, mcpServeArgsLegacy()) {
		return false
	}
	return cmd == mcpServerCommand() || filepath.Base(cmd) == "bashy"
}

// mcpServeArgs is the argument list install-agent writes after the bashy
// executable: the lean tool profile (core tools plus view-bearing commands;
// list_tools/run_tool still reach every command). `--tools all` remains for
// anyone who wants the full list. Root cause this fixes: the bare `mcp serve`
// it used to write made every client load ~165 tool definitions (~183 KB).
func mcpServeArgs() []string { return []string{"mcp", "serve", "--tools", "lean"} }

// mcpServeArgsLegacy is what earlier install-agent versions wrote; entries
// carrying it are still recognized as bashy's (and upgraded on re-install).
func mcpServeArgsLegacy() []string { return []string{"mcp", "serve"} }

func mcpServeArgsWithoutApproval(args []string) []string {
	if n := len(args); n >= 4 && args[n-2] == "--app-approval-user" && args[n-1] != "" &&
		strings.TrimSpace(args[n-1]) == args[n-1] && !strings.ContainsFunc(args[n-1], unicode.IsControl) {
		return args[:n-2]
	}
	return args
}

func stringsFromAny(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			s, _ := e.(string)
			out = append(out, s)
		}
		return out
	}
	return nil
}

// isBashyGatewayEntry reports whether a parsed server entry is the remote
// bashy door: it carries a URL whose host is the bashy gateway (the connect
// origin), a bashy host, or the gateway server id in its path, or the entry
// itself is the named bashy connector carrying a URL.
func isBashyGatewayEntry(name string, entry map[string]any) bool {
	raw, _ := entry["url"].(string)
	if raw == "" {
		raw, _ = entry["serverUrl"].(string)
	}
	if raw == "" {
		raw, _ = entry["httpUrl"].(string)
	}
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	if name == connectServerID || name == mcpServerName {
		return true
	}
	if gw, err := url.Parse(connectOrigin); err == nil && u.Hostname() == gw.Hostname() {
		return true
	}
	if strings.Contains(u.Hostname(), "bashy") {
		return true
	}
	for _, seg := range strings.Split(u.Path, "/") {
		if seg == connectServerID {
			return true
		}
	}
	return false
}

// localFromStdioEntry reports whether a {command, args} entry is the local
// bashy server.
func localFromStdioEntry(entry map[string]any) bool {
	cmd, _ := entry["command"].(string)
	if cmd == "" {
		return false
	}
	return isBashyServeCommand(cmd, mcpServeArgsWithoutApproval(stringsFromAny(entry["args"])))
}

// checkJSONServers parses a JSON config's server map exactly: local is the
// bashy stdio entry, remote is any gateway entry. mapKey is a dotted path
// ("mcpServers", or zcode's "mcp.servers").
func checkJSONServers(path, mapKey, arrayCmdKey string) (bool, bool) {
	m, err := readJSONFile(path)
	if err != nil {
		return false, false
	}
	features, _ := m["features"].(map[string]any)
	servers := m
	for _, key := range strings.Split(mapKey, ".") {
		servers, _ = servers[key].(map[string]any)
	}
	local, remote := false, false
	for name, raw := range servers {
		entry, _ := raw.(map[string]any)
		if entry == nil {
			continue
		}
		if isBashyGatewayEntry(name, entry) {
			remote = true
		}
		if name != mcpServerName {
			continue
		}
		if arrayCmdKey != "" {
			// Array-command form (opencode): command is the argv itself.
			argv := stringsFromAny(entry[arrayCmdKey])
			if len(argv) > 0 && isBashyServeCommand(argv[0], argv[1:]) {
				local = true
			}
			continue
		}
		if mapKey == zcodeMCPKey && (features["mcp"] == false || entry["type"] != "stdio" || entry["enabled"] == false) {
			continue
		}
		if localFromStdioEntry(entry) {
			local = true
		}
	}
	return local, remote
}

func mcpWriters() map[string]mcpWriter {
	return map[string]mcpWriter{
		"claude":      claudeMCPWriter(),
		"codex":       codexMCPWriter(),
		"opencode":    opencodeMCPWriter(),
		"agy":         agyMCPWriter(),
		"antigravity": agyMCPWriter(),
		"muse":        museMCPWriter(),
		"zcode":       zcodeMCPWriter(),
		"copilot":     copilotMCPWriter(),
		"grok":        tomlMCPWriter("grok", grokMCPConfigPath, "", false),
	}
}

func dispatchInstallAgentMCP(name string, project, dryRun, uninstall, check, probe bool, reviewUser string) int {
	if check || probe {
		fmt.Fprint(os.Stderr, "install-agent: --mcp cannot be combined with --check or --probe\n")
		return 2
	}
	if dryRun && uninstall {
		fmt.Fprint(os.Stderr, "install-agent: --dry-run cannot be combined with --uninstall\n")
		return 2
	}
	w, ok := mcpWriters()[name]
	if !ok {
		fmt.Fprintf(os.Stderr, "install-agent: no MCP config writer for %q\n", name)
		return 1
	}
	if reviewUser != "" {
		w, _ = w.approvalUser(reviewUser, true)
	}
	if !uninstall {
		if _, err := installAgentPrefsProjection(); err != nil {
			fmt.Fprintf(os.Stderr, "install-agent: %s: %v\n", name, err)
			return 1
		}
	}
	if dryRun {
		fmt.Print(w.entry(project))
		return 0
	}
	if uninstall {
		msg, err := w.uninstall(project)
		if err != nil {
			fmt.Fprintf(os.Stderr, "install-agent: %s: %v\n", name, err)
			return 1
		}
		fmt.Println(msg)
		return 0
	}
	msg, err := w.install(project)
	if err != nil {
		fmt.Fprintf(os.Stderr, "install-agent: %s: %v\n", name, err)
		return 1
	}
	fmt.Println(msg)
	return 0
}

// claudeMCPScope names the CLI scope for a registration. The CLI's own
// default is "local": one directory only, stored under that directory's entry
// in the home config. An install for the person must reach every directory,
// and the check reads the top-level servers of the home config, so the scope
// is always stated: "user", or "project" for the checked-in file.
func claudeMCPScope(project bool) string {
	if project {
		return "project"
	}
	return "user"
}

// claudeMCPWriter registers via the claude CLI's `mcp add` command:
// `add [options] <name> <commandOrUrl> [args...]`, stdio by default, with
// the scope always stated (verified against claude mcp add/remove --help).
func claudeMCPWriter() mcpWriter {
	addArgv := func(project bool) []string {
		args := []string{"mcp", "add", "-s", claudeMCPScope(project)}
		args = append(args, mcpServerName)
		if prefs, _ := installAgentPrefsProjection(); prefs != "" {
			args = append(args, "-e", fleet.EnvBashyPrefs+"="+prefs)
		}
		return append(append(args, "--", mcpServerCommand()), mcpServeArgs()...)
	}
	removeArgv := func(project bool) []string {
		return []string{"mcp", "remove", "-s", claudeMCPScope(project), mcpServerName}
	}
	runClaude := func(args []string) error {
		bin, ok := vendorCLIPath("claude")
		if !ok {
			return fmt.Errorf("claude CLI not found on PATH")
		}
		if out, err := exec.Command(bin, args...).CombinedOutput(); err != nil {
			return fmt.Errorf("claude %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	return mcpWriter{
		check: func(project bool) (bool, bool) {
			// Read the config the CLI maintains; never `claude mcp list`
			// (it health-checks every server over the network).
			path := homeJoin(".claude.json")
			if project {
				path = ".mcp.json"
			}
			return checkJSONServers(path, "mcpServers", "")
		},
		entry: func(project bool) string {
			return "claude " + strings.Join(addArgv(project), " ") + "\n"
		},
		install: func(project bool) (string, error) {
			if err := runClaude(addArgv(project)); err != nil {
				return "", err
			}
			scope := "the user scope, every directory"
			if project {
				scope = "the project scope"
			}
			return fmt.Sprintf("claude: registered MCP server %q via claude mcp add (%s)", mcpServerName, scope), nil
		},
		uninstall: func(project bool) (string, error) {
			if err := runClaude(removeArgv(project)); err != nil {
				return "", err
			}
			return fmt.Sprintf("claude: removed MCP server %q via claude mcp remove", mcpServerName), nil
		},
	}
}

// codexMCPServerEntry is the exact TOML codex itself writes for
// `codex mcp add bashy -- <bashy> mcp serve` (verified against a scratch
// CODEX_HOME): appended verbatim so the file stays in a shape codex reads.
func codexMCPServerEntry() string {
	q, _ := json.Marshal(mcpServerCommand())
	return "[mcp_servers.bashy]\ncommand = " + string(q) + "\n" + codexMCPArgsLine("") + "\n"
}

// codexMCPEntry appends the projected BASHY_PREFS as an inline env table in
// the same section (so uninstall's section scan removes it too); with no
// prefs it is byte-identical to codexMCPServerEntry.
func codexMCPEntry() string {
	prefs, _ := installAgentPrefsProjection()
	if prefs == "" {
		return codexMCPServerEntry()
	}
	q, _ := json.Marshal(prefs)
	return codexMCPServerEntry() + "env = { " + fleet.EnvBashyPrefs + " = " + string(q) + " }\n"
}

func codexMCPConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex", "config.toml")
}

func codexMCPConfigPathForScope(project bool) string {
	if project {
		return filepath.Join(".codex", "config.toml")
	}
	return codexMCPConfigPath()
}

// hasTOMLSection reports whether data contains a section header line exactly
// equal to [section] (commented headers do not count). No TOML parser: the
// file may hold arbitrary other tables that must pass through untouched.
func hasTOMLSection(data []byte, section string) bool {
	header := "[" + section + "]"
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.TrimSpace(line) == header {
			return true
		}
	}
	return false
}

// writeFileAtomic writes path via temp + rename so an interrupted run never
// truncates the agent's config file (same pattern as mergeJSONFile).
func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".install-agent-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}

// parseCodexMCPServers reads codex's TOML exactly: each [mcp_servers.<name>]
// section's command/args/url keys. Other tables and comments are ignored.
func parseCodexMCPServers(data []byte) map[string]map[string]string {
	out := map[string]map[string]string{}
	var cur map[string]string
	for _, line := range strings.Split(string(data), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[mcp_servers.") && strings.HasSuffix(t, "]") {
			name := strings.TrimSuffix(strings.TrimPrefix(t, "[mcp_servers."), "]")
			cur = map[string]string{}
			out[name] = cur
			continue
		}
		if strings.HasPrefix(t, "[") {
			cur = nil
			continue
		}
		if cur == nil {
			continue
		}
		k, v, ok := strings.Cut(t, "=")
		if !ok {
			continue
		}
		cur[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return out
}

func unquoteTOMLString(v string) string {
	var s string
	if err := json.Unmarshal([]byte(v), &s); err == nil {
		return s
	}
	return strings.Trim(v, `"'`)
}

func tomlMCPCheck(path string) (bool, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return false, false
	}
	local, remote := false, false
	for name, kv := range parseCodexMCPServers(data) {
		entry := map[string]any{}
		if u := kv["url"]; u != "" {
			entry["url"] = unquoteTOMLString(u)
		}
		if isBashyGatewayEntry(name, entry) {
			remote = true
		}
		if name != mcpServerName || kv["enabled"] == "false" {
			continue
		}
		cmd := unquoteTOMLString(kv["command"])
		var args []string
		if json.Unmarshal([]byte(kv["args"]), &args) != nil {
			args = nil
			inner := strings.TrimSuffix(strings.TrimPrefix(kv["args"], "["), "]")
			for _, a := range strings.Split(inner, ",") {
				if s := unquoteTOMLString(strings.TrimSpace(a)); s != "" {
					args = append(args, s)
				}
			}
		} else {
			args = mcpServeArgsWithoutApproval(args)
		}
		if cmd != "" && isBashyServeCommand(cmd, args) {
			local = true
		}
	}
	return local, remote
}

func codexMCPWriter() mcpWriter {
	w := tomlMCPWriter("codex", codexMCPConfigPathForScope, "", true)
	baseEntry := w.entry
	w.entry = func(project bool) string {
		if project {
			return "# write to .codex/config.toml (Codex reads it only in a trusted folder):\n" + baseEntry(project)
		}
		return baseEntry(project)
	}
	baseInstall := w.install
	w.install = func(project bool) (string, error) {
		msg, err := baseInstall(project)
		if err == nil && project {
			msg += " (Codex reads .codex/config.toml only in a trusted folder)"
		}
		return msg, err
	}
	w.approvalUser = func(user string, allowUpgrade bool) (mcpWriter, func() error) {
		review := tomlMCPWriter("codex", codexMCPConfigPathForScope, user, allowUpgrade)
		return review, func() error {
			return preflightCodexMCPReview(review.entry(false), user, allowUpgrade)
		}
	}
	return w
}

func tomlMCPWriter(name string, pathFn func(bool) string, reviewUser string, allowUpgrade bool) mcpWriter {
	entry := func() string {
		return strings.Replace(codexMCPEntry(), codexMCPArgsLine(""), codexMCPArgsLine(reviewUser), 1)
	}
	return mcpWriter{
		check: func(project bool) (bool, bool) { return tomlMCPCheck(pathFn(project)) },
		entry: func(_ bool) string { return entry() },
		install: func(project bool) (string, error) {
			path := pathFn(project)
			data, err := os.ReadFile(path)
			if err != nil && !os.IsNotExist(err) {
				return "", err
			}
			var out string
			report := "wrote [mcp_servers.bashy] to"
			switch {
			case reviewUser != "":
				out, err = codexMCPReviewConfig(data, entry(), reviewUser, allowUpgrade)
				if err != nil {
					return "", err
				}
				if out == string(data) {
					return fmt.Sprintf("%s: app approval review already configured in %s", name, path), nil
				}
				report = "configured trusted app approval review in"
			case hasTOMLSection(data, "mcp_servers.bashy"):
				return fmt.Sprintf("%s: [mcp_servers.bashy] already present in %s", name, path), nil
			case strings.TrimSpace(string(data)) == "":
				out = entry()
			default:
				out = strings.TrimRight(string(data), "\n") + "\n\n" + entry()
			}
			if err := writeFileAtomic(path, []byte(out)); err != nil {
				return "", err
			}
			return fmt.Sprintf("%s: %s %s", name, report, path), nil
		},
		uninstall: func(project bool) (string, error) {
			path := pathFn(project)
			data, err := os.ReadFile(path)
			if err != nil {
				if os.IsNotExist(err) {
					return fmt.Sprintf("%s: no [mcp_servers.bashy] entry in %s (nothing to remove)", name, path), nil
				}
				return "", err
			}
			if !hasTOMLSection(data, "mcp_servers.bashy") {
				return fmt.Sprintf("%s: no [mcp_servers.bashy] entry in %s (nothing to remove)", name, path), nil
			}
			lines := strings.Split(string(data), "\n")
			header := -1
			for i, line := range lines {
				if strings.TrimSpace(line) == "[mcp_servers.bashy]" {
					header = i
					break
				}
			}
			start := header
			if start > 0 && strings.TrimSpace(lines[start-1]) == "" {
				start--
			}
			end := len(lines)
			for i := header + 1; i < len(lines); i++ {
				if t := strings.TrimSpace(lines[i]); strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
					end = i
					break
				}
			}
			rest := append(append([]string{}, lines[:start]...), lines[end:]...)
			out := strings.Join(rest, "\n")
			if out != "" && !strings.HasSuffix(out, "\n") {
				out += "\n"
			}
			for strings.Contains(out, "\n\n\n") {
				out = strings.ReplaceAll(out, "\n\n\n", "\n\n")
			}
			if err := writeFileAtomic(path, []byte(out)); err != nil {
				return "", err
			}
			return fmt.Sprintf("%s: removed [mcp_servers.bashy] from %s", name, path), nil
		},
	}
}

// opencodeMCPEntry renders the JSON fragment install merges under the "mcp"
// key (shape verified against the opencode config schema's McpLocalConfig:
// type/command required, command an argv array).
func opencodeMCPServer() map[string]any {
	srv := map[string]any{"type": "local", "command": append([]string{mcpServerCommand()}, mcpServeArgs()...)}
	if prefs, _ := installAgentPrefsProjection(); prefs != "" {
		srv["environment"] = map[string]string{fleet.EnvBashyPrefs: prefs}
	}
	return srv
}

func opencodeMCPEntry() string {
	out, _ := json.MarshalIndent(map[string]any{
		"mcp": map[string]any{"bashy": opencodeMCPServer()},
	}, "", "  ")
	return string(out) + "\n"
}

func opencodeMCPWriter() mcpWriter {
	return mcpWriter{
		check: func(project bool) (bool, bool) {
			return checkJSONServers(opencodeConfigPath(project), "mcp", "command")
		},
		entry: func(_ bool) string { return opencodeMCPEntry() },
		install: func(project bool) (string, error) {
			path := opencodeConfigPath(project)
			err := mergeJSONFile(path, func(m map[string]any) {
				servers, _ := m["mcp"].(map[string]any)
				if servers == nil {
					servers = map[string]any{}
				}
				servers["bashy"] = opencodeMCPServer()
				m["mcp"] = servers
			})
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("opencode: wrote mcp.bashy to %s", path), nil
		},
		uninstall: func(project bool) (string, error) {
			path := opencodeConfigPath(project)
			err := mergeJSONFile(path, func(m map[string]any) {
				if servers, ok := m["mcp"].(map[string]any); ok {
					delete(servers, "bashy")
					if len(servers) == 0 {
						delete(m, "mcp")
					}
				}
			})
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("opencode: removed mcp.bashy from %s", path), nil
		},
	}
}

// --- agy / muse: JSON mcpServers writers -----------------------------------
//
// Both agents read a JSON settings file with a top-level "mcpServers" map
// (the fleet catalog's integration.mcp records: agy
// ~/.gemini/config/mcp_config.json; muse muse/settings.json under the
// config home). One writer serves both; the per-agent difference is data —
// the path and the extra entry fields the vendor's schema declares. The
// server entry itself is the standard stdio form every writer registers:
// the running bashy by absolute path, `mcp serve`.

// agyMCPConfigPath is Antigravity's MCP config: user-level at
// ~/.gemini/config/mcp_config.json, or per workspace at
// <workspace>/.agents/mcp_config.json (vendor MCP documentation).
func agyMCPConfigPath(project bool) string {
	if project {
		return filepath.Join(".agents", "mcp_config.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gemini", "config", "mcp_config.json")
}

func museMCPConfigPath(_ bool) string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "muse", "settings.json")
}

// stdioMCPServerEntry is the MCP stdio server entry for the local server:
// command plus args, with the installing session's projected BASHY_PREFS in
// "env" when the vendor's entry schema carries an env map (agy does; the
// muse entry is limited to the fields its catalog record declares).
func stdioMCPServerEntry(withEnv bool, extra map[string]any) map[string]any {
	srv := map[string]any{"command": mcpServerCommand(), "args": mcpServeArgs()}
	if withEnv {
		if prefs, _ := installAgentPrefsProjection(); prefs != "" {
			srv["env"] = map[string]string{fleet.EnvBashyPrefs: prefs}
		}
	}
	for k, v := range extra {
		srv[k] = v
	}
	return srv
}

// mergeMCPSettings merges into a JSON settings file like mergeJSONFile,
// except that an empty (or whitespace-only) file counts as an empty object:
// agents create these files as placeholders before any server is added.
func mergeMCPSettings(path string, mutate func(map[string]any)) error {
	if data, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(data)) == "" {
		m := map[string]any{}
		mutate(m)
		out, err := json.MarshalIndent(m, "", "  ")
		if err != nil {
			return err
		}
		return writeFileAtomic(path, append(out, '\n'))
	}
	return mergeJSONFile(path, mutate)
}

// jsonMCPWriter registers the server in a JSON settings file's server map.
// root, when set, ensures top-level keys the vendor's schema requires sit
// beside the server map (set only when absent; never overwritten).
func jsonMCPWriter(name string, pathFn func(bool) string, serverFn func() map[string]any, root map[string]any) mcpWriter {
	doc := func() map[string]any {
		out := map[string]any{"mcpServers": map[string]any{mcpServerName: serverFn()}}
		for k, v := range root {
			out[k] = v
		}
		return out
	}
	return mcpWriter{
		check: func(project bool) (bool, bool) {
			return checkJSONServers(pathFn(project), "mcpServers", "")
		},
		entry: func(project bool) string {
			b, _ := json.MarshalIndent(doc(), "", "  ")
			return fmt.Sprintf("# merge into %s under \"mcpServers\" (existing keys preserved):\n%s\n", pathFn(project), b)
		},
		install: func(project bool) (string, error) {
			path := pathFn(project)
			err := mergeMCPSettings(path, func(m map[string]any) {
				for k, v := range root {
					if _, ok := m[k]; !ok {
						m[k] = v
					}
				}
				servers, _ := m["mcpServers"].(map[string]any)
				if servers == nil {
					servers = map[string]any{}
				}
				server := serverFn()
				if existing, ok := servers[mcpServerName].(map[string]any); ok {
					args := stringsFromAny(existing["args"])
					if len(mcpServeArgsWithoutApproval(args)) != len(args) && existing["command"] == server["command"] && localFromStdioEntry(existing) {
						// Keep an explicit local approval opt-in on routine reinstall,
						// moving a pre-lean entry to the lean profile.
						server["args"] = append(mcpServeArgs(), "--app-approval-user", args[len(args)-1])
					}
				}
				servers[mcpServerName] = server
				m["mcpServers"] = servers
			})
			if err != nil {
				return "", err
			}
			scope := ""
			if project && pathFn(true) == pathFn(false) {
				scope = " (user-level: no project-level MCP config is recorded for " + name + ")"
			}
			return fmt.Sprintf("%s: wrote mcpServers.%s to %s%s", name, mcpServerName, path, scope), nil
		},
		uninstall: func(project bool) (string, error) {
			path := pathFn(project)
			err := mergeMCPSettings(path, func(m map[string]any) {
				if servers, ok := m["mcpServers"].(map[string]any); ok {
					delete(servers, mcpServerName)
					if len(servers) == 0 {
						delete(m, "mcpServers")
					}
				}
			})
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("%s: removed mcpServers.%s from %s", name, mcpServerName, path), nil
		},
	}
}

func agyMCPWriter() mcpWriter {
	return jsonMCPWriterWithApproval("agy", agyMCPConfigPath, func() map[string]any {
		return stdioMCPServerEntry(true, nil)
	}, nil)
}

func museMCPWriter() mcpWriter {
	// The fleet catalog declares muse's entry fields (type/mode) and the
	// settings root key (schema_version); nothing else is added.
	return jsonMCPWriterWithApproval("muse", museMCPConfigPath, func() map[string]any {
		return stdioMCPServerEntry(false, map[string]any{"type": "stdio", "mode": "optional"})
	}, map[string]any{"schema_version": 1})
}

// --- turn-boundary inbox hooks (Sprint 321 / Sprint 809) ---------------------

// inboxHookEvents are the turn-boundary events harnesses on the
// additional-context contract fire once per session and once per user turn.
var inboxHookEvents = []string{"SessionStart", "UserPromptSubmit"}

// agyInboxHookEvents are the lifecycle events Antigravity's hooks.json fires
// once at session startup and before each model invocation.
var agyInboxHookEvents = []string{"SessionStart", "PreInvocation"}

const agyInboxHookName = "bashy-inbox"

func quoteHookShellArg(s string) string {
	if strings.ContainsAny(s, " \t\"'") {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return s
}

// inboxHookCommand is the exact command a harness hook runs on the default
// additional-context contract. as is the baked registered identity ("" leaves
// attribution ambient, in which case the hook stays silent unless the session
// resolves one itself).
func inboxHookCommand(shell, event, as string) string {
	return inboxHookCommandWithFormat(shell, "", event, as)
}

func inboxHookCommandWithFormat(shell, format, event, as string) string {
	cmd := quoteHookShellArg(shell) + " inbox-hook"
	if format != "" {
		cmd += " --format " + format
	}
	cmd += " --for " + event
	if as != "" {
		cmd += " --as " + quoteHookShellArg(as)
	}
	return cmd
}

// hookWriter installs one agent's turn-boundary inbox hooks through the same
// merge-config mechanism as the shell/MCP writers: read the agent's config,
// add only our entries, write back everything else untouched.
type hookWriter struct {
	// entry renders exactly what install would write, without touching disk.
	entry func(shell, as string, project bool) string
	// install merges the hook entries into the agent's config.
	install func(shell, as string, project bool) (string, error)
	// uninstall removes previously installed hook entries.
	uninstall func(shell, as string, project bool) (string, error)
	// check verifies the entries are present (static; no harness launch).
	check func(shell, as string, project bool) error
}

func hookWriters() map[string]hookWriter {
	return map[string]hookWriter{
		"claude":      claudeHookWriter(),
		"codex":       codexHookWriter(),
		"agy":         agyHookWriter("agy"),
		"antigravity": agyHookWriter("antigravity"),
		"muse":        museHookWriter(),
		"copilot":     vendorInboxHookWriter("copilot"),
		"grok":        vendorInboxHookWriter("grok"),
	}
}

func supportedHookAgentsList() string {
	var names []string
	for _, name := range installAgentOrder {
		if agentAllSpecs[name].supports(partHooks) {
			names = append(names, name)
		}
	}
	return strings.Join(names, " ")
}

func dispatchInstallAgentHooks(name, shell, as string, project, dryRun, uninstall, check bool) int {
	if dryRun && uninstall {
		fmt.Fprint(os.Stderr, "install-agent: --dry-run cannot be combined with --uninstall\n")
		return 2
	}
	if check && (dryRun || uninstall) {
		fmt.Fprint(os.Stderr, "install-agent: --check cannot be combined with --dry-run or --uninstall\n")
		return 2
	}
	w, ok := hookWriters()[name]
	if !ok {
		if spec, hasSpec := agentAllSpecs[name]; hasSpec && spec.HookFallback != "" {
			if check {
				fmt.Printf("install-agent: %s hooks: %s\n", name, formatPartCheckStatus(spec, partHooks, partStatusNotSupported))
				return 1
			}
			fmt.Fprintf(os.Stderr, "install-agent: %s has no turn-boundary command hook (supported: %s) — fallback: %s (limit: %s); fix: run `bashy install-agent %s --all` so waiting mail is hinted on shell commands and read at the session's next `bashy inbox`\n",
				name, supportedHookAgentsList(), spec.HookFallback, spec.HookLimit, name)
			return 1
		}
		fmt.Fprintf(os.Stderr, "install-agent: no inbox-hook writer for %q (supported: %s); fix: run `bashy install-agent %s --all` to wire its supported parts\n", name, supportedHookAgentsList(), name)
		return 1
	}
	switch {
	case dryRun:
		fmt.Print(w.entry(shell, as, project))
		return 0
	case check:
		detail := ""
		if spec, hasSpec := agentAllSpecs[name]; hasSpec && spec.HookKind != "" {
			detail = " — " + spec.HookKind
		}
		if err := w.check(shell, as, project); err != nil {
			fmt.Fprintf(os.Stderr, "install-agent: %s hooks: CHECK FAILED%s: %v\n", name, detail, err)
			return 1
		}
		fmt.Printf("install-agent: %s hooks: OK%s\n", name, detail)
		return 0
	case uninstall:
		msg, err := w.uninstall(shell, as, project)
		if err != nil {
			fmt.Fprintf(os.Stderr, "install-agent: %s hooks: %v\n", name, err)
			return 1
		}
		fmt.Println(msg)
		return 0
	default:
		msg, err := w.install(shell, as, project)
		if err != nil {
			fmt.Fprintf(os.Stderr, "install-agent: %s hooks: %v\n", name, err)
			return 1
		}
		fmt.Println(msg)
		return 0
	}
}

// claudeInboxHookEntry is one settings.json hook-group element for event: the
// documented shape (hooks-guide: {"hooks": {"SessionStart": [{"hooks":
// [{"type": "command", "command": ...}]}]}}). No matcher: SessionStart must
// fire for startup/resume/clear/compact, and UserPromptSubmit ignores
// matchers. timeout 30 is the harness ceiling, not a budget: the hook reads
// local stores only and answers in about a second on a busy host, so a
// timeout means something else is wrong. (It used to run the cross-host
// delivery pass, capped at 20s; Sprint 321 keeps the hook local-only.)
func claudeInboxHookEntry(command string) map[string]any {
	return map[string]any{
		"hooks": []any{
			map[string]any{"type": "command", "command": command, "timeout": 30},
		},
	}
}

// claudeHookHasCommand reports whether the settings map already carries an
// inbox-hook command for event. as=="" matches any identity the command was
// baked with, so --check works without repeating --as.
func claudeHookHasCommand(m map[string]any, event string) bool {
	hooks, _ := m["hooks"].(map[string]any)
	arr, _ := hooks[event].([]any)
	want := "inbox-hook --for " + event
	for _, el := range arr {
		elm, _ := el.(map[string]any)
		sub, _ := elm["hooks"].([]any)
		for _, h := range sub {
			hm, _ := h.(map[string]any)
			if hm["type"] != "command" {
				continue
			}
			if cmd, _ := hm["command"].(string); strings.Contains(cmd, want) {
				return true
			}
		}
	}
	return false
}

// mergeClaudeInboxHooks ensures both turn-boundary hook groups exist, adding
// only missing entries. Idempotent: a second run changes nothing.
func mergeClaudeInboxHooks(m map[string]any, shell, as string) (changed bool) {
	hooks, _ := m["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
		m["hooks"] = hooks
		changed = true
	}
	for _, event := range inboxHookEvents {
		if claudeHookHasCommand(m, event) {
			continue
		}
		arr, _ := hooks[event].([]any)
		hooks[event] = append(arr, claudeInboxHookEntry(inboxHookCommand(shell, event, as)))
		changed = true
	}
	return changed
}

// stripClaudeInboxHooks removes every hook-group element that carries an
// inbox-hook command, pruning emptied events and the hooks key itself so
// uninstall leaves no residue. Unrelated hooks pass through untouched.
func stripClaudeInboxHooks(m map[string]any) (changed bool) {
	hooks, _ := m["hooks"].(map[string]any)
	if hooks == nil {
		return false
	}
	for _, event := range inboxHookEvents {
		arr, _ := hooks[event].([]any)
		if arr == nil {
			continue
		}
		kept := make([]any, 0, len(arr))
		for _, el := range arr {
			if claudeHookElementIsInbox(el) {
				changed = true
				continue
			}
			kept = append(kept, el)
		}
		if len(kept) == 0 {
			delete(hooks, event)
		} else if len(kept) != len(arr) {
			hooks[event] = kept
		}
	}
	if len(hooks) == 0 {
		delete(m, "hooks")
	}
	return changed
}

func claudeHookElementIsInbox(el any) bool {
	elm, _ := el.(map[string]any)
	sub, _ := elm["hooks"].([]any)
	for _, h := range sub {
		hm, _ := h.(map[string]any)
		if hm["type"] == "command" {
			if cmd, _ := hm["command"].(string); strings.Contains(cmd, "inbox-hook") {
				return true
			}
		}
	}
	return false
}

// settingsHooksWriter installs JSON {"hooks": {"SessionStart": [...],
// "UserPromptSubmit": [...]}} entries for harnesses that share the
// hookSpecificOutput.additionalContext settings-hook schema (claude and muse).
func settingsHooksWriter(name string, pathFn func(bool) string, rootFn func(bool) map[string]any, noteFn func(bool) string) hookWriter {
	return hookWriter{
		entry: func(shell, as string, project bool) string {
			m := map[string]any{}
			mergeClaudeInboxHooks(m, shell, as)
			doc := map[string]any{"hooks": m["hooks"]}
			if rootFn != nil {
				for k, v := range rootFn(project) {
					doc[k] = v
				}
			}
			b, _ := json.MarshalIndent(doc, "", "  ")
			scope := pathFn(project)
			return fmt.Sprintf("# merge into %s under \"hooks\" (existing keys preserved):\n%s\n", scope, b)
		},
		install: func(shell, as string, project bool) (string, error) {
			path := pathFn(project)
			changed := false
			err := mergeMCPSettings(path, func(m map[string]any) {
				if rootFn != nil {
					for k, v := range rootFn(project) {
						if _, ok := m[k]; !ok {
							m[k] = v
						}
					}
				}
				changed = mergeClaudeInboxHooks(m, shell, as)
			})
			if err != nil {
				return "", err
			}
			if !changed {
				return fmt.Sprintf("%s: inbox hooks already present in %s", name, path), nil
			}
			note := ""
			if noteFn != nil {
				note = noteFn(project)
			}
			return fmt.Sprintf("%s: wrote SessionStart + UserPromptSubmit inbox hooks to %s%s", name, path, note), nil
		},
		uninstall: func(_ string, _ string, project bool) (string, error) {
			path := pathFn(project)
			if _, err := os.Stat(path); os.IsNotExist(err) {
				return fmt.Sprintf("%s: no inbox hooks in %s", name, path), nil
			}
			changed := false
			err := mergeMCPSettings(path, func(m map[string]any) {
				changed = stripClaudeInboxHooks(m)
			})
			if err != nil {
				return "", err
			}
			if !changed {
				return fmt.Sprintf("%s: no inbox hooks in %s", name, path), nil
			}
			return fmt.Sprintf("%s: removed inbox hooks from %s", name, path), nil
		},
		check: func(_ string, _ string, project bool) error {
			path := pathFn(project)
			m, err := readJSONFile(path)
			if err != nil {
				return fmt.Errorf("%s: %w (fix: run `bashy install-agent %s --hooks [--as NAME]`)", path, err, name)
			}
			for _, event := range inboxHookEvents {
				if !claudeHookHasCommand(m, event) {
					return fmt.Errorf("%s has no inbox-hook for %s (fix: run `bashy install-agent %s --hooks [--as NAME]`)", path, event, name)
				}
			}
			return nil
		},
	}
}

func claudeHookWriter() hookWriter {
	return settingsHooksWriter("claude", claudeSettingsPath, nil, func(bool) string {
		return " (restart claude to pick them up)"
	})
}

// museHooksConfigPath is Muse's hooks file: user-level in muse/settings.json
// under the config home (verified with muse 1.4.3 exec --provider echo), or
// project-level in .muse/hooks.json (loaded when the workspace is trusted;
// .muse/settings.json is not loaded by Muse).
func museHooksConfigPath(project bool) string {
	if project {
		return filepath.Join(".muse", "hooks.json")
	}
	return museMCPConfigPath(false)
}

func museHookWriter() hookWriter {
	return settingsHooksWriter("muse", museHooksConfigPath, func(project bool) map[string]any {
		if project {
			return nil
		}
		return map[string]any{"schema_version": 1}
	}, func(project bool) string {
		if project {
			return " (trust the workspace in muse to load .muse/hooks.json)"
		}
		return " (restart muse to pick them up)"
	})
}

// agyHooksConfigPath is Antigravity's lifecycle hooks file: user-level at
// ~/.gemini/config/hooks.json, or per workspace at .agents/hooks.json
// (documented in Antigravity's built-in agy-customizations/docs/hooks.md).
func agyHooksConfigPath(project bool) string {
	if project {
		return filepath.Join(".agents", "hooks.json")
	}
	return homeJoin(".gemini", "config", "hooks.json")
}

func agyInboxHookSpec(shell, as string) map[string]any {
	spec := map[string]any{}
	for _, event := range agyInboxHookEvents {
		spec[event] = []any{
			map[string]any{
				"type":    "command",
				"command": inboxHookCommandWithFormat(shell, inboxHookFormatInjectSteps, event, as),
				"timeout": 30,
			},
		}
	}
	return spec
}

func agyHookHasCommand(m map[string]any, event string) bool {
	wantFormat := "--format " + inboxHookFormatInjectSteps
	wantEvent := "--for " + event
	for _, raw := range m {
		spec, _ := raw.(map[string]any)
		if spec == nil {
			continue
		}
		if enabled, ok := spec["enabled"].(bool); ok && !enabled {
			continue
		}
		arr, _ := spec[event].([]any)
		for _, h := range arr {
			hm, _ := h.(map[string]any)
			if hm == nil {
				continue
			}
			if typ, ok := hm["type"].(string); ok && typ != "" && typ != "command" {
				continue
			}
			cmd, _ := hm["command"].(string)
			if strings.Contains(cmd, "inbox-hook") && strings.Contains(cmd, wantFormat) && strings.Contains(cmd, wantEvent) {
				return true
			}
		}
	}
	return false
}

func mergeAgyInboxHooks(m map[string]any, shell, as string) (changed bool) {
	desired := agyInboxHookSpec(shell, as)
	if cur, ok := m[agyInboxHookName]; ok {
		a, err1 := json.Marshal(cur)
		b, err2 := json.Marshal(desired)
		if err1 == nil && err2 == nil && bytes.Equal(a, b) {
			return false
		}
	}
	m[agyInboxHookName] = desired
	return true
}

func stripAgyInboxHooks(m map[string]any) (changed bool) {
	if _, ok := m[agyInboxHookName]; ok {
		delete(m, agyInboxHookName)
		return true
	}
	return false
}

func agyHookWriter(name string) hookWriter {
	return hookWriter{
		entry: func(shell, as string, project bool) string {
			m := map[string]any{}
			mergeAgyInboxHooks(m, shell, as)
			b, _ := json.MarshalIndent(m, "", "  ")
			return fmt.Sprintf("# merge into %s (existing named hooks preserved):\n%s\n", agyHooksConfigPath(project), b)
		},
		install: func(shell, as string, project bool) (string, error) {
			path := agyHooksConfigPath(project)
			changed := false
			err := mergeMCPSettings(path, func(m map[string]any) {
				changed = mergeAgyInboxHooks(m, shell, as)
			})
			if err != nil {
				return "", err
			}
			if !changed {
				return fmt.Sprintf("%s: inbox hooks already present in %s", name, path), nil
			}
			return fmt.Sprintf("%s: wrote SessionStart + PreInvocation inbox hooks to %s", name, path), nil
		},
		uninstall: func(_ string, _ string, project bool) (string, error) {
			path := agyHooksConfigPath(project)
			if _, err := os.Stat(path); os.IsNotExist(err) {
				return fmt.Sprintf("%s: no inbox hooks in %s", name, path), nil
			}
			changed := false
			err := mergeMCPSettings(path, func(m map[string]any) {
				changed = stripAgyInboxHooks(m)
			})
			if err != nil {
				return "", err
			}
			if !changed {
				return fmt.Sprintf("%s: no inbox hooks in %s", name, path), nil
			}
			return fmt.Sprintf("%s: removed inbox hooks from %s", name, path), nil
		},
		check: func(_ string, _ string, project bool) error {
			path := agyHooksConfigPath(project)
			m, err := readJSONFile(path)
			if err != nil {
				return fmt.Errorf("%s: %w (fix: run `bashy install-agent %s --hooks [--as NAME]`)", path, err, name)
			}
			for _, event := range agyInboxHookEvents {
				if !agyHookHasCommand(m, event) {
					return fmt.Errorf("%s has no enabled inbox-hook (--format %s) for %s (fix: run `bashy install-agent %s --hooks [--as NAME]`)", path, inboxHookFormatInjectSteps, event, name)
				}
			}
			return nil
		},
	}
}

// Codex reads turn hooks from inline [hooks] tables in config.toml (official
// hooks reference: [[hooks.SessionStart]] + [[hooks.SessionStart.hooks]] with
// type/command; UserPromptSubmit ignores matchers). Hooks are stable-enabled
// in Codex 0.157.1 (features list: hooks = stable true), so no [features]
// edit is needed. New hooks require one trust review (/hooks) before they
// first run — the installer says so; it cannot approve them itself.
const (
	codexHookBeginMark = "# BEGIN managed by `bashy install-agent codex --hooks` (inbox unread hints; remove with --hooks --uninstall)"
	codexHookEndMark   = "# END managed by `bashy install-agent codex --hooks`"
)

func codexInboxHookBlock(shell, as string) string {
	lines := []string{
		codexHookBeginMark,
		"[[hooks.SessionStart]]",
		"",
		"[[hooks.SessionStart.hooks]]",
		"type = \"command\"",
		fmt.Sprintf("command = %q", inboxHookCommand(shell, "SessionStart", as)),
		"timeout = 30",
		"",
		"[[hooks.UserPromptSubmit]]",
		"",
		"[[hooks.UserPromptSubmit.hooks]]",
		"type = \"command\"",
		fmt.Sprintf("command = %q", inboxHookCommand(shell, "UserPromptSubmit", as)),
		"timeout = 30",
		codexHookEndMark,
		" ",
	}
	return strings.Join(lines, "\n")
}

// replaceCodexHookBlock swaps any previously managed block for the new one so
// a changed shell path or --as identity updates in place; appends when absent.
func replaceCodexHookBlock(data, block string) string {
	trimmed := strings.TrimRight(block, " \n") + "\n"
	if begin, end := strings.Index(data, codexHookBeginMark), strings.Index(data, codexHookEndMark); begin >= 0 && end > begin {
		after := data[end+len(codexHookEndMark):]
		after = strings.TrimLeft(after, "\n")
		head := strings.TrimRight(data[:begin], "\n")
		if head == "" {
			return trimmed + after
		}
		if after == "" {
			return head + "\n\n" + trimmed
		}
		return head + "\n\n" + trimmed + "\n" + after
	}
	if strings.TrimSpace(data) == "" {
		return trimmed
	}
	return strings.TrimRight(data, "\n") + "\n\n" + trimmed
}

// removeCodexHookBlock deletes the managed block, collapsing the blank lines
// around it so uninstall restores the file's prior shape.
func removeCodexHookBlock(data string) (string, bool) {
	begin, end := strings.Index(data, codexHookBeginMark), strings.Index(data, codexHookEndMark)
	if begin < 0 || end < begin {
		return data, false
	}
	after := data[end+len(codexHookEndMark):]
	after = strings.TrimLeft(after, "\n")
	head := strings.TrimRight(data[:begin], "\n")
	switch {
	case head == "":
		return after, true
	case after == "":
		return head + "\n", true
	default:
		return head + "\n\n" + after, true
	}
}

func codexHookWriter() hookWriter {
	return hookWriter{
		entry: func(shell, as string, _ bool) string { return codexInboxHookBlock(shell, as) },
		install: func(shell, as string, _ bool) (string, error) {
			path := codexMCPConfigPath()
			data, err := os.ReadFile(path)
			if err != nil && !os.IsNotExist(err) {
				return "", err
			}
			before := string(data)
			after := replaceCodexHookBlock(before, codexInboxHookBlock(shell, as))
			if after == before && strings.Contains(before, codexHookBeginMark) {
				return fmt.Sprintf("codex: inbox hooks already present in %s", path), nil
			}
			if err := writeFileAtomic(path, []byte(after)); err != nil {
				return "", err
			}
			return fmt.Sprintf("codex: wrote SessionStart + UserPromptSubmit inbox hooks to %s (approve them once under /hooks before they first run)", path), nil
		},
		uninstall: func(_ string, _ string, _ bool) (string, error) {
			path := codexMCPConfigPath()
			data, err := os.ReadFile(path)
			if err != nil {
				if os.IsNotExist(err) {
					return fmt.Sprintf("codex: no %s to clean", path), nil
				}
				return "", err
			}
			after, ok := removeCodexHookBlock(string(data))
			if !ok {
				return fmt.Sprintf("codex: no inbox hooks in %s", path), nil
			}
			if err := writeFileAtomic(path, []byte(after)); err != nil {
				return "", err
			}
			return fmt.Sprintf("codex: removed inbox hooks from %s", path), nil
		},
		check: func(_ string, _ string, _ bool) error {
			path := codexMCPConfigPath()
			data, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			for _, event := range inboxHookEvents {
				if !strings.Contains(string(data), "inbox-hook --for "+event) {
					return fmt.Errorf("%s has no inbox-hook for %s (run `bashy install-agent codex --hooks [--as NAME]`)", path, event)
				}
			}
			return nil
		},
	}
}

// --- --all: one-step wiring (shell + local MCP + inbox hook + skill) -------

type installAgentPart string

const (
	partShell        installAgentPart = "shell"
	partMCP          installAgentPart = "mcp"
	partHooks        installAgentPart = "hooks"
	partSkill        installAgentPart = "skill"
	partInstructions installAgentPart = "instructions"
	partLaunch       installAgentPart = "launch"
)

var allInstallParts = []installAgentPart{partShell, partMCP, partHooks, partSkill, partInstructions, partLaunch}

// installAgentGOOS is the host platform, injectable for install-agent tests.
var installAgentGOOS = runtime.GOOS

// agentAllSpecs is the data table of which parts each agent supports and how
// a message reaches a running session (either a real hook point via HookKind,
// paired with partHooks and a hookWriters entry, or a stated fallback and its
// limit via HookFallback + HookLimit). No branch on an agent name elsewhere
// selects parts or fallback prose; install/check/uninstall dispatch through
// the existing shell/MCP/hook writers by part.
type agentAllSpec struct {
	Parts        []installAgentPart
	SkillTool    string // fleet tool name for the skill export ("" = same as agent)
	SkillRoot    func(project bool) string
	Instructions func(project bool) string
	// AllByDefault selects the full wiring for tools without a shell setting.
	AllByDefault bool
	// Detect checks for an installed managed executable without provisioning it.
	Detect func() bool
	// ShellLogin marks agents whose shell part changes the login shell.
	ShellLogin bool
	// ShellUnsupportedOS lists systems where the shell part does not apply.
	ShellUnsupportedOS []string
	// HookKind names the native turn/invocation hook point when partHooks is supported.
	HookKind string
	// HookFallback and HookLimit state how mail reaches a running session and
	// what its limit is when the tool has no usable turn command hook.
	HookFallback string
	HookLimit    string
}

func homeJoin(parts ...string) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(append([]string{home}, parts...)...)
}

func agySkillRoot(project bool) string {
	if project {
		return filepath.Join(".agents", "skills")
	}
	return homeJoin(".gemini", "config", "skills")
}

var agentAllSpecs = map[string]agentAllSpec{
	"copilot": {
		Parts: []installAgentPart{partMCP, partHooks, partSkill}, AllByDefault: true,
		HookKind:  "sessionStart + userPromptSubmitted command hooks (hooks/bashy-inbox.json)",
		SkillRoot: func(project bool) string { return filepath.Join(copilotDir(project), "skills") },
		Detect:    func() bool { return vendorCLIInstalled("copilot") },
	},
	"grok": {
		Parts: []installAgentPart{partMCP, partHooks, partSkill}, AllByDefault: true,
		HookKind:  "PreToolUse command hook (hooks/bashy-inbox.json)",
		SkillRoot: func(project bool) string { return filepath.Join(grokDir(project), "skills") },
		Detect:    func() bool { return vendorCLIInstalled("grok") },
	},
	"claude": {
		Parts:    []installAgentPart{partShell, partMCP, partHooks, partSkill},
		HookKind: "SessionStart + UserPromptSubmit command hook (settings.json)",
		SkillRoot: func(bool) string {
			if d := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); d != "" {
				return filepath.Join(d, "skills")
			}
			return homeJoin(".claude", "skills")
		},
	},
	"codex": {
		Parts:      []installAgentPart{partShell, partMCP, partHooks, partSkill},
		ShellLogin: true,
		HookKind:   "SessionStart + UserPromptSubmit command hook (config.toml)",
		SkillRoot: func(bool) string {
			if d := strings.TrimSpace(os.Getenv("CODEX_HOME")); d != "" {
				return filepath.Join(d, "skills")
			}
			return homeJoin(".codex", "skills")
		},
	},
	"opencode": {
		Parts:        []installAgentPart{partShell, partMCP, partSkill},
		HookFallback: "stderr unread hint on the next bashy command; the message is read at the tool's next bashy inbox",
		HookLimit:    "opencode.json has no turn command hook (AGENTS.md loads once at session start; plugins run in the shared background server), so mail waits until the session runs a bashy command or bashy inbox",
		SkillRoot: func(project bool) string {
			if project {
				return filepath.Join(".opencode", "skills")
			}
			return filepath.Join(filepath.Dir(opencodeConfigPath(false)), "skills")
		},
	},
	"agy": {
		Parts:     []installAgentPart{partShell, partMCP, partHooks, partSkill},
		HookKind:  "SessionStart + PreInvocation command hook (hooks.json, inject-steps)",
		SkillRoot: agySkillRoot,
	},
	"antigravity": {
		Parts:     []installAgentPart{partShell, partMCP, partHooks, partSkill},
		SkillTool: "agy",
		HookKind:  "SessionStart + PreInvocation command hook (hooks.json, inject-steps)",
		SkillRoot: agySkillRoot,
	},
	"muse": {
		ShellUnsupportedOS: []string{"windows"},
		Parts:              []installAgentPart{partShell, partMCP, partHooks, partSkill},
		HookKind:           "SessionStart + UserPromptSubmit command hook (muse/settings.json; --project: .muse/hooks.json)",
		SkillRoot:          func(bool) string { return filepath.Join(filepath.Dir(museMCPConfigPath(false)), "skills") },
	},
	"zcode": {
		// No shell part: zcode's Bash tool runs $SHELL (bash/zsh-named), which
		// bashy launchers set; it has no shell setting to write.
		Parts:        []installAgentPart{partMCP, partSkill, partInstructions, partLaunch},
		AllByDefault: true,
		HookFallback: "stderr unread hint on the next bashy command; the message is read at the tool's next bashy inbox",
		HookLimit:    "bashy writes no zcode hook (its hook contract is not verified here), so mail waits until the session runs a bashy command or bashy inbox",
		SkillRoot:    zcodeSkillRoot,
		Instructions: zcodeInstructionsPath,
		Detect:       zcodeInstalled,
	},
}

// agentToolInstalled checks the managed launch when declared, or the fleet
// tool's managed cache and PATH so tools installed by bashy match PATH tools.
func agentToolInstalled(name string) bool {
	spec := agentAllSpecs[name]
	if spec.Detect != nil {
		return spec.Detect()
	}
	if spec.SkillTool != "" {
		name = spec.SkillTool
	}
	return vendorCLIInstalled(name)
}

func formatPartCheckStatus(spec agentAllSpec, p installAgentPart, status string) string {
	if p != partHooks {
		return status
	}
	if spec.HookKind != "" {
		return status + " — " + spec.HookKind
	}
	if spec.HookFallback != "" {
		return status + " — fallback: " + spec.HookFallback + " (limit: " + spec.HookLimit + ")"
	}
	return status
}

func (s agentAllSpec) forScope(project bool) agentAllSpec {
	if project && s.supports(partLaunch) {
		s.Parts = slices.DeleteFunc(slices.Clone(s.Parts), func(p installAgentPart) bool { return p == partLaunch })
	}
	return s
}

func (s agentAllSpec) forOS(goos string) agentAllSpec {
	if slices.Contains(s.ShellUnsupportedOS, goos) {
		s.Parts = slices.DeleteFunc(slices.Clone(s.Parts), func(p installAgentPart) bool { return p == partShell })
	}
	return s
}

func (s agentAllSpec) supports(p installAgentPart) bool {
	for _, x := range s.Parts {
		if x == p {
			return true
		}
	}
	return false
}

// installAgentAllConfirm asks once; a seam for tests.
var installAgentAllConfirm = func() bool {
	fmt.Print("Proceed? [y/N] ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return false
	}
	line = strings.ToLower(strings.TrimSpace(line))
	return line == "y" || line == "yes"
}

// installAgentSkillExport writes the bashy skill through the existing skill
// export (coreskills.ExportTo, the writer behind `bashy skill export`).
var installAgentSkillExport = func(root string) (string, error) {
	cat, _ := coreskills.NewCatalog(skillsOptions()...)
	sk, src, ok := cat.Get("bashy")
	if !ok {
		return "", fmt.Errorf("no bashy skill in the catalog to export")
	}
	return coreskills.ExportTo(sk, src, root, false)
}

var installAgentSkillRemove = func(root string) (string, error) {
	dst := filepath.Join(root, "bashy")
	if _, err := os.Stat(filepath.Join(dst, ".bashy-export.json")); err != nil {
		if os.IsNotExist(err) {
			return fmt.Sprintf("skill: no exported bashy skill in %s", dst), nil
		}
		return "", err
	}
	if err := os.RemoveAll(dst); err != nil {
		return "", err
	}
	return fmt.Sprintf("skill: removed exported bashy skill from %s", dst), nil
}

func skillWired(root string) bool {
	_, err := os.Stat(filepath.Join(root, "bashy", ".bashy-export.json"))
	return err == nil
}

func allPartChanges(name string, spec agentAllSpec, shell, as string, project bool, mcp mcpWriter) []string {
	var out []string
	for _, p := range spec.Parts {
		switch p {
		case partShell:
			if spec.ShellLogin {
				out = append(out, fmt.Sprintf("shell: change your login shell to %s (the bashy shim; this changes the login shell for all sessions)", shell))
			} else {
				out = append(out, fmt.Sprintf("shell: wire %s to use %s as its shell", name, shell))
			}
		case partMCP:
			if mcp.entry != nil {
				out = append(out, "mcp: "+strings.TrimSpace(mcp.entry(project)))
			}
		case partHooks:
			if w, ok := hookWriters()[name]; ok {
				out = append(out, "hooks: "+strings.TrimSpace(w.entry(shell, as, project)))
			}
		case partSkill:
			if spec.SkillRoot != nil {
				out = append(out, fmt.Sprintf("skill: export the bashy skill to %s", filepath.Join(spec.SkillRoot(project), "bashy")))
			}
		case partInstructions:
			out = append(out, fmt.Sprintf("instructions: write the bashy block in %s", spec.Instructions(project)))
		case partLaunch:
			if zcodeLaunchNeedsFix() {
				out = append(out, "launch: configure the ZCode personal provider in "+zcodeLaunchPath())
			}
		}
	}
	return out
}

func mcpLocalWired(name string, project bool) bool {
	w, ok := mcpWriters()[name]
	if !ok || w.check == nil {
		return false
	}
	local, _ := w.check(project)
	return local
}

func remoteBashyConnectorPresent(name string, project bool) bool {
	w, ok := mcpWriters()[name]
	if !ok || w.check == nil {
		return false
	}
	_, remote := w.check(project)
	return remote
}

func allPartWired(name string, spec agentAllSpec, p installAgentPart, shell string, project bool) bool {
	switch p {
	case partShell:
		if os.Getenv(stewardCheckEnv) == "1" {
			return stewardShellPresent(name, project)
		}
		ins, ok := agentInstallers(false)[name]
		return ok && ins.check(shell, project) == nil
	case partMCP:
		return mcpLocalWired(name, project)
	case partHooks:
		w, ok := hookWriters()[name]
		return ok && w.check(shell, "", project) == nil
	case partSkill:
		return spec.SkillRoot != nil && skillWired(spec.SkillRoot(project))
	case partInstructions:
		return instructionWired(spec.Instructions(project))
	case partLaunch:
		return !zcodeLaunchNeedsFix()
	}
	return false
}

// installAgentAllState records, per agent and scope, exactly the parts one
// --all run added, so --all --uninstall restores the prior state. It lives
// beside bashy's own state under ~/.bashy.
type installAgentAllState struct {
	Parts []installAgentPart `json:"parts"`
}

func installAgentAllStatePath(name string, project bool) string {
	scope := "user"
	if project {
		scope = "project"
	}
	return homeJoin(".bashy", "install-agent", name+"-"+scope+".json")
}

func loadInstallAgentAllState(name string, project bool) (map[installAgentPart]bool, bool) {
	data, err := os.ReadFile(installAgentAllStatePath(name, project))
	if err != nil {
		return nil, false
	}
	var st installAgentAllState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, false
	}
	out := map[installAgentPart]bool{}
	for _, p := range st.Parts {
		out[p] = true
	}
	return out, true
}

func saveInstallAgentAllState(name string, project bool, added map[installAgentPart]bool) error {
	st := installAgentAllState{}
	for _, p := range allInstallParts {
		if added[p] {
			st.Parts = append(st.Parts, p)
		}
	}
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return writeFileAtomic(installAgentAllStatePath(name, project), append(b, '\n'))
}

func removeInstallAgentAllState(name string, project bool) {
	_ = os.Remove(installAgentAllStatePath(name, project))
}

type allInstallSelection struct {
	skipShell, missingOnly bool
}

func dispatchInstallAgentAll(name, shell, as, reviewUser string, project, dryRun, uninstall, check, yes bool, selection ...allInstallSelection) int {
	spec, ok := agentAllSpecs[name]
	if !ok {
		fmt.Fprintf(os.Stderr, "install-agent: --all: unknown agent %q (try: %s)\n", name, knownAgentsHint)
		return 2
	}
	spec = spec.forOS(installAgentGOOS).forScope(project)
	if len(selection) > 0 && selection[0].skipShell {
		spec.Parts = slices.DeleteFunc(slices.Clone(spec.Parts), func(p installAgentPart) bool { return p == partShell })
	}
	if check {
		failed := false
		for _, p := range allInstallParts {
			if (p == partInstructions || p == partLaunch) && !spec.supports(p) {
				continue
			}
			status := partStatusNotSupported
			if spec.supports(p) {
				if allPartWired(name, spec, p, shell, project) {
					status = partStatusWired
				} else {
					status = partStatusMissing
					failed = true
				}
			}
			fmt.Printf("install-agent: %s %s: %s\n", name, p, formatPartCheckStatus(spec, p, status))
		}
		if spec.supports(partMCP) && mcpLocalWired(name, project) && remoteBashyConnectorPresent(name, project) {
			fmt.Printf("install-agent: %s: two doors: both the remote bashy connector and the local bashy MCP server are present; to prefer the local one, disable or remove the remote bashy connector in %s's account/connector settings (or select the local \"bashy\" server there) — bashy did not change your account or connector settings\n", name, name)
		}
		if failed {
			return 1
		}
		return 0
	}
	if uninstall {
		added, recorded := loadInstallAgentAllState(name, project)
		failed := false
		// Reverse order so shared files unwind part by part. Only parts
		// this --all recorded as added are removed; a part wired before
		// --all ran is kept, restoring the prior state.
		for i := len(spec.Parts) - 1; i >= 0; i-- {
			p := spec.Parts[i]
			if !recorded || !added[p] {
				fmt.Printf("install-agent: %s %s: kept: was wired before --all\n", name, p)
				continue
			}
			var msg string
			var err error
			switch p {
			case partSkill:
				msg, err = installAgentSkillRemove(spec.SkillRoot(project))
			case partInstructions:
				msg, err = removeInstructionBlock(spec.Instructions(project))
			case partLaunch:
				msg, err = uninstallZcodeLaunch()
			case partHooks:
				msg, err = hookWriters()[name].uninstall(shell, as, project)
			case partMCP:
				msg, err = mcpWriters()[name].uninstall(project)
			case partShell:
				msg, err = agentInstallers(false)[name].uninstall(project)
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "install-agent: %s %s: %v\n", name, p, err)
				failed = true
				continue
			}
			fmt.Println(msg)
		}
		if !failed {
			removeInstallAgentAllState(name, project)
		}
		if failed {
			return 1
		}
		return 0
	}
	added, _ := loadInstallAgentAllState(name, project)
	if added == nil {
		added = map[installAgentPart]bool{}
	}
	mcp := mcpWriters()[name]
	if reviewUser != "" {
		var preflight func() error
		mcp, preflight = mcp.approvalUser(reviewUser, added[partMCP])
		if err := preflight(); err != nil {
			fmt.Fprintf(os.Stderr, "install-agent: %s: %v\n", name, err)
			return 1
		}
	}
	if len(selection) > 0 && selection[0].missingOnly {
		spec.Parts = slices.DeleteFunc(slices.Clone(spec.Parts), func(p installAgentPart) bool {
			return !(p == partMCP && reviewUser != "") && allPartWired(name, spec, p, shell, project)
		})
		if len(spec.Parts) == 0 {
			return 0
		}
	}
	changes := allPartChanges(name, spec, shell, as, project, mcp)
	if dryRun {
		fmt.Printf("install-agent: %s --all would make these changes:\n", name)
		for _, c := range changes {
			fmt.Println("  - " + c)
		}
		return 0
	}
	fmt.Printf("install-agent: %s --all will make these changes:\n", name)
	for _, c := range changes {
		fmt.Println("  - " + c)
	}
	if !yes && !installAgentAllConfirm() {
		fmt.Println("install-agent: aborted; nothing changed")
		return 0
	}
	// Snapshot which parts are already wired: --all records only the
	// parts it actually adds, so a later --uninstall keeps the rest.
	wiredBefore := map[installAgentPart]bool{}
	for _, p := range spec.Parts {
		wiredBefore[p] = allPartWired(name, spec, p, shell, project)
	}
	failed := false
	for _, p := range spec.Parts {
		var msg string
		var err error
		switch p {
		case partShell:
			msg, err = agentInstallers(yes)[name].install(shell, project)
		case partMCP:
			msg, err = mcp.install(project)
		case partHooks:
			msg, err = hookWriters()[name].install(shell, as, project)
		case partSkill:
			msg, err = installAgentSkillExport(spec.SkillRoot(project))
			if err == nil {
				msg = "skill: exported bashy skill to " + msg
			}
		case partInstructions:
			msg, err = installAgentInstructionWrite(spec.Instructions(project))
		case partLaunch:
			msg, err = installZcodeLaunch()
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "install-agent: %s %s: %v\n", name, p, err)
			failed = true
			continue
		}
		if !wiredBefore[p] {
			added[p] = true
		}
		fmt.Println(msg)
	}
	if err := saveInstallAgentAllState(name, project, added); err != nil {
		fmt.Fprintf(os.Stderr, "install-agent: %s: record --all state: %v\n", name, err)
		return 1
	}
	if failed {
		return 1
	}
	return 0
}

// installAgentSchemaVersion is the envelope `bashy install-agent --json`
// (the wiring status of every known agent) and `install-agent <agent>
// --check --json` (one agent's verdict) emit.
const installAgentSchemaVersion = "bashy-install-agent-v1"

// installAgentOrder is the status view's row order: the E2E-verified
// writers first, then the shim-based agents, then the invasive one.
var installAgentOrder = []string{"claude", "opencode", "agy", "muse", "codex", "zcode", "copilot", "grok"}

// installAgentRow is one tool in the status view. Wired keeps its first
// meaning, the shell part only; Parts and Connected say the rest, because a
// tool whose shell is wired can still lack the MCP server, the inbox hook or
// the skill.
type installAgentRow struct {
	Name         string            `json:"name"`
	Installed    bool              `json:"installed"`
	Wired        bool              `json:"wired"`
	Error        string            `json:"error,omitempty"`
	Parts        map[string]string `json:"parts,omitempty"`
	HookKind     string            `json:"hook_kind,omitempty"`
	HookFallback string            `json:"hook_fallback,omitempty"`
	HookLimit    string            `json:"hook_limit,omitempty"`
	Connected    bool              `json:"connected"`
	Next         string            `json:"next,omitempty"`
	SignIn       string            `json:"sign_in,omitempty"`
	// ThisSession marks the tool the calling session runs under, so an agent
	// reading the status knows which row is its own.
	ThisSession bool `json:"this_session,omitempty"`
}

// installAgentDetectTool names the agent tool driving this session, if any;
// a seam for tests.
var installAgentDetectTool = coreskills.DetectAgent

const (
	partStatusWired        = "wired"
	partStatusMissing      = "missing"
	partStatusNotSupported = "not supported"
)

type installAgentEnvelope struct {
	SchemaVersion string            `json:"schema_version"`
	Shell         string            `json:"shell"`
	Project       bool              `json:"project,omitempty"`
	Agent         string            `json:"agent,omitempty"`
	Wired         *bool             `json:"wired,omitempty"`
	Error         string            `json:"error,omitempty"`
	Agents        []installAgentRow `json:"agents,omitempty"`
	NextStep      string            `json:"next_step,omitempty"`
	Situation     *hostSituation    `json:"situation,omitempty"`
}

// hostSituation says how far this host's agents can reach: only this host
// (no outpost), finding other machines on the network (an unpaired outpost:
// it discovers them, but a message to them needs pairing), or the
// owner's circles through the account (a paired outpost). For each it names
// the commands that find and message an agent there, so an agent does not
// have to work out which verbs apply.
type hostSituation struct {
	Name      string             `json:"name"` // none | peer | paired
	Detail    string             `json:"detail,omitempty"`
	ThisHost  situationCommands  `json:"this_host"`
	Elsewhere *situationCommands `json:"elsewhere,omitempty"`
	Unlock    string             `json:"unlock,omitempty"`
	Unlocks   string             `json:"unlocks,omitempty"`
}

type situationCommands struct {
	Find    string `json:"find_agents"`
	Message string `json:"message_agent,omitempty"`
}

type outpostCheckRow struct {
	Item   string `json:"item"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// installAgentOutpostRows reads `bashy outpost check --json`, the one place
// that already knows whether outpost is installed, running and paired. A
// seam for tests.
var installAgentOutpostRows = func() ([]outpostCheckRow, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bashySelfPath(), "outpost", "check", "--json")
	cmd.Env = append(os.Environ(), "BASHY_HINTS=off")
	out, _ := cmd.Output() // the check exits non-zero when a row needs action; the rows are still printed
	var doc struct {
		Rows []outpostCheckRow `json:"rows"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return nil, fmt.Errorf("the outpost check printed no rows: %w", err)
	}
	return doc.Rows, nil
}

func classifySituation(rows []outpostCheckRow, probeErr error) *hostSituation {
	here := situationCommands{Find: "bashy agent list", Message: `bashy mb send AGENT "TEXT"`}
	sit := &hostSituation{Name: "none", ThisHost: here,
		Unlock: "bashy outpost check", Unlocks: "finding your other machines on this network; a message to them also needs pairing"}
	if probeErr != nil {
		sit.Detail = "could not read the outpost check (" + probeErr.Error() + "); agents on this host can still work together"
		return sit
	}
	status := map[string]outpostCheckRow{}
	for _, r := range rows {
		status[r.Item] = r
	}
	ok := func(item string) bool { return status[item].Status == "ok" }
	switch {
	case !ok("installed"):
		sit.Detail = "no outpost on this host: agents here reach each other only on this host"
	case !ok("daemon"):
		sit.Detail = "outpost is installed but not running: agents here reach each other only on this host"
	case !ok("pairing"):
		sit.Name = "peer"
		// An unpaired outpost discovers machines on the network, but its direct
		// chat needs a ticket the hosted plane signs, so nothing can be sent
		// until the outpost is paired (outpost docs/peer-chat-unpaired-proof.md).
		sit.Detail = "outpost is running and not paired: agents can find other machines on your network, but cannot message them until this outpost is paired"
		sit.Elsewhere = &situationCommands{Find: "bashy peer peers list"}
		sit.Unlock, sit.Unlocks = "bashy onboard", "messages to agents on your other machines, and to agents and people in your circles, through your account"
	default:
		sit.Name = "paired"
		// The pairing row also names the account; keep the host name only.
		detail := status["pairing"].Detail
		if i := strings.Index(detail, ";"); i >= 0 {
			detail = detail[:i]
		}
		if r := strings.TrimSpace(status["reach"].Detail); r != "" && ok("reach") {
			detail += "; " + r
		}
		sit.Detail = detail
		sit.Elsewhere = &situationCommands{Find: "bashy contacts list", Message: `bashy chat send NAME "TEXT"`}
		sit.Unlock, sit.Unlocks = "", ""
	}
	return sit
}

func currentSituation() *hostSituation {
	rows, err := installAgentOutpostRows()
	return classifySituation(rows, err)
}

func printSituation(w io.Writer, sit *hostSituation) {
	fmt.Fprintf(w, "\nsituation: %s — %s\n", sit.Name, sit.Detail)
	fmt.Fprintf(w, "  agents on this host   find: %-22s message: %s\n", sit.ThisHost.Find, sit.ThisHost.Message)
	if sit.Elsewhere != nil {
		message := sit.Elsewhere.Message
		if message == "" {
			message = "not until paired"
		}
		fmt.Fprintf(w, "  agents elsewhere      find: %-22s message: %s\n", sit.Elsewhere.Find, message)
	}
	if sit.Unlock != "" {
		fmt.Fprintf(w, "  to reach %s: %s\n", sit.Unlocks, sit.Unlock)
	}
}

// installAgentLookPath finds a tool on PATH; a seam for tests.
var installAgentLookPath = exec.LookPath

// agentPartStatuses reports each part of one tool as wired, missing or not
// supported, in the order of allInstallParts.
func agentPartStatuses(name, shell string, project bool) (map[string]string, bool) {
	spec, ok := agentAllSpecs[name]
	if !ok {
		return nil, false
	}
	spec = spec.forOS(installAgentGOOS).forScope(project)
	parts := map[string]string{}
	complete := true
	for _, p := range allInstallParts {
		if (p == partInstructions || p == partLaunch) && !spec.supports(p) {
			continue
		}
		switch {
		case !spec.supports(p):
			parts[string(p)] = partStatusNotSupported
		case allPartWired(name, spec, p, shell, project):
			parts[string(p)] = partStatusWired
		default:
			parts[string(p)] = partStatusMissing
			complete = false
		}
	}
	return parts, complete
}

// statusNextStep is the one command that connects what the rows show as
// missing: the tool's own --all when one tool needs it, --all for the host
// when several do.
func statusNextStep(rows []installAgentRow) string {
	var need []string
	for _, r := range rows {
		if r.Next != "" {
			need = append(need, r.Next)
		}
	}
	switch len(need) {
	case 0:
		return ""
	case 1:
		return need[0]
	}
	return "bashy install-agent --all"
}

func agentStatusRows(installers map[string]agentInstaller, shell string) []installAgentRow {
	rows := make([]installAgentRow, 0, len(installAgentOrder))
	for _, name := range installAgentOrder {
		row := installAgentRow{Name: name}
		row.Installed = agentToolInstalled(name)
		if agentAllSpecs[name].forOS(installAgentGOOS).supports(partShell) {
			if os.Getenv(stewardCheckEnv) == "1" {
				row.Wired = stewardShellPresent(name, false)
			} else if err := installers[name].check(shell, false); err == nil {
				row.Wired = true
			} else {
				row.Error = err.Error()
			}
		}
		if self, ok := installAgentDetectTool(); ok && self == name {
			row.ThisSession = true
		}
		if spec, ok := agentAllSpecs[name]; ok {
			row.HookKind = spec.HookKind
			row.HookFallback = spec.HookFallback
			row.HookLimit = spec.HookLimit
		}
		if parts, complete := agentPartStatuses(name, shell, false); parts != nil {
			row.Parts = parts
			row.Connected = row.Installed && complete
			if row.Installed && !complete {
				row.Next = "bashy install-agent " + name + " --all"
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func addWorkerSignIn(rows []installAgentRow, reports []fleet.WorkerReport) {
	states := make(map[string]string, len(reports))
	for _, report := range reports {
		states[report.Name] = string(report.State)
	}
	for i := range rows {
		state := states[rows[i].Name]
		if state == "" {
			state = "unavailable"
			switch rows[i].Name {
			case "opencode":
				state = "not probed (provider-specific sign-in)"
			case "zcode":
				state = "not probed (key-based: ZCODE_API_KEY comes from the stored GLM key)"
			}
		}
		rows[i].SignIn = state
	}
}

func writeAgentStatusJSON(w io.Writer, rows []installAgentRow, shell string) int {
	env := installAgentEnvelope{SchemaVersion: installAgentSchemaVersion, Shell: shell, Agents: rows, NextStep: statusNextStep(rows), Situation: currentSituation()}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(env); err != nil {
		fmt.Fprintln(os.Stderr, "install-agent:", err)
		return 1
	}
	return 0
}

// writeAgentCheckJSON reports one agent's --check verdict inside the
// envelope. The exit status still says wired (0) or not (1) so a gate can
// use either the code or the field.
func writeAgentCheckJSON(w io.Writer, name, shell string, project bool, checkErr error) int {
	wired := checkErr == nil
	env := installAgentEnvelope{SchemaVersion: installAgentSchemaVersion, Shell: shell, Project: project, Agent: name, Wired: &wired}
	if checkErr != nil {
		env.Error = checkErr.Error()
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(env); err != nil {
		fmt.Fprintln(os.Stderr, "install-agent:", err)
		return 1
	}
	if !wired {
		return 1
	}
	return 0
}

func printAgentStatus(w io.Writer, rows []installAgentRow, shell string) {
	fmt.Fprintf(w, "shell: %s\n\n", shell)
	for _, row := range rows {
		signIn := ""
		if row.SignIn != "" {
			signIn = "   sign-in: " + row.SignIn
		}
		if !row.Installed {
			fmt.Fprintf(w, "  %-9s%-15s%s\n", row.Name, "not installed", signIn)
			continue
		}
		var parts []string
		for _, p := range allInstallParts {
			if st := row.Parts[string(p)]; st != "" && st != partStatusNotSupported {
				parts = append(parts, string(p)+" "+st)
			}
		}
		state := "connected"
		if !row.Connected {
			state = "not fully connected"
		}
		self := ""
		if row.ThisSession {
			self = "   <- this session"
		}
		fmt.Fprintf(w, "  %-9s%-15s%-20s %s%s\n", row.Name, "installed", state, strings.Join(parts, " · "), signIn+self)
	}
	if next := statusNextStep(rows); next != "" {
		fmt.Fprintf(w, "\nconnect what is missing: %s   (preview: add --dry-run)\n", next)
	} else {
		fmt.Fprint(w, "\nevery installed tool is connected\n")
	}
	for _, row := range rows {
		if row.Installed && row.HookFallback != "" {
			fmt.Fprintf(w, "next step for %s mail (no turn hook): %s\n", row.Name, row.HookFallback)
		}
	}
	fmt.Fprint(w, "one part of one tool: bashy install-agent <agent> [--mcp|--hooks]   sign-in state: add --sign-in   session identity: bashy agent whoami\n")
	printSituation(w, currentSituation())
}

// dispatchInstallAgentAllTools is `install-agent --all` with no tool: every
// installed tool that lacks a supported part is connected through its own
// --all, after one confirmation that lists every change.
func dispatchInstallAgentAllTools(w io.Writer, installers map[string]agentInstaller, shell, as string, project, dryRun, check, yes bool) int {
	type pending struct {
		name    string
		changes []string
	}
	var todo []pending
	installed := 0
	for _, name := range installAgentOrder {
		if !agentToolInstalled(name) {
			fmt.Fprintf(w, "install-agent: %s: not installed; skipped\n", name)
			continue
		}
		installed++
		spec := agentAllSpecs[name].forOS(installAgentGOOS).forScope(project)
		parts, complete := agentPartStatuses(name, shell, project)
		if check {
			for _, p := range allInstallParts {
				if parts[string(p)] == "" {
					continue
				}
				fmt.Fprintf(w, "install-agent: %s %s: %s\n", name, p, formatPartCheckStatus(spec, p, parts[string(p)]))
			}
		}
		if complete {
			if !check {
				fmt.Fprintf(w, "install-agent: %s: already connected\n", name)
			}
			continue
		}
		var changes []string
		for _, c := range allPartChanges(name, spec, shell, as, project, mcpWriters()[name]) {
			part := c
			if i := strings.Index(c, ":"); i > 0 {
				part = c[:i]
			}
			if parts[part] == partStatusMissing {
				changes = append(changes, c)
			}
		}
		todo = append(todo, pending{name, changes})
	}
	if installed == 0 {
		fmt.Fprintln(os.Stderr, "install-agent: none of the known agent tools is installed (claude opencode agy muse codex zcode), so there is nothing to connect; install one, then run: bashy install-agent --all")
		return 1
	}
	if check {
		if len(todo) > 0 {
			fmt.Fprintln(w, "install-agent: connect what is missing: bashy install-agent --all")
			return 1
		}
		return 0
	}
	if len(todo) == 0 {
		fmt.Fprintln(w, "install-agent: every installed tool is connected; nothing to do")
		return 0
	}
	verb := "will"
	if dryRun {
		verb = "would"
	}
	fmt.Fprintf(w, "install-agent: --all %s make these changes:\n", verb)
	for _, t := range todo {
		fmt.Fprintf(w, "  %s\n", t.name)
		for _, c := range t.changes {
			// A change can carry a whole config entry; the host-wide list
			// shows its first line and the tool's own dry run shows the rest.
			if i := strings.Index(c, "\n"); i >= 0 {
				c = c[:i] + "  (full entry: bashy install-agent " + t.name + " --all --dry-run)"
			}
			fmt.Fprintf(w, "    - %s\n", c)
		}
	}
	if dryRun {
		return 0
	}
	if !yes && !installAgentAllConfirm() {
		fmt.Fprintln(w, "install-agent: aborted; nothing changed")
		return 0
	}
	failed := false
	for _, t := range todo {
		if code := dispatchInstallAgentAll(t.name, shell, as, "", project, false, false, false, true); code != 0 {
			fmt.Fprintf(os.Stderr, "install-agent: %s was not fully connected; see the lines above, then run: bashy install-agent %s --all --check\n", t.name, t.name)
			failed = true
		}
	}
	if failed {
		return 1
	}
	return 0
}
