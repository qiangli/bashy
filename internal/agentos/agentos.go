// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

// Package agentos holds the AgentOS wiring that turns the shell core into the
// `bashy` system shell: the coreutils ExecHandler (so the pure-Go userland and
// the code-intel verbs run in-process) and the front-door subcommands
// (`bashy weave …`, `bashy otel …`, `bashy podman …`).
//
// It is imported ONLY by cmd/bashy — never by cmd/bash. That is what keeps the
// two binaries independent: the pure `bash` drop-in's import graph never pulls
// in coreutils or any external-tool surface, so it stays a lean GNU Bash 5.3
// drop-in, while `bashy` is the self-contained bootstrapper for a whole
// unix-like userland (bash + coreutils + pkg + external tools).
package agentos

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bashsharp/bashsharp/transpile"

	"github.com/qiangli/bash/expand"
	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/syntax"
	"github.com/spf13/cobra"

	"github.com/bashsharp/bashsharp/cli"
	"github.com/qiangli/bashy/internal/agentos/session"
	"github.com/qiangli/bashy/internal/membernotify"
	"github.com/qiangli/bashy/internal/tmpl"
	"github.com/qiangli/bashy/skills"

	_ "github.com/qiangli/yoke/cmds/all"
	// Code-knowledge-graph verb (graph build/impact/query/… as subcommands of one
	// `graph` tool). Registered here — NOT via cmds/all — so gfy's document-parsing
	// deps land in `bashy` only, never the bare cmd/coreutils multicall binary or
	// the cmd/bash drop-in. It reaches the front door + in-shell ExecHandler through
	// the tool registry (agentos.go dispatch fallthrough), like ast/graph.
	_ "github.com/qiangli/yoke/cmds/graph"
	// Foreman — the steerable agent session (start/tell/status/pause/…, the
	// `chat` parent elevated to a persistent session). Registered here — NOT via
	// cmds/all — because it imports pkg/foreman → pkg/dag, which would form an
	// import cycle with pkg/dag's tests if listed in cmds/all. It is an AgentOS
	// front-door verb like weave/dag/chat; reachable as `bashy foreman` through
	// the tool-registry dispatch fallthrough.
	"github.com/qiangli/coreutils/pkg/weavecli"
	coreutilsshell "github.com/qiangli/coreutils/shell"
	"github.com/qiangli/coreutils/tool"
	"github.com/qiangli/yoke/external/gotoolchain"
	"github.com/qiangli/yoke/external/meshagent"
	"github.com/qiangli/yoke/external/registry"
	_ "github.com/qiangli/yoke/pkg/accounts/builtin"
	"github.com/qiangli/yoke/pkg/artifact"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/autofix"
	"github.com/qiangli/yoke/pkg/board"
	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/capability"
	"github.com/qiangli/yoke/pkg/chat"
	"github.com/qiangli/yoke/pkg/craft"
	"github.com/qiangli/yoke/pkg/feed"
	"github.com/qiangli/yoke/pkg/feedback"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/gomod"
	"github.com/qiangli/yoke/pkg/handoff"
	"github.com/qiangli/yoke/pkg/instance"
	"github.com/qiangli/yoke/pkg/jobs"
	"github.com/qiangli/yoke/pkg/lexicon"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/policy/advice"
	"github.com/qiangli/yoke/pkg/policy/coord"
	"github.com/qiangli/yoke/pkg/principal"
	"github.com/qiangli/yoke/pkg/prune/rods"
	"github.com/qiangli/yoke/pkg/recommend"
	"github.com/qiangli/yoke/pkg/role/meetroom"
	"github.com/qiangli/yoke/pkg/room"
	coreskills "github.com/qiangli/yoke/pkg/skills"
	"github.com/qiangli/yoke/pkg/standing"
	yokestats "github.com/qiangli/yoke/pkg/stats"
	"github.com/qiangli/yoke/pkg/steward"
	"github.com/qiangli/yoke/pkg/telemetry"
	"github.com/qiangli/yoke/pkg/toolcmd"
	"github.com/qiangli/yoke/pkg/weave"
	"github.com/qiangli/yoke/pkg/webconsole"
)

// Preamble returns shell source defining AgentOS default functions, registered
// before user startup files (so they can be overridden in an rc). It is the
// `docker` → `bashy podman` shim plus bare-name shims for the front-door verbs,
// so `weave …`, `schedule …`, `gh …` work without the `bashy ` prefix. `command`
// bypasses the function so the external bashy binary runs (no recursion).
//
// Shadowing policy (a function shadows a same-named PATH binary):
//   - Native verbs + identical drop-in passthroughs (which provision/exec the
//     real tool, +extras) shadow ALWAYS.
//   - Version-sensitive provisioners (go/cmake/clang) shadow ONLY in agent mode,
//     where auto-provisioning + loud errors help; a human's installed toolchain
//     wins in a regular shell. Reach bashy's explicitly with `bashy go …`.
//   - `time` (a bash keyword) and the job-control builtins (jobs/fg/bg/kill) are
//     never shimmed.
//
// Every shim is overridable: `unset -f <name>` (or redefine it) falls back to
// PATH, and a specific on-disk binary is always reachable by absolute path
// (e.g. /usr/local/bin/gh).
// alwaysShimVerbs are the front-door verbs exposed as bare-name shell functions
// unconditionally: bashy-native verbs + identical drop-in passthroughs.
// agentModeShimVerbs are version-sensitive provisioners, shimmed only in agent
// mode (a human's own go/cmake/clang on PATH wins otherwise). `commands` (the
// surface lister) is itself shimmed so it is reachable bare.
var (
	alwaysShimVerbs = []string{
		"weave", "sprint", "todo", "feedback", "handoff", "resume", "claim", "chat", "fix", "delegate", "coach", "meet", "director", "mcp", "capability", "foreman", "supervise", "agent", "sdlc", "web", "dag", "schedule", "secret", "account", "ask", "bus", "feed", "standing", "herald", "search", "sota", "genie", "stats", "skill", "craft", "kb", "lexicon", "define", "refer", "tool", "model", "person", "whois", "inbox", "instance", "notify", "prefs", "activity", "memory", "run", "agentic", "commands", "inspect", "adapt", "adapter", "infra", "token", "fleet", "member", "directory", "profile", "contacts", "group", "superadmin", "suite", "desktop", "journey", "satellite", "reproduce", "paired-host", "offer", "files", "resource", "otel", "upkeep", "self", "src", "shape", "check", "gate", "pair", "judge", "conform", "selftest", "dhnt", "release", "app", "transpile", "transcribe", "providers",
		"git", "gh", "act", "act-runner", "rclone", "oci", "podman", "ollama",
		"loom", "zot", "seaweedfs", "kopia", "mirror",
		"kubectl", "helm", "sphere", "peer", "tessaro", "login", "dks",
		"vuln", "govulncheck", "osv-scanner", "grype",
	}
	// Direct-only front doors are callable as `bashy NAME` and belong in the
	// command catalog, but must not become bare shell shims. In particular,
	// bare `ping` must continue to resolve to the platform command.
	// `awd` is a shell builtin inside every script already; the front door only
	// routes the bare invocation to it, so it must never become a shim either.
	// `supervisord` shares its name with a widely installed program; bare
	// `supervisord` stays the host's, `bashy supervisord` is ours. `service`
	// likewise: bare `service` is service(8).
	// `llm` likewise belongs to a popular unrelated CLI; the local gateway is
	// reached only as `bashy llm`.
	// `limit` is a wrapper verb like awd; bare `limit` is csh's builtin, never ours.
	// `share` is direct-only too: bare `share` is a common word in scripts
	// and the verb is reached as `bashy share qr URL`.
	// `acp` is likewise direct-only: it is the protocol's name, not bashy's, and
	// the one thing an ACP host puts in its `command:` slot. A bare shim would
	// put a JSON-RPC server behind a three-letter word in every interactive
	// shell, which no script should ever reach by accident.
	directFrontDoorVerbs = []string{"yoke", "autopilot", "ycode", "install-agent", "mb", "ping", "out", "full", "awd", "supervisord", "service", "llm", "limit", "proxy", "outpost", "connect", "linux", "mod", "explain", "approve", "team", "tmpl", "acp", "share", "ui", "open"}
	agentModeShimVerbs   = []string{"go", "cmake", "clang", "zig", "node", "npm", "npx", "pnpm", "yarn", "python", "pip", "uv", "mise", "cargo", "rustc", "rustup", "rust", "pwsh", "git-scm", "curl"}
	// doctor/context/audit folded into `inspect` on 2026-09-12: same bodies,
	// reachable as `bashy <name>` for existing callers, listed under --all.
	//
	// NOUNS ARE SINGULAR (same day). The registry/catalog nouns are `agent`,
	// `model`, `tool`, `person`, `skill`, `secret`, `app`; their plurals stay
	// reachable as `bashy <plural>` and dispatch byte-identically, but they are
	// not taught and not shimmed bare. `messages` (→ mb) and `issue` (→ todo)
	// are the same shape. The rule and its exceptions are ratcheted in
	// coreutils/pkg/atlas/naming_test.go; the bare-shim/hidden split is what
	// TestCommandsCatalogSources pins.
	//
	// `command` (singular) is the hidden front-door alias of `commands` (Sprint
	// 179): `bashy command add …` reaches the same dispatcher, and it is in
	// THIS list precisely because it must never get a bare shim — inside the
	// shell `command` is the POSIX builtin, which is why the lister stays
	// plural (docs/bashy-command-noun-number-policy.md).
	hiddenFrontDoorVerbs = []string{"bootstrap", "upgrade", "invoke", "verify", "doctor", "context", "audit",
		"agents", "models", "tools", "people", "skills", "secrets", "messages", "issue", "resources",
		"command", "osvscanner",
		// Pseudo-commands with no front-door case of their own (Sprint 406):
		// bare `bashy NAME` prints the doc moved into bashy/commands/*.md via
		// isSkillDocName's generic fallback. No shim, same as every other name
		// in this list — a doc viewer is not something a script should alias.
		"supervisor", "knowledge-transfer", "force-agent-shell"}

	// curatedHiddenVerbs are yoke commands (bashy-added, verbs AND in-process
	// tools) that WORK but are not yet
	// proven — experimental — and so are kept out of the default listings
	// (`bashy commands`, `--agentic`) until a gate says otherwise (Sprint 167,
	// bashy 1.0.0). This is a MATURITY claim, not a removal, and it is a
	// different list from hiddenFrontDoorVerbs on purpose: that one also
	// strips the bare shell shim, whereas a curated verb keeps its shim and
	// dispatches byte-identically — only what is TAUGHT changes. The record
	// carries `hidden:true, status:"experimental"` so a reader can tell an
	// unproven command from an alias; `--all` and `commands NAME` still
	// answer for every one of them.
	//
	// The featured list (the 35 that stay visible) is the operator's list of
	// what was used and dogfooded: fleet (agent model tool skill person whois
	// capability) · session (chat delegate foreman coach handoff resume claim)
	// · work (sprint todo dag weave gate) · knowledge (kb graph craft secret) ·
	// comms (inbox mb meet ping notify bus activity) · human (app ask browser
	// fetch) · discovery (commands) — plus 17 other commands kept visible by name.
	// A command graduates by leaving this list with a gate in hand.
	//
	// `podman`/`docker` (vendor spellings) hide behind `oci` (the standard
	// name, canonical) and `sandbox` (the popular name); `sphere` (the tier
	// word) is the hidden alias of the canonical `peer`.
	//
	// NEVER `agentic`: it is a RESERVED WORD of Bash++ (operator, 2026-09-13),
	// not a yoke verb up for curation. TestCommandsCatalogSources pins it.
	curatedHiddenVerbs = []string{
		// higher-tier orchestration, layered over weave/dag/chat
		"supervise", "judge", "pair", "sdlc", "schedule", "herald",
		// bashy-feed epic (Sprint 422 F1): signed posts to user-owned sinks.
		// Experimental until the cloudbox index and viewer (Sprint 423) land.
		"feed",
		// `acp` is herald's ACP server under its protocol name. It inherits
		// herald's maturity claim exactly: same code, so it cannot be more
		// proven than the verb it aliases.
		"acp",
		// agent consumption surfaces: `mcp serve` runs the MCP server
		// over stdio (experimental until the surface is proven)
		"mcp",
		// research / vocabulary. `define` GRADUATED 2026-09-14 (Sprint 168):
		// it is the one resolver for `<kind>:<id>` refs, gated by
		// script/e2e-refs.sh in the umbrella, and an agent that cannot find
		// it cannot follow a citation.
		"lexicon", "sota",
		// self-fidelity / cert (inspect stays visible)
		"check", "conform", "selftest",
		// Output recovery (`out`) graduated in Sprint 379; reduction remains opt-in.
		"run", "full",
		// engines: oci is the standard name, sandbox the popular one; these
		// two are the vendor spellings
		"podman", "docker",
		// sphere: the tier word, hidden alias of the canonical peer
		"sphere",
		// platform: self is a core install/upgrade path and stays visible.
		"web",
		// in-process tools (coreutils-class), same rule: they run, they are
		// not taught. tokens feeds kb budgeting; posix-gate is the cert kit.
		"tokens", "posix-gate",
	}
)

// isCuratedHidden reports whether name is an experimental (curated-hidden)
// bashy-added command — a front-door verb or an in-process tool.
func isCuratedHidden(name string) bool {
	return containsString(curatedHiddenVerbs, name)
}

func Preamble() string { return PreambleFor(weavecli.IsAgent()) }

// agentModeShimAliases are the other names a provisioner answers to in agent
// mode: a model types python3/pip3, and a host with only bashy (Windows) has
// neither.
var agentModeShimAliases = map[string]string{"python3": "python", "pip3": "pip"}

// activatedEnvNames are the agent-mode shims that yield to an ACTIVATED Python
// environment. A virtualenv or conda env (VIRTUAL_ENV / CONDA_PREFIX) is the
// project's own interpreter with the project's dependencies — a SWE-bench task
// image activates `testbed` — so bare python/pip resolve through PATH there
// and reach bashy's pinned toolchain only when no environment is active.
// `bashy python` itself always means bashy's toolchain.
var activatedEnvNames = map[string]bool{"python": true, "pip": true, "python3": true, "pip3": true}

// activatedEnvShim renders one such shim: name, name, bashy, provisioner.
const activatedEnvShim = "%s() { if [ -n \"${VIRTUAL_ENV:-}${CONDA_PREFIX:-}\" ]; then command %s \"$@\"; else command %s %s \"$@\"; fi; }\n"

// PreambleFor is Preamble for a session whose agent mode is known — a
// harness session is one (its request environment carries BASHY_AGENTIC=1)
// even when the process that renders the preamble is not.
func PreambleFor(agentMode bool) string {
	var b strings.Builder
	self := bashySelfPath()
	fmt.Fprintf(&b, "docker() { command %s podman \"$@\"; }\n", shellQuote(self))
	fmt.Fprintf(&b, "sh() { command %s --posix \"$@\"; }\n", shellQuote(self))
	for _, v := range alwaysShimVerbs {
		fmt.Fprintf(&b, "%s() { command %s %s \"$@\"; }\n", v, shellQuote(self), v)
	}
	// IsAgent (== BASHY_AGENTIC), deliberately NOT IsAgentDriven. `bashy go` does not
	// wrap the host toolchain — it DOWNLOADS AND PINS ITS OWN. Shimming `go` is right
	// when bashy orchestrated the run and owns the environment (a weave worker must
	// build against a pinned toolchain). It is WRONG in a human's Claude session, where
	// it would shadow the Go the developer actually installed and quietly fetch a
	// different version to build their project with.
	//
	// A machine at the wheel earns better HINTS. Only bashy orchestrating the run earns
	// a different WORLD.
	// Adapter bootstrap must reach the host toolchain, not recursively build
	// the provisioner adapter. This is decided before the script clears its env.
	if agentMode && os.Getenv(adapterExecEnv) != "1" {
		for _, v := range agentModeShimVerbs {
			if activatedEnvNames[v] {
				fmt.Fprintf(&b, activatedEnvShim, v, v, shellQuote(self), v)
				continue
			}
			fmt.Fprintf(&b, "%s() { command %s %s \"$@\"; }\n", v, shellQuote(self), v)
		}
		for _, alias := range []string{"python3", "pip3"} {
			fmt.Fprintf(&b, activatedEnvShim, alias, alias, shellQuote(self), agentModeShimAliases[alias])
		}
	}
	// Declarative managed-external registry (tier-5/6 client CLIs: doctl, …) —
	// bare-name shims too, so `doctl …` resolves to `bashy doctl …`.
	for _, v := range registry.Names() {
		fmt.Fprintf(&b, "%s() { command %s %s \"$@\"; }\n", v, shellQuote(self), v)
	}
	return b.String()
}

const agentManifest = `v1 shell=agentic first-hop="bashy inspect context --json" skills="bashy skill list" guide="bashy skill show bashy|bashy bashy" peers="other agents may share this host and repo: bashy claim list and bashy inbox before you change, commit or push; tell them with bashy mb; rules: bashy skill show collaborate" config="never hand-edit ~/.config/bashy or any BASHY_*_DIR; use bashy <tool|model|agent> schema|set --set path=value|show --field path, bashy skill add|set|rm|show --yaml"`

// The shell→agent capability manifest (a structured INSIDE_EMACS; an
// unoccupied niche per the 2026-07 survey): every child of any bashy
// process — a shell session's commands, an agent CLI the user launches
// from a bashy login shell, a weave/foreman-launched worker — inherits
// one env var saying what this shell can do and what to call first.
// Set in init (agentos links only into cmd/bashy; the lean cmd/bash
// drop-in never carries it). Static string: zero startup cost.
func init() {
	meshagent.HostVersion = cli.BashyVersion
	chat.HostVersion = cli.BashyVersion
	os.Setenv("BASHY_AGENT_MANIFEST", agentManifest)
	// Chat, weave, meet and foreman all enter coreutils/chat without passing the
	// communication CLI dispatcher. Wire the receive hook at process startup so
	// every Bashy-owned session gets the same turn-boundary inbox view.
	wireMessageBoard()
	wireSprintOwner()
}

// maybeAdvertiseSkillHint is L1 of the advertisement ladder: when an
// agentic tool is driving (env markers), the repo has no agent config
// at all, and we have not hinted here before — one stderr line pointing
// at the bashy skill. Zero writes to the repo; the once-per-repo marker
// lives in the skills store.
func maybeAdvertiseSkillHint() {
	// The advertisement is a proactive hint and must honor the same documented
	// master switch as every other hint. This is also required for reproducible
	// subprocess evidence, where stderr must not depend on the driving agent.
	if !hintsEnabled() {
		return
	}
	agent, ok := coreskills.DetectAgent()
	if !ok {
		return
	}
	cwd, err := os.Getwd()
	if err != nil {
		return
	}
	root := cwd
	for d := cwd; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			root = d
			break
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	hints := hintsDir()
	if hints == "" {
		return
	}
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(root)))[:16]
	mark := filepath.Join(hints, sum)
	if _, err := os.Stat(mark); err == nil {
		return // this repo was evaluated before (hinted, or already configured)
	}
	configured := false
	for _, marker := range []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md", ".claude", ".agents", ".cursor", ".goosehints", filepath.Join(".github", "copilot-instructions.md")} {
		if _, err := os.Stat(filepath.Join(root, marker)); err == nil {
			configured = true // the repo already speaks agent — no hint
			break
		}
	}
	if !configured {
		fmt.Fprintf(os.Stderr, "bashy: %s detected, and this repo has no agent config — bashy is an agentic shell with a built-in guide: `bashy skill show bashy` (install for your agent: `bashy skill export bashy --user`; this hint shows once per repo)\n", agent)
	}
	if err := os.MkdirAll(filepath.Dir(mark), 0o755); err == nil {
		_ = os.WriteFile(mark, []byte(root+"\n"), 0o644)
	}
}

// bashySelfPath is the bashy executable that shims and re-entries run
// (`git() { command <self> git "$@"; }`). It is the running binary only when
// that binary IS bashy: when bashy is embedded as a library (ycode's harness
// session, pkg/runner) os.Executable() is the host, and re-entering the host's
// CLI would hand bashy verbs to a different program. Order: an explicit
// BASHY_SELF from the embedder; the running executable when it is bashy (or a
// Go test binary, which stands in for it in this package's tests); bashy on
// PATH; else the bare name, so a missing bashy fails loudly instead of
// silently re-entering the host.
// isolationSentinel marks a process that inherited an isolated home. It is
// inherited across the package's `<self> -test.run=^TestXHelper$` re-execs, so
// those children do not allocate (and then, via os.Exit, leak) a second /tmp
// isolation dir. Defined in shipped code so bashySelfPath's test guard
// compiles outside `go test`.
const isolationSentinel = "BASHY_AGENTOS_TEST_ISOLATED"

// RunningAsBashy is set by cmd/bashy: the running executable is a bashy
// build under any file name, so os.Executable() is the right self path.
var RunningAsBashy bool

func bashySelfPath() string {
	if self := strings.TrimSpace(os.Getenv("BASHY_SELF")); self != "" {
		return self
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		if len(os.Args) > 0 && os.Args[0] != "" {
			exe = os.Args[0]
		}
	}
	// In any test run never fall back to the installed bashy on PATH.
	// A `go test -c` binary renamed without the `.test` suffix would
	// otherwise resolve to the owner's installed bashy and start its
	// services (observed 29 Dec: `bashy app serve` + `bashy mcp serve`
	// stole ports 22749/22750). Detect tests via the standard
	// testing.Testing flag and via the isolation marker set in TestMain
	// (inherited by helper re-execs). BASHY_SELF above already covers
	// the explicit marker set in TestMain.
	if testing.Testing() || strings.TrimSpace(os.Getenv(isolationSentinel)) != "" {
		if exe != "" {
			return exe
		}
		return filepath.Join(os.TempDir(), "bashy-test-binary-missing")
	}
	if exe != "" && (RunningAsBashy || isBashyExecutable(exe) || strings.HasSuffix(strings.TrimSuffix(filepath.Base(exe), ".exe"), ".test")) {
		return exe
	}
	if path, err := exec.LookPath("bashy"); err == nil {
		return path
	}
	return "bashy"
}

func isBashyExecutable(path string) bool {
	switch strings.TrimSuffix(strings.ToLower(filepath.Base(path)), ".exe") {
	case "bashy", "bashy.real":
		return true
	}
	return false
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func newBusFrontDoorCmd(name string) (*cobra.Command, string, bool) {
	wireMessageBoard()
	switch name {
	case "mb", "messages":
		cmd := bus.NewMessageBoardCmdWithSprintResolver(weave.ResolveSprintScopeByHandle)
		wrapAuthoredClaimErrors(cmd)
		return cmd, "mb", true
	case "inbox":
		return newUnifiedInboxCmd(), "inbox", true
	case "notify":
		cmd := bus.NewNotifyCmd()
		membernotify.Mount(cmd, bashySelfPath())
		wrapAuthoredClaimErrors(cmd)
		return cmd, "notify", true
	case "prefs":
		return newPrefsFrontDoorCmd(), "prefs", true
	case "standing":
		return standing.NewCmd(), "standing", true
	case "feed":
		return feed.NewCmd(), "feed", true
	case "instance":
		return instance.NewCmd(nil), "instance", true
	default:
		return nil, "", false
	}
}

// wrapAuthoredClaimErrors enhances "no matching live session claim" refusals
// with the conflicting holder and how to take the claim, so an attended
// session that is refused knows whether a foreman or another session holds
// the seat. When a live foreign holder exists the peek does not hijack;
// the operator must take the seat explicitly.
func wrapAuthoredClaimErrors(cmd *cobra.Command) {
	for _, sub := range cmd.Commands() {
		orig := sub.RunE
		if orig == nil {
			continue
		}
		sub.RunE = func(c *cobra.Command, args []string) error {
			err := orig(c, args)
			if err == nil || !strings.Contains(err.Error(), "no matching live session claim") {
				return err
			}
			as, _ := c.Flags().GetString("as")
			if strings.TrimSpace(as) == "" {
				as, _ = c.Flags().GetString("from")
			}
			// Try to resolve canonical name for holder lookup.
			holderDetail := ""
			holderMode := ""
			holderPID := 0
			if canon := strings.TrimSpace(as); canon != "" {
				claimIDs := []string{room.AgentClaimID(canon), canon}
				if id, ok := bus.ExplicitInstanceID(canon); ok {
					claimIDs = append([]string{"instance:" + id}, claimIDs...)
				} else if inst, found, _ := bus.ResolveLiveInstanceByLabel(canon); found {
					claimIDs = append([]string{inst.ClaimID()}, claimIDs...)
				}
				for _, cid := range claimIDs {
					if card, live, ferr := room.Find(cid); ferr == nil && live {
						mode := strings.TrimSpace(card.Mode)
						if mode == "" {
							mode = "unknown"
						}
						holderMode = mode
						owner := card.OwnerPID
						if owner == 0 {
							owner = card.PID
						}
						holderPID = owner
						holderDetail = fmt.Sprintf(" holder: pid %d, mode %q, task %q, cwd %q, session %q", owner, mode, strings.TrimSpace(card.Task), strings.TrimSpace(card.Cwd), card.SessionClaim)
						break
					}
				}
			}
			if holderPID != 0 && holderMode != "" {
				return fmt.Errorf("%w; seat %q is held live by %s pid %d in another session;%s take it with `bashy sprint take` / ask that session to release it, or run `bashy inbox --as %s --peek` in the SAME session only when the seat is stale or you already hold it", err, as, holderMode, holderPID, holderDetail+";", as)
			}
			return fmt.Errorf("%w; establish or refresh ownership in the SAME session (run `bashy inbox --as %s --peek`, `bashy inbox --as %s --watch`, or export BASHY_AGENT=%s when unclaimed)", err, as, as, as)
		}
	}
	// Also wrap the parent command itself (e.g. `bashy mb --as X` read)
	if cmd.RunE != nil {
		orig := cmd.RunE
		cmd.RunE = func(c *cobra.Command, args []string) error {
			err := orig(c, args)
			if err == nil || !strings.Contains(err.Error(), "no matching live session claim") {
				return err
			}
			return err
		}
	}
}

// wireMeet connects every host-owned meet seam in one place. Keeping these
// assignments together makes the wiring itself testable: package-level tests
// in meet prove each callback's mechanism, while agentos tests prove the
// shipped bashy front door actually installs them.
func wireMeet() {
	meet.StartPermanentRole = startMeetPermanentRole
	meet.SwitchPermanentRole = switchMeetPermanentRole
	if h := newExecStewardHost(); h != nil {
		meet.StewardHost = h
	}
	meet.StartRoomSecretary = activateMeetRoomSecretary
	meet.ValidateRoomSecretary = validateMeetRoomSecretary
	meet.Notify = notifyMeetInvitation
	meet.FetchMB = fetchMeetMessageBoardPosts
	meet.PostMB = postMeetMessageBoardPost
}

// wireWebConsole connects every seam the `bashy app` console needs, because it
// serves OTHER verbs' surfaces in its own process and therefore has to install
// their host wiring itself.
//
// It exists as a named function so the set is testable. The console's own
// wiring is exactly the kind that fails silently: with the board seams
// unconnected, `bus.ResolveSendTarget` cannot canonicalize a name through the
// fleet catalog and quietly falls through to reader/person — so a post sent
// from the browser reports success while addressing a name the CLI would have
// resolved differently. Nothing crashes and nothing logs.
func wireWebConsole() {
	wireMeet() // the Relay app is pkg/meet mounted in-process
	// pkg/bus read and posted in-process. This one call serves TWO apps —
	// Messages and Inbox — and the Inbox panel depends on the same fleet seams:
	// with FleetNames nil its roster silently loses every catalog agent and
	// shows only names the timeline happens to mention, which looks like a
	// quiet fleet rather than a missing hook.
	wireMessageBoard()
	webconsole.WaitNotice = membernotify.WaitNotice()
}

// Dispatch handles AgentOS front-door subcommands that are not shell scripts —
// `bashy weave …` (the multi-agent workspace orchestrator), `bashy otel …`
// (the all-in-one observability stack), `bashy secret …`
// (managed API keys/tokens for the shell), `bashy dag …` (the
// agent-first markdown DAG task runner), and `bashy podman …` (a transparent
// shell-out to an installed podman). It is wired into the shell
// core via cli.AgentOSDispatch and runs before any bash flag parsing, since the
// subcommands carry their own flags. It os.Exit()s when it handles the
// invocation and returns otherwise.
type frontDoorExit int

var frontDoorObserving atomic.Bool

// Dispatch runs front-door commands through the observing portion of the
// ExecHandler chain. The terminal handler is still the existing dispatcher;
// the private exit signal only delays process exit until observers have seen
// the real status.
func Dispatch() {
	// The conductor owns this protocol. Common options inside the literal argv
	// must never be consumed by shaped or formatted front-door dispatch.
	if len(os.Args) > 2 && os.Args[1] == "gateway" && (os.Args[2] == "run" || os.Args[2] == "plan") {
		os.Exit(dispatchGateway(context.Background(), os.Args[2:], os.Stdout, os.Stderr))
	}
	// Ollama v0.21.2 starts its inference subprocess by re-executing
	// os.Executable() with argv[1] == "runner". Handle that protocol before
	// shell/front-door dispatch so it reaches only the runner embedded in this
	// signed Bashy build.
	if len(os.Args) > 1 && os.Args[1] == "runner" {
		dispatchExit(dispatchEmbeddedOllamaRunner(os.Args[2:]))
	}
	if len(os.Args) < 2 || os.Args[1] != "upkeep" && os.Args[1] != "self" {
		if err := activateBashy(context.Background()); err != nil {
			fmt.Fprintln(os.Stderr, "bashy upkeep:", err)
		}
	}
	if code, handled := maybeRunShapedBashy(os.Args); handled {
		dispatchExit(code)
	}
	// A fence never resolves its tool from PATH (Sprint 213): the island
	// tool resolver is installed before anything can plan an island — the
	// interp runner, the Go front end behind `transpile`, `check --prepare`.
	installIslandToolResolver()
	installFenceSeams()
	if len(os.Args) < 2 || !isFrontDoorInvocation(os.Args[1]) {
		dispatch()
		return
	}
	// Front-door verbs only: the plain shell paths above never reach this.
	maybeUpdateReminder(os.Args, os.Stderr, time.Now())

	h := interp.ExecHandlerFunc(func(ctx context.Context, args []string) (err error) {
		defer func() {
			if v := recover(); v != nil {
				if code, ok := v.(frontDoorExit); ok {
					if code != 0 {
						err = interp.ExitStatus(code)
					}
					return
				}
				verb := ""
				if len(args) > 0 {
					verb = args[0]
				}
				captureFrontDoorPanic(verb, v)
				panic(v)
			}
		}()
		dispatchWithContext(ctx)
		return nil
	})
	_, dispatchGwCap, _ := gatewayCapOption(nil)
	mws := observingExecMiddlewares(dispatchGwCap)
	if os.Args[1] != "autopilot" {
		session, levelErr := autopilotEnvironment(nil)
		if levelErr != nil {
			fmt.Fprintln(os.Stderr, levelErr)
			os.Exit(2)
		}
		if session != nil {
			mws = append([]func(interp.ExecHandlerFunc) interp.ExecHandlerFunc{session.middleware}, mws...)
		}
	}

	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	frontDoorObserving.Store(true)
	err := h(context.Background(), os.Args[1:])
	frontDoorObserving.Store(false)
	status, _ := exitStatusOf(err)
	// A verb reports its own result; only a script takes the status of a limit.
	scriptLimitStops.n.Store(0)
	scriptChecks.fail()
	cli.AgentOSShutdown()
	os.Exit(status)
}

func captureFrontDoorPanic(verb string, value any) {
	var pcs [4]uintptr
	// Skip Callers, this function, the recovery defer, and runtime.gopanic.
	n := runtime.Callers(4, pcs[:])
	cause := panicStackSignature(value, pcs[:n])
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = recover() }()
		// Suppress the first-record notice and leave stderr to the runtime.
		feedback.Capture(nil, verb, nil, 2, "panic", cause)
	}()
	// Capture already skips a busy outbox lock. Bound the wait for local I/O too.
	timer := time.NewTimer(100 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
}

func panicStackSignature(value any, pcs []uintptr) string {
	typ := reflect.TypeOf(value)
	var signature strings.Builder
	for typ.Name() == "" && typ.Kind() == reflect.Pointer {
		signature.WriteByte('*')
		typ = typ.Elem()
	}
	if typ.Name() != "" {
		name, _, _ := strings.Cut(typ.String(), "[")
		signature.WriteString(name)
	} else {
		// Unnamed types can include arbitrary struct tags in their spelling.
		signature.WriteString(typ.Kind().String())
	}
	frames := runtime.CallersFrames(pcs)
	for {
		frame, more := frames.Next()
		if frame.Function != "" {
			signature.WriteByte(' ')
			signature.WriteString(frame.Function[strings.LastIndexByte(frame.Function, '/')+1:])
		}
		if !more {
			break
		}
	}
	return signature.String()
}

func dispatchExit(code int) {
	if !frontDoorObserving.Load() {
		os.Exit(code)
	}
	panic(frontDoorExit(code))
}

// runWeaveDispatch mounts the per-repo weave runner and runs it.
//
// Same host contract as runSprintDispatch below, and for the same reason: the
// weave tree sets SilenceErrors throughout, so collapsing Execute()'s error to
// `exit 1` discarded BOTH halves of what weave.IsStructuredExit/ExitCode exist
// to tell a host — whether anything was printed, and which stable
// weavecli.Exit* code the subverb chose. bashy does not replace or add any RunE
// here (configureWeaveResourceAdmission only installs hooks), so yoke's three
// reporters still cover the whole tree and the print below is the backstop for
// an error none of them saw rather than the common path.
func runWeaveDispatch(args []string, stdout, stderr io.Writer) int {
	cmd := weave.NewWeaveCmd()
	configureWeaveResourceAdmission(cmd)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	setCobraArgs(cmd, args)
	err := cmd.Execute()
	if err == nil {
		return 0
	}
	if !weave.IsStructuredExit(err) {
		fmt.Fprintf(stderr, "bashy weave: %v\n", err)
	}
	return weave.ExitCode(err)
}

// runSprintDispatch mounts the sprint board and runs it.
//
// The error classification is the host half of the contract weave.IsStructuredExit
// documents, and it is load-bearing. Every command in the sprint tree sets
// SilenceErrors so a subverb's own envelope is never double-printed; mapping
// Execute()'s error straight to `exit 1`, as this used to, therefore produced a
// non-zero exit with ZERO bytes on both streams for anything the tree did not
// report itself. Two sprints lost time to it (todos 4a18c41ef997, 491a03436cbb).
//
// So: a structured exit was already printed by the subverb and carries its own
// stable code — stay silent and use it. Anything else reached here unprinted and
// the host MUST surface it. sprint_errors.go now reports bashy's own additions
// before they get this far, which leaves this branch for a genuinely unhandled
// error rather than for the common case.
func runSprintDispatch(args []string, stdout, stderr io.Writer) int {
	cmd := newSprintCmd()
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	setCobraArgs(cmd, args)
	err := cmd.Execute()
	if err == nil {
		return 0
	}
	if code, reported := sprintErrorReported(err); reported {
		return code
	}
	if weave.IsStructuredExit(err) {
		return weave.ExitCode(err)
	}
	fmt.Fprintf(stderr, "bashy sprint: %v\n", err)
	return weave.ExitCode(err)
}

func isFrontDoorInvocation(name string) bool {
	if name == "remote" || name == "autopilot" {
		return true
	}
	if name == "" || name[0] == '-' || name[0] == '+' || strings.ContainsRune(name, os.PathSeparator) || strings.ContainsRune(name, '/') {
		return false
	}
	if isMissingCommandToken(name) {
		return true
	}
	if _, ok := atlas.Lookup(name); ok {
		return true
	}
	if _, ok := registeredLookup(name); ok {
		return true
	}
	_, core, verbs := commandsCatalog()
	for _, names := range [][]string{
		core,
		verbs,
		hiddenVerbsCatalog(),
		skills.Names(),
		skills.CommandNames(),
		{"help", "serve", "steward", "conductor", "jobs", "fg", "bg", "kill"},
	} {
		for _, known := range names {
			if name == known {
				return true
			}
		}
	}
	// `bashy <tool>`: a registered agent CLI as a steerable session. Checked
	// last so every static surface keeps precedence (`bashy ycode` never
	// reaches here — its own front-door case owns it).
	return isToolShortcutName(name)
}

func dispatch() {
	dispatchWithContext(context.Background())
}

// dispatchWithContext preserves the observing middleware carrier through Cobra.
func dispatchWithContext(ctx context.Context) {
	if len(os.Args) < 2 {
		if restrictedParticipantActive() {
			fmt.Fprintln(os.Stderr, "bashy: interactive or unprofiled shell launch inside a restricted profile participant is denied")
			dispatchExit(2)
		}
		return
	}
	if restrictedParticipantActive() && !isAllowedRestrictedParticipantRelay(os.Args[1:]) {
		fmt.Fprintf(os.Stderr, "bashy %s: nested command execution inside a restricted profile participant is denied\n", os.Args[1])
		dispatchExit(2)
	}
	// The judge owns every argument, including help and common-looking flags.
	if os.Args[1] == "conform" {
		dispatchExit(runConform(os.Args[2:], os.Stdout, os.Stderr))
	}
	if code, handled := dispatchFormattedHelp(os.Args[1:]); handled {
		dispatchExit(code)
	}
	// Adapter flags suppress repeated hints. They cannot establish a speaker
	// or exempt a coordination command from attribution.
	if code, refused := agentIdentityGate(os.Args[1:], os.Stderr); refused {
		dispatchExit(code)
	}
	if os.Getenv(adapterExecEnv) != "1" && os.Getenv(adapterInprocEnv) != "1" {
		maybeAdvertiseSkillHint()
		maybeHintUnreadMail(os.Args[1:])
	}
	// L2.5 (orchestrator channel): freshly created weave workspaces are
	// bashy-owned space-time — stock each with the agent skill surface
	// before any agent brand launches. $BASHY_WEAVE_SKILLS extends the
	// set (comma-separated) or disables it (0/none/off).
	weave.ProvisionWorkspace = func(workspace string, stderr io.Writer) {
		names := []string{"bashy"}
		switch v := os.Getenv("BASHY_WEAVE_SKILLS"); v {
		case "0", "none", "off":
			return
		case "":
		default:
			for _, n := range strings.Split(v, ",") {
				if n = strings.TrimSpace(n); n != "" && n != "bashy" {
					names = append(names, n)
				}
			}
		}
		coreskills.Provision(workspace, names, stderr, skillsOptions()...)
	}
	// Warm-session hot path: when $BASHY_SESSION points at a live `bashy serve`
	// listener and this is a simple `bashy -c "…"` invocation, forward it to the
	// warm process (skips the per-call process/package init). A dead or absent
	// session falls through to normal in-process execution — never stranded.
	if exit, handled := session.Route(); handled {
		dispatchExit(exit)
	}
	// The container/LLM engines (`bashy podman`, `bashy ollama`) embed cgo +
	// platform-specific backends (podman's btrfs/devmapper drivers, ollama's
	// Apple MLX) and only build on unix hosts — they are split into a
	// platform-tagged dispatchEngine so the rest of AgentOS (shell, git, dag,
	// weave, the binmgr-managed externals) cross-compiles to Windows.
	if os.Args[1] == "ollama" && isDoorServe(os.Args[2:]) {
		if code := guardOllama(os.Args[2:]); code != 0 {
			dispatchExit(code)
		}
		dispatchExit(runOllamaDoor(os.Args[3:]))
	}
	// `bashy ollama status [--json]` is bashy's own read-only probe of the
	// managed engine (bashy-ollama-status-v1): it never provisions, launches
	// or contacts ollama, so it is safe where the passthrough is not.
	if os.Args[1] == "ollama" && len(os.Args) > 2 && os.Args[2] == "status" {
		dispatchExit(runOllamaStatus(os.Args[3:]))
	}
	// A pull the genie recipe asks for is bound by the front door's policy
	// and the model store's free disk (genie_pull.go); the user's own
	// `bashy ollama pull` carries no policy and is untouched.
	if os.Args[1] == "ollama" {
		if code := genieGuardOllamaPull(os.Args[2:], os.Stderr); code != 0 {
			dispatchExit(code)
		}
	}
	dispatchEngine(os.Args[1])
	// The observability stack (`bashy otel`) compiles in the OpenTelemetry
	// Collector + VictoriaMetrics/Logs + Jaeger + Perses + k8s/aws SDKs (~193 MB,
	// 60% of the binary). It is a host-only service, not a worker need, so it is
	// excluded from the default lean build and gated behind dispatchObs: present
	// only under `-tags bashy_obs`; the default stub points the user at a host.
	dispatchObs(os.Args[1])
	// `bashy <verb> meta` — the self-description contract, answered from the
	// atlas for any verb that declares a web surface. Narrowly scoped so it
	// cannot steal the word from a verb that takes it as an operand; see
	// dispatchMeta.
	dispatchMeta(os.Args)
	switch os.Args[1] {
	case "yoke":
		dispatchExit(dispatchYoke(ctx, os.Args[2:]))
	case "autopilot":
		if hasProfileAgentArgs(os.Args[2:]) {
			dispatchExit(refuseUnsupportedProfileSurface("autopilot", os.Stderr))
		}
		dispatchExit(runAutopilot(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	case "help":
		dispatchExit(dispatchHelp(os.Args[2:]))
	case "proxy":
		cmd := newProxyCmd()
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			dispatchExit(1)
		}
		dispatchExit(0)
	case "serve":
		dispatchExit(runServe(os.Args[2:], os.Stdout, os.Stderr, session.Serve))
	case "shell":
		for _, arg := range os.Args[2:] {
			if !profileFlag(arg) {
				continue
			}
			if err := runNamedProfile("shell", os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "bashy shell:", err)
				dispatchExit(2)
			}
			dispatchExit(0)
		}
	case "mcp":
		// Agent consumption surface: run the yoke MCP server over stdio
		// so any MCP client can launch `bashy mcp serve` (see mcp.go).
		dispatchExit(dispatchMCP(os.Args[2:]))
	case "out":
		dispatchExit(dispatchOut(os.Args[2:]))
	case "ui":
		dispatchExit(dispatchUI(ctx, os.Args[2:], os.Stdout, os.Stderr))
	case "zig-link":
		// rustc's linker on Windows (ziglink.go): never a user-facing verb.
		dispatchExit(dispatchZigLink(os.Args[2:]))
	case "transpile":
		if len(os.Args) > 2 && (os.Args[2] == "-h" || os.Args[2] == "--help") {
			fmt.Fprint(os.Stdout, `Transpile Bash# or Go source into Go.

Usage:
  bashy transpile [--bashsharp] [--source sh|go] INPUT -o OUTPUT.go [--map MAPFILE]

Flags:
  --bashsharp       Enable Bash# input (alias: --bashpp)
  --source sh|go    Input language (default: sh; .go input selects go)
  -o OUTPUT.go     Generated Go output path
  --map MAPFILE    Write a source map
  --standalone     Generate a standalone program
  --force          Overwrite existing output

Go source also accepts --go-file, --go-test-file, --go-xtest-file,
--go-library, --go-package, --go-import-base, --go-import-path,
--go-test-main, --go-native-unit, and --go-version.
`)
			dispatchExit(0)
		}
		dispatchExit(transpile.Main(transpilePathArgs(os.Args[2:])))
	case "explain":
		dispatchExit(dispatchExplain(os.Args[2:], os.Stdout, os.Stderr))
	case "tmpl":
		dispatchExit(tmpl.Main(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	case "full":
		dispatchExit(dispatchFull(os.Args[2:]))
	case "ycode":
		if hasProfileAgentArgs(os.Args[2:]) {
			dispatchExit(refuseUnsupportedProfileSurface("ycode", os.Stderr))
		}
		dispatchExit(dispatchYcode(os.Args[2:]))
	case "genie":
		if hasProfileAgentArgs(os.Args[2:]) {
			dispatchExit(refuseUnsupportedProfileSurface("genie", os.Stderr))
		}
		// The local-model SWE agent's front door (genie.go): find or build
		// the genie bundle and run its solve recipe.
		dispatchExit(dispatchGenie(os.Args[2:]))
	case "contain":
		// OS-enforced network isolation for one command (contain.go); the
		// wrapper form of @contain(net: "deny").
		dispatchExit(dispatchContain(os.Args[2:]))
	case "limit":
		// Resource limits for one command's process tree (limit.go); the
		// wrapper form of @limit(memory:, pids:, disk:).
		dispatchExit(dispatchLimit(os.Args[2:]))
	case "awd":
		// Run one command in another directory and return (the `awd` builtin
		// from the front door) — the one directory mechanism, so verbs never
		// grow a -C/-D flag of their own.
		dispatchExit(dispatchAwd(os.Args[2:]))
	case "agentic":
		dispatchExit(dispatchAgentic(os.Args[2:]))
	case "weave":
		if hasProfileAgentArgs(os.Args[2:]) {
			dispatchExit(refuseUnsupportedProfileSurface("weave", os.Stderr))
		}
		dispatchExit(runCommandAdapter("yoke", "weave", os.Args[1], os.Args[2:]))
	case "sprint":
		dispatchExit(dispatchSprint(os.Args[1], os.Args[2:]))
	case "llm", "share", "adapt", "adapter", "infra", "token", "fleet",
		"satellite", "member", "profile", "contacts", "group", "superadmin", "desktop", "journey",
		"suite", "reproduce", "paired-host", "offer", "files", "handoff", "resume":
		folder, entry, _ := lookupAdaptedVerb(os.Args[1])
		dispatchExit(runCommandAdapter(folder, entry, os.Args[1], os.Args[2:]))
	case "resource", "resources":
		// `temp` is bashy's own subcommand (the steward temp-prune report);
		// the yoke adapter does not carry it.
		if shouldRunOfflineOrInproc(os.Args[2:]) || (len(os.Args) > 2 && os.Args[2] == "temp") {
			clearAdapterTrampolineEnv()
			rcmd := newBashyResourcesCmd()
			setCobraArgs(rcmd, os.Args[2:])
			if err := rcmd.Execute(); err != nil {
				fmt.Fprintln(os.Stderr, "bashy resource:", err)
				dispatchExit(1)
			}
			dispatchExit(0)
		}
		dispatchExit(runCommandAdapter("yoke", "resource", os.Args[1], os.Args[2:]))
	case "claim":
		cmd := coord.NewClaimCmd(func() []string {
			cwd, err := os.Getwd()
			if err != nil {
				return nil
			}
			return handoff.ProjectRoots(projectRootOf(cwd))
		})
		// `claim who` composes the four stores that already know who is working
		// here; it belongs under claim because that is where an agent asks.
		cmd.AddCommand(newClaimWhoCmd())
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			if !cmd.SilenceErrors { // else it is said already
				fmt.Fprintln(os.Stderr, "bashy claim:", err)
			}
			var status interface{ ExitCode() int }
			if errors.As(err, &status) && status.ExitCode() > 0 {
				dispatchExit(status.ExitCode())
			}
			dispatchExit(1)
		}
		dispatchExit(0)
	case "lexicon":
		// The project's jargon, PROJECTED from the registries that already define it.
		// A user says "handoff this to codex": neither word means what the dictionary
		// says -- handoff is a bashy verb, and codex is an agent binding ON THIS HOST
		// (a CLI tool plus a bound model), which denotes something else on another
		// machine.
		//
		// It stores NOTHING. Verbs come from the Command Atlas, bindings from the
		// fleet registry. Only two things are hand-written, because a machine cannot
		// infer them: what the team actually SAYS, and the precedence rule. The
		// moment this starts storing vocabulary rather than projecting it, it has
		// become the hand-written glossary that always goes stale.
		lcmd := newLexiconCmd()
		setCobraArgs(lcmd, os.Args[2:])
		if err := lcmd.Execute(); err != nil {
			fmt.Fprintln(os.Stderr, "bashy lexicon:", err)
			dispatchExit(1)
		}
		dispatchExit(0)
	case "refer", "open":
		if err := recordLink(os.Args[1:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "bashy", os.Args[1], err)
			dispatchExit(1)
		}
		dispatchExit(0)
	case "define":
		// The one question an agent actually asks, at top level rather than
		// buried under `lexicon` — burying it costs more than the namespace is
		// worth, and an agentic tool reaches for the shortest name that works.
		//
		// Answers from the projected registries (verbs, agent bindings, skills)
		// AND this host's system inventory (env var names, local commands, path
		// segments), falling back to classifying a term by SHAPE when nothing
		// declared it. A term that looks like a credential is classified but
		// never echoed: repeating a key into a terminal or an agent transcript
		// is how it ends up somewhere permanent.
		dcmd := newDefineCmd()
		setCobraArgs(dcmd, os.Args[2:])
		if err := dcmd.Execute(); err != nil {
			fmt.Fprintln(os.Stderr, "bashy define:", err)
			dispatchExit(1)
		}
		dispatchExit(0)
	case "feedback":
		cmd := feedback.NewFeedbackCmd()
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			dispatchExit(1)
		}
		dispatchExit(0)
	case "todo", "issue":
		dispatchExit(dispatchTodo(os.Args[1], os.Args[2:]))
	case "steward":
		// Role namespace (front door for the steward role): bare `steward` and
		// `steward skill` print the existing steward operating skill; `steward
		// dashboard` mounts the same read-only machine-global console as `board`.
		// Wire the role-room seam. pkg/steward cannot import meetroom itself —
		// it sits in the cross-OS build canary that meet's transitive shell
		// interpreter cannot satisfy — so the host, which already links meet,
		// supplies the transport. Same shape as lexicon.RecordDiscovery: one
		// narrow path between two packages that must not import each other.
		steward.OpenRoom = meetroom.Assume
		steward.CloseRoom = meetroom.Release

		renderStewardSkill := func(w io.Writer) error {
			// THE SEAT FIRST, THEN THE MANUAL. An agent arriving on a host asks
			// "is anybody already stewarding this machine" before it asks "how
			// do I steward" — and the answer changes what it should do next.
			// Printing only the skill answered the second question while
			// burying the first, which was reachable only by knowing to type
			// `steward status`.
			//
			// A failure to read the seat is reported, not swallowed: silence
			// there would read as "no steward", which is the one wrong answer
			// that gets someone to seize a seat somebody else is holding.
			if err := steward.SeatSummary(w, ""); err != nil {
				fmt.Fprintf(w, "seat: cannot read (%v)\n\n", err)
			}
			sc := coreskills.NewSkillsCmd(skillsOptions()...)
			disableCobraCompletion(sc)
			sc.SetArgs([]string{"show", "steward"})
			sc.SetOut(w)
			return sc.Execute()
		}
		scmd := board.NewStewardCommand(renderStewardSkill, nil)
		// MOUNT THE SEAT LIFECYCLE. Without this the role's front door offered
		// only its manual and a dashboard: `claim`, `takeover` and `release`
		// — the verbs that actually move the seat — were unreachable from
		// bashy, so every instruction naming them was pointing at a command
		// that did not exist. A front door that describes a role it cannot let
		// you assume is worse than none.
		ystew := steward.NewStewardCmd()
		// Its PERSISTENT flags (--json, --dir) come too. The subcommands read
		// them through the root they were built under; lifting only the
		// subcommands dropped them, so the documented
		// `steward authorize --json` was refused by the front door.
		scmd.PersistentFlags().AddFlagSet(ystew.PersistentFlags())
		for _, sub := range ystew.Commands() {
			scmd.AddCommand(sub)
		}
		// RUNNING the seat, as opposed to recording it. Everything above reads
		// or writes the journal; nothing above puts an agent on the host. See
		// internal/agentos/steward.go.
		scmd.AddCommand(newStewardDutiesCmd(), newStewardStartCmd(), newStewardStopCmd(), newStewardSwitchCmd(), newStewardInboundCmd(), newStewardWindowCmd())
		setCobraArgs(scmd, os.Args[2:])
		if err := scmd.Execute(); err != nil {
			fmt.Fprintln(os.Stderr, "bashy steward:", err)
			dispatchExit(1)
		}
		dispatchExit(0)
	case "conductor":
		// Role namespace: bare `conductor` and `conductor skill` print the
		// conductor operating skill; `conductor dashboard` mounts the board.
		renderConductorSkill := func(w io.Writer) error {
			sc := coreskills.NewSkillsCmd(skillsOptions()...)
			disableCobraCompletion(sc)
			sc.SetArgs([]string{"show", "conductor"})
			sc.SetOut(w)
			return sc.Execute()
		}
		ccmd := board.NewConductorCommand(renderConductorSkill, nil)
		setCobraArgs(ccmd, os.Args[2:])
		if err := ccmd.Execute(); err != nil {
			fmt.Fprintln(os.Stderr, "bashy conductor:", err)
			dispatchExit(1)
		}
		dispatchExit(0)
	case "pair", "judge", "gate":
		dispatchExit(runCommandAdapter("yoke", os.Args[1], os.Args[1], os.Args[2:]))
	case "fix":
		dispatchExit(runExternalCobra(newFixCmd(), os.Args[2:]))
	case "chat", "invoke":
		if hasProfileAgentArgs(os.Args[2:]) {
			dispatchExit(runProfileChat(os.Args[1], os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
		}
		if len(os.Args) > 2 && (os.Args[2] == "hello" || os.Args[2] == "introduce" || os.Args[2] == "read") {
			dispatchExit(runChatCmd(os.Args[2:], os.Stdout, os.Stderr))
		}
		dispatchExit(runCommandAdapter("yoke", "chat", os.Args[1], os.Args[2:]))
	case "coach", "delegate":
		if os.Args[1] == "delegate" && hasProfileAgentArgs(os.Args[2:]) {
			dispatchExit(runProfileDelegate(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
		}
		if os.Args[1] == "coach" && hasProfileAgentArgs(os.Args[2:]) {
			dispatchExit(refuseUnsupportedProfileSurface("coach", os.Stderr))
		}
		dispatchExit(runCommandAdapter("yoke", os.Args[1], os.Args[1], os.Args[2:]))
	case "foreman":
		if hasProfileAgentArgs(os.Args[2:]) {
			dispatchExit(refuseUnsupportedProfileSurface("foreman", os.Stderr))
		}
		dispatchExit(runCommandAdapter("yoke", "foreman", os.Args[1], os.Args[2:]))
	case "meet":
		if hasProfileAgentArgs(os.Args[2:]) {
			dispatchExit(refuseUnsupportedProfileSurface("meet", os.Stderr))
		}
		// Multi-participant deliberation session (agentic CLIs + a human take
		// turns; a notes-only secretary keeps the minutes): the standalone
		// yoke/meet adapter, which carries its own copy of the steward
		// activation hooks.
		dispatchExit(runCommandAdapter("yoke", "meet", os.Args[1], os.Args[2:]))
	case "director":
		if hasProfileAgentArgs(os.Args[2:]) {
			dispatchExit(refuseUnsupportedProfileSurface("director", os.Stderr))
		}
		args := append([]string{"director"}, os.Args[2:]...)
		dispatchExit(runCommandAdapter("yoke", "meet", os.Args[1], args))
	case "directory":
		cmd := newDirectoryCmd()
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			fmt.Fprintln(os.Stderr, "bashy directory:", err)
			dispatchExit(1)
		}
		dispatchExit(0)
	case "app":
		// The app launcher: ONE local surface with a start page of tiles and every
		// other bashy web surface deep-linked beneath it — the shape
		// dhnt/docs/agent-interaction-surfaces-design.md settled on, where a
		// verb's --web-ui is a MODIFIER that deep-links in here rather than
		// standing up another server ("five unrelated tiles is not bashy on the
		// web: one nav, one auth, one design system").
		//
		// The tile list is not hardcoded: a verb declares a browser UI by
		// carrying an atlas.WebSurface, and `bashy commands --view web` renders
		// the same data in the terminal.
		//
		// Named for the macOS register (Apps / Terminal / Files). outpost serves
		// an unrelated GET /apps — same word, different namespace.
		wireWebConsole()
		cmd := webconsole.NewAppsCmd()
		cmd.AddCommand(newAppRefreshBaseCmd(), newAppRefreshFileCmd())
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			fmt.Fprintln(os.Stderr, "bashy app:", err)
			dispatchExit(1)
		}
		dispatchExit(0)
	case "supervisord":
		// The service monitor (Sprint 418 S16): restart with bounded backoff,
		// forward TERM/INT to each unit's group, reap orphans as PID 1. The
		// Sprint 218 `DAG.md TARGET` form is refused (S19). Not a shim: a
		// host's own supervisord (the Python one) must keep resolving bare.
		dispatchExit(dispatchSupervisord(os.Args[2:]))
	case "service":
		// Service units (Sprint 418): the declarations and desired state
		// (yoke fleet.NewServiceCmd) plus the runtime verbs over the
		// running `bashy supervisord` monitor. Direct-only: bare `service`
		// is the host's SysV/BSD service(8).
		dispatchExit(dispatchServiceContext(ctx, os.Args[2:]))
	case "supervise", "capability":
		dispatchExit(runCommandAdapter("yoke", os.Args[1], os.Args[1], os.Args[2:]))
	case "ping":
		// The front door to the board, and to the classic command. Arity picks:
		// no args reads, a target plus a message posts, a bare target is handed
		// to the system ping.
		//
		// MUST NOT be added to Preamble()'s bare-name shims. `bashy ping` is
		// front-door dispatch; bare `ping` in a bashy shell has to keep
		// resolving to /sbin/ping through the ExecHandler, or a drop-in shell
		// silently changes what a 40-year-old command means. It joins the
		// never-shimmed class with `time` and `kill`.
		wireMessageBoard()
		cmd := bus.NewPingCmd()
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			fmt.Fprintln(os.Stderr, "bashy ping:", err)
			dispatchExit(1)
		}
		dispatchExit(0)
	case "mb", "messages":
		// Messaging is where a native agent session gets its ad hoc identity;
		// set here too for an adapter that runs in this process.
		bus.AdHocIdentity = true
		dispatchExit(runCommandAdapter("yoke", "mb", os.Args[1], os.Args[2:]))
	case "inbox":
		bus.AdHocIdentity = true
		dispatchExit(runCommandAdapter("yoke", "inbox", os.Args[1], os.Args[2:]))
	case "notify", "prefs", "instance", "feed", "standing":
		// The host communication front doors all share pkg/bus's fleet seams:
		// identity, role/name resolution, and fleet selection. Mounting the
		// command without this wire-up makes the feature look present while
		// answering addressing questions with empty defaults.
		cmd, label, ok := newBusFrontDoorCmd(os.Args[1])
		if !ok {
			return
		}
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			if !inboxSilentExit(err) {
				fmt.Fprintf(os.Stderr, "bashy %s: %v\n", label, err)
			}
			dispatchExit(inboxCommandExitCode(err))
		}
		dispatchExit(0)
	case "stats", "leaderboard", "sdlc", "web":
		if os.Args[1] == "stats" && len(os.Args) > 2 && (os.Args[2] == "history" || os.Args[2] == "history-export") {
			cmd := yokestats.NewCmd()
			setCobraArgs(cmd, os.Args[2:])
			if err := cmd.Execute(); err != nil {
				fmt.Fprintln(os.Stderr, "bashy stats:", err)
				dispatchExit(1)
			}
			dispatchExit(0)
		}
		dispatchExit(runCommandAdapter("yoke", os.Args[1], os.Args[1], os.Args[2:]))
	case "search":
		cmd := newProviderSearchCmd()
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			dispatchExit(1)
		}
		dispatchExit(0)
	case "sota", "account", "secret", "secrets":
		folder, entry, _ := lookupAdaptedVerb(os.Args[1])
		dispatchExit(runCommandAdapter(folder, entry, os.Args[1], os.Args[2:]))
	case "bus":
		// The agent notification bus — the PUSH half of how agents coordinate,
		// where `bashy kb` is the durable PULL half. `bus publish` appends an
		// addressed notification to the host room timeline; `bus watch` follows
		// it, or drains what this subscriber has not seen.
		// The catalog seam for `bus subscriptions --reconcile`. pkg/bus must not
		// import pkg/fleet — the bus is transport, the roster is policy — so the
		// host supplies the names, exactly as it does for steward.OpenRoom.
		wireMessageBoard()
		cmd := bus.NewBusCmd()
		setCobraArgs(cmd, os.Args[2:])
		err := cmd.Execute()
		// bus.Reported means the command already wrote the failure in the form the
		// caller asked for — printing a second, plain-text copy would corrupt the
		// JSON stream it just wrote to stderr.
		if err != nil && !bus.Reported(err) {
			fmt.Fprintln(os.Stderr, "bashy bus:", err)
		}
		dispatchExit(bus.ExitCode(err))
	case "herald", "a2a", "acp", "ask":
		folder, entry, _ := lookupAdaptedVerb(os.Args[1])
		dispatchExit(runCommandAdapter(folder, entry, os.Args[1], os.Args[2:]))
	case "team":
		// The chain of command on this host (Sprint 791): who reports to whom,
		// and the roles an agent may graft under the steward.
		cmd := newTeamCmd()
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			dispatchExit(1)
		}
		dispatchExit(0)
	case "approve":
		cmd := ask.NewApproveCmd()
		cmd.AddCommand(newApproveSrcCmd())
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			var exit *ask.ApprovalExit
			if errors.As(err, &exit) {
				dispatchExit(exit.Code)
			}
			dispatchExit(1)
		}
		dispatchExit(0)
	case "mod":
		if shouldRunOfflineOrInproc(os.Args[2:]) {
			clearAdapterTrampolineEnv()
			mcmd := gomod.NewModCmd()
			setCobraArgs(mcmd, os.Args[2:])
			if err := mcmd.Execute(); err != nil {
				fmt.Fprintln(os.Stderr, "bashy mod:", err)
				dispatchExit(1)
			}
			dispatchExit(0)
		}
		dispatchExit(runCommandAdapter("yoke", "mod", os.Args[1], os.Args[2:]))
	case "dag":
		// The agent-first DAG task runner: markdown-defined targets run as a
		// dependency graph. dag.ExitCodeOf recovers the stable weavecli exit
		// code from the cobra error so agents get a meaningful status.
		dispatchExit(dispatchDag(os.Args[1], os.Args[2:]))
	case "site":
		cmd := newSiteCmd()
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			fmt.Fprintln(os.Stderr, "bashy site:", err)
			dispatchExit(1)
		}
		dispatchExit(0)
	case "skill", "skills":
		// The env-gated skills catalog (coreutils/pkg/skills): `list` shows
		// only skills applicable at this host's space-time coordinate,
		// `probe` prints the coordinate, `show` prints a skill (stdout
		// byte-identical; verdict on stderr), `add`/`verify`/`learn` run
		// the admission gates, `run` executes + attests, `promote`
		// renders the review bundle. Sources: see skillsOptions.
		cmd := coreskills.NewSkillsCmd(skillsOptions()...)
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			fmt.Fprintln(os.Stderr, "bashy skill:", err)
			dispatchExit(coreskills.ExitCode(err))
		}
		dispatchExit(0)
	case "craft":
		// The living skill graph (coreutils/pkg/craft): what running the
		// catalog has TAUGHT this host, as opposed to what the catalog
		// holds. `history` reads back the attestation ledger every
		// `skills run` writes — per skill, or pooled per capability so
		// interchangeable implementations share one track record.
		cmd := craft.NewCraftCmd(craftOptions()...)
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			fmt.Fprintln(os.Stderr, "bashy craft:", err)
			dispatchExit(craft.ExitCode(err))
		}
		dispatchExit(0)
	case "kb":
		// The host-shared knowledge base (yoke/pkg/kb): the collective memory
		// of all agents on this host across all repos. The loop: `search`
		// before a task, `add` when nothing relevant exists, `retro` after.
		// Runs as the standalone yoke/kb adapter, which carries its own
		// recall reader wiring.
		dispatchExit(runCommandAdapter("yoke", "kb", os.Args[1], os.Args[2:]))
	case "tool", "tools", "model", "models", "agent", "agents", "person", "people", "whois":
		// The fleet registry (coreutils/pkg/fleet) and the principal
		// resolver over it (coreutils/pkg/principal). A `tool` is an
		// agentic CLI harness, a `model` an inference backend, an `agent`
		// a named tool:model binding, a `person` a human. Rings merge
		// embedded baseline → shared dirs → org overlay → local store, so
		// an operator's own entry always wins. `whois` resolves any name
		// across all of them — plus hosts — and says how to reach it.
		runFleet(os.Args[1], os.Args[2:])
	case "schedule":
		dispatchExit(runCommandAdapter("yoke", "schedule", os.Args[1], os.Args[2:]))
	case "run":
		// Wrap a command and emit a structured result envelope (bashy-run-v1)
		// bundling exit/signal/duration/cwd + the advisor's hints. Streams live
		// by default (meta trails on stderr); --capture embeds the streams in one
		// stdout record. Returns the command's own exit status.
		dispatchExit(dispatchRun(os.Args[2:]))
	case "dhnt":
		// Portable dhnt.pipeline/v1 and dhnt.run/v1 validation, canonical
		// encoding, worker emission, and fail-closed evidence aggregation.
		dispatchExit(dispatchDhnt(os.Args[2:]))
	case "release":
		// Distribution: turn a .goreleaser.yaml into named, checksummed
		// artifacts. T0 is the local-first half in-process — `release
		// --snapshot` builds, archives, checksums and emits a bashy-release-v1
		// ledger with no network, no credentials and no tag. Stages this tier
		// does not implement are refused BY NAME by the config loader.
		dispatchExit(dispatchRelease(os.Args[2:]))
	case "inspect":
		// Self-inspection — the subject is bashy itself: the resource map, the
		// gate decisions with the signal behind each, and the index of which
		// verb answers every other question. doctor/context/audit are aspects
		// of it (see inspect.go); read-only, offline, model-free by contract.
		dispatchExit(dispatchInspect(os.Args[2:]))
	case "doctor":
		// Environment self-diagnostic: PATH/sh shadowing, a stale bashy on PATH,
		// toolchain + container engine, agent mode, bin cache. Advisory.
		// Hidden alias of `inspect doctor` since 2026-09-12 (same body).
		dispatchExit(dispatchInspect(append([]string{"doctor"}, os.Args[2:]...)))
	case "activity":
		// The shared activity-event contract: subscription and status controls,
		// route explanation, and the recovery fallback. Recipients READ their
		// activity in `bashy inbox` — this verb is the control surface, not a
		// second inbox. See docs/activity-events.md.
		dispatchExit(dispatchActivity(os.Args[2:]))
	case "memory":
		// Shared agent memory (yoke/pkg/agentmem): show prints Brief(key),
		// note appends under the 16 KiB cap, edit opens $EDITOR on notes.md.
		dispatchExit(dispatchMemory(os.Args[2:]))
	case "audit":
		// The compliance audit trail: tail recent records, verify the hash chain
		// (tamper-evidence), or export an evidence bundle. Reads the log written
		// by the audit ExecHandler middleware (opt-in via BASHY_AUDIT).
		// Hidden alias of `inspect audit` since 2026-09-12 (same body).
		dispatchExit(dispatchInspect(append([]string{"audit"}, os.Args[2:]...)))
	case "install-agent":
		// Wire a coding agent (claude/opencode/codex/agy/muse) to use
		// bashy as its shell; --check verifies, --uninstall reverses. See
		// docs/agent-adoption/matrix.md for per-agent verification status.
		dispatchExit(dispatchInstallAgent(os.Args[2:]))
	case "inbox-hook":
		// Turn-boundary unread hint for external harnesses (Claude Code /
		// Codex SessionStart + UserPromptSubmit hooks installed by
		// `install-agent --hooks`): one model-visible JSON envelope on stdout
		// when unread mail waits, else silent. Never consumes mail.
		dispatchExit(dispatchInboxHook(os.Args[2:]))
	case "context":
		// First-hop agent context: one compact JSON record with the exact bashy
		// path, mode flags, cwd, and recommended discovery/safety commands.
		// Hidden alias of `inspect context` since 2026-09-12 (same body).
		dispatchExit(dispatchInspect(append([]string{"context"}, os.Args[2:]...)))
	case "check":
		// Static script preflight: syntax, recursive command inventory, and
		// bashy/system/container/not-found resolution.
		dispatchExit(dispatchCheck(os.Args[2:]))
	case "selftest", "verify":
		dispatchExit(runSelftest(os.Args[2:], os.Stdout, os.Stderr))
	case "upkeep":
		cmd := upkeepCmd()
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			dispatchExit(1)
		}
		dispatchExit(0)
	case "room":
		cmd := roomCmd()
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			dispatchExit(1)
		}
		dispatchExit(0)
	case "prune":
		// The read-only overview: every registered prune noun with its
		// count, size and reclaim command. It never removes anything.
		cmd := rods.NewOverviewCommand()
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			dispatchExit(1)
		}
		dispatchExit(0)
	case "self":
		// Self-management: fetch/cache release binaries and explicitly install a
		// selected candidate. This is the bashy-side migration of outpost's
		// direct release-bootstrap lane, without touching outpost itself.
		cmd := selfCmd()
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			dispatchExit(1)
		}
		dispatchExit(0)
	case "shape":
		dispatchExit(runShape(os.Args[2:]))
	case "src":
		dispatchExit(runSrc(os.Args[2:]))
	case "providers":
		dispatchExit(runProviders(os.Args[2:], os.Stdout, os.Stderr))
	case "transcribe":
		dispatchExit(runTranscribe(os.Args[2:], os.Stdout, os.Stderr, runTranscribeRegistered))
	case "bootstrap", "upgrade":
		// Hidden transitional aliases. They keep old muscle memory/scripts
		// functional while `bashy self ...` becomes the documented surface.
		cmd := selfCmd()
		cmd.Use = os.Args[1]
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			dispatchExit(1)
		}
		dispatchExit(0)
	case "git":
		dispatchGit(os.Args[2:])
	case "git-scm":
		dispatchExit(runCommandAdapter("toolchain", "git-scm", os.Args[1], os.Args[2:]))
	case "remote":
		cmd := remoteCmd()
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			dispatchExit(1)
		}
		dispatchExit(0)
	case "commands", "command":
		// Discovery: list the whole supported command surface — shell builtins,
		// the in-process coreutils userland, and the bare-name front-door verbs —
		// which are otherwise invisible to compgen/type (the handler intercepts
		// them before PATH). --json for a structured catalog.
		dispatchExit(dispatchCommands(os.Args[2:]))
	case "go":
		// Bootstrap escape hatch (and sealed hermetic mode): run gotoolchain.NewGoCmd()
		// in-process so bare or sealed hosts never depend on compiling toolchain/go/go.bsh.
		if shouldRunOfflineOrInproc(os.Args[2:]) {
			clearAdapterTrampolineEnv()
			if !artifact.IsSealed("") {
				applyAllProxyFallback()
			}
			dispatchExit(runExternalCobra(gotoolchain.NewGoCmd(), os.Args[2:]))
		}
		dispatchExit(runCommandAdapter("toolchain", "go", os.Args[1], os.Args[2:]))
	case "cmake", "clang", "zig", "node", "npm", "npx", "pnpm", "yarn", "python", "pip", "uv", "mise", "cargo", "rustc", "rustup", "rust", "pwsh", "curl":
		dispatchExit(runCommandAdapter("toolchain", os.Args[1], os.Args[1], os.Args[2:]))
	case "loom", "zot", "seaweedfs", "kopia", "act", "act-runner", "gh", "rclone", "kubectl", "helm", "govulncheck", "osv-scanner", "osvscanner", "grype":
		folder, entry, _ := lookupAdaptedVerb(os.Args[1])
		dispatchExit(runCommandAdapter(folder, entry, os.Args[1], os.Args[2:]))
	case "vuln":
		dispatchExit(dispatchVuln(os.Args[2:]))
	case "connect":
		if len(os.Args) > 2 && os.Args[2] == "--gateway" {
			if err := runGatewayConnect(ctx, os.Args[3:]); err != nil {
				fmt.Fprintln(os.Stderr, "bashy connect --gateway:", err)
				dispatchExit(1)
			}
			dispatchExit(0)
		}
		dispatchExit(dispatchConnect(os.Args[2:]))
	case "linux":
		dispatchExit(dispatchLinux(os.Args[2:]))
	case "source":
		// The shell owns source. Only the CLI's listing uses the skill.
		if len(os.Args) > 2 && os.Args[2] == "ls" {
			if rec, ok := registeredLookup("source-ls"); ok {
				dispatchExit(runRegisteredFrontDoor(rec, os.Args[3:]))
			}
			dispatchExit(runCommandAdapter("examples", "source", "source", os.Args[2:]))
		}
	case "outpost":
		if len(os.Args) > 2 && os.Args[2] == "check" {
			if os.Getenv(stewardCheckEnv) == "1" {
				dispatchExit(runNestedStewardOutpostCheck(ctx, os.Args[3:]...))
			}
			if rec, ok := registeredLookup("outpost-check"); ok {
				dispatchExit(runRegisteredFrontDoor(rec, os.Args[3:]))
			}
			dispatchExit(runCommandAdapter("examples", "outpost-check", "outpost-check", os.Args[3:]))
		}
		dispatchExit(runCommandAdapter("yoke", "outpost", "outpost", os.Args[2:]))
	case "wakeup":
		tool, _ := coreskills.DetectAgent()
		_ = os.Setenv("BASHY_WAKEUP_TOOL_KEY", wakeupToolKey(tool))
		// Built in, so it works on an install where nothing is registered
		// yet; a registered or shaped wakeup still wins.
		if rec, ok := registeredLookup("wakeup"); ok {
			dispatchExit(runRegisteredFrontDoor(rec, os.Args[2:]))
		}
		dispatchExit(runCommandAdapter("examples", "wakeup", "wakeup", os.Args[2:]))
	case "peer", "sphere", "tessaro", "login", "mirror":
		folder, entry, _ := lookupAdaptedVerb(os.Args[1])
		dispatchExit(runCommandAdapter(folder, entry, os.Args[1], os.Args[2:]))
	case "jobs", "fg", "bg", "kill":
		// Real-PID job control over detached background jobs (`foo &`). The
		// in-shell fg/bg/jobs builtins can't own the controlling terminal
		// (subshells are goroutines), so the supported path is these
		// subcommands operating on the shared coreutils/pkg/jobs registry —
		// the shared real-PID model. WireExec records each `foo &` PID via
		// WithBgPidCallback below.
		var cmd *cobra.Command
		switch os.Args[1] {
		case "jobs":
			cmd = jobs.JobsCommand()
		case "fg":
			cmd = jobs.FgCommand()
		case "bg":
			cmd = jobs.BgCommand()
		case "kill":
			cmd = jobs.KillCommand()
		}
		setCobraArgs(cmd, os.Args[2:])
		if err := cmd.Execute(); err != nil {
			dispatchExit(1)
		}
		dispatchExit(0)
	}
	// `bashy make` in a directory with no makefile but a dag.md forwards
	// to `bashy dag` (dagmake.go); with a makefile present — and in every
	// case it declines — the coreutils applet below runs untouched.
	if os.Args[1] == "make" {
		if code, handled := tryDagMakeFrontDoor(os.Args[2:], os.Stdin, os.Stdout, os.Stderr); handled {
			dispatchExit(code)
		}
	}
	if folder, entry, ok := lookupAdaptedVerb(os.Args[1]); ok {
		dispatchExit(runCommandAdapter(folder, entry, os.Args[1], os.Args[2:]))
	}
	if tool.Lookup(os.Args[1]) != nil {
		dispatchExit(dispatchCoreutilsTool(os.Args[1], os.Args[2:], tool.Stdio{
			In:  os.Stdin,
			Out: os.Stdout,
			Err: os.Stderr,
		}))
	}
	// Declarative managed-external registry (tier-5/6 client CLIs). A registry
	// verb self-provisions (download → verify → cache → exec) and passes through.
	if e, ok := registry.Lookup(os.Args[1]); ok {
		dispatchExit(runExternalCobra(e.NewCmd(), os.Args[2:]))
	}
	// The registered-command ring (`bashy commands add`): the operator's own
	// front-door verbs, consulted after everything bashy ships and before the
	// embedded skills / the 127 below.
	if rec, ok := registeredLookup(os.Args[1]); ok {
		dispatchExit(runRegisteredFrontDoor(rec, os.Args[2:]))
	}
	if os.Args[1] == "bashy-defaults" {
		dispatchExit(runCommandAdapter("examples", "defaults", "bashy-defaults", os.Args[2:]))
	}
	if isSkillDocName(os.Args[1]) {
		cmd := coreskills.NewSkillsCmd(skillsOptions()...)
		disableCobraCompletion(cmd)
		cmd.SetArgs([]string{"show", os.Args[1]})
		if err := cmd.Execute(); err != nil {
			fmt.Fprintln(os.Stderr, "bashy skill:", err)
			dispatchExit(coreskills.ExitCode(err))
		}
		dispatchExit(0)
	}
	// `bashy <tool>`: a registered agent CLI as a steerable session (see
	// toolshortcut.go). After every shipped surface — coreutils, the managed
	// registry, the operator ring, skill docs — so nothing that already
	// resolves is shadowed; only the current 127 answers here.
	if t, ok := lookupSteerTool(os.Args[1]); ok {
		dispatchExit(runCommandAdapter("yoke", customAgentCLIEntry(t.Name), t.Name, os.Args[2:]))
	}
	if version, active := packCommand(os.Args[1]); version != "" {
		if !active {
			fmt.Fprint(os.Stderr, missingPack(os.Args[1], version))
			dispatchExit(127)
		}
		dispatchExit(runCommandAdapter("pack", os.Args[1], os.Args[1], os.Args[2:]))
	}
	// Unknown first token — not a front-door verb, engine/obs command, or a
	// registered coreutils tool. When it is a BARE command NAME (not an option,
	// path, or existing file), the bashy front-door is being asked to run a
	// command, so report it with the convention agents expect — GNU bash 5.3 /
	// POSIX.2 `command not found`, exit 127 (execute_cmd.c: EX_NOTFOUND) — rather
	// than falling through to the script-file open ("No such file or directory").
	// Options, paths, and real script files still flow to normal bash handling,
	// so the pure `bash` drop-in semantics are untouched.
	if name, ok := missingLegacyOptionalScript(os.Args[1]); ok {
		fmt.Fprintf(os.Stderr, "%s: %s: not found — %s runs as 'bashy %s'. Source: https://github.com/dhnt/optional (bashy git clone https://github.com/dhnt/optional)\n",
			os.Args[0], os.Args[1], name, name)
		dispatchExit(127)
	}
	if isMissingCommandToken(os.Args[1]) {
		// A tool bashy SHIPS but nobody has registered here yet (an example
		// app's register.sh, a DEFAULT_COMMANDS row): set it up from the
		// release source and run it (shipped.go). Only the embedded index
		// answers; an unknown name keeps the 127 below.
		if t, ok := lookupShippedTool(os.Args[1]); ok {
			dispatchExit(runShippedTool(t, os.Args[2:]))
		}
		if why, ok := shippedOnRequest(os.Args[1]); ok {
			fmt.Fprint(os.Stderr, why)
			dispatchExit(127)
		}
		fmt.Fprintf(os.Stderr, "%s: %s: command not found\n", os.Args[0], os.Args[1])
		dispatchExit(127)
	}
}

// missingLegacyOptionalScript matches a missing path of the form
// [ANY/]optional/<name>/<name>.bsh where <name> is an optional verb, so old
// script paths explain that the tool runs as `bashy <name>` and name its repo.
func missingLegacyOptionalScript(arg string) (string, bool) {
	if !strings.HasSuffix(arg, ".bsh") {
		return "", false
	}
	if _, err := os.Stat(arg); err == nil {
		return "", false
	}
	slash := filepath.ToSlash(arg)
	idx := strings.Index(slash, "/optional/")
	rest := ""
	switch {
	case strings.HasPrefix(slash, "optional/"):
		rest = strings.TrimPrefix(slash, "optional/")
	case idx >= 0:
		rest = slash[idx+len("/optional/"):]
	default:
		return "", false
	}
	dir, file, ok := strings.Cut(rest, "/")
	if !ok || strings.Contains(file, "/") || file != dir+".bsh" {
		return "", false
	}
	if folder, _, ok := lookupAdaptedVerb(dir); !ok || folder != "optional" {
		return "", false
	}
	return dir, true
}

// isMissingCommandToken reports whether a first CLI token should be reported as a
// missing COMMAND (GNU/POSIX "command not found", 127) rather than a missing
// script file (bash's "No such file or directory"): a bare name that is not a
// shell option (- or + prefixed), carries no path separator, and does not exist
// on disk. Existing files and explicit paths keep bash script-file semantics.
func isMissingCommandToken(name string) bool {
	if name == "" {
		return false
	}
	if c := name[0]; c == '-' || c == '+' {
		return false // shell options are the drop-in's job
	}
	if strings.ContainsRune(name, '/') || strings.ContainsRune(name, os.PathSeparator) {
		return false // a path → bash script-file semantics
	}
	if _, err := os.Stat(name); err == nil {
		return false // an existing file → run as a script (bash semantics)
	}
	return true
}

// isSkillDocName reports whether name resolves to a full skill body through
// the skill catalog: either its own top-level embedded folder (today, only
// "bashy") or a front-door command whose doc moved into bashy/commands/* and
// is bridged back under its own name by commandDocSource. Generalizes what
// used to be a literal walk of the embedded skill directories, so a command
// that gains a moved doc is picked up here without a second, per-name list.
func isSkillDocName(name string) bool {
	for _, known := range [][]string{skills.Names(), skills.CommandNames()} {
		for _, n := range known {
			if n == name {
				return true
			}
		}
	}
	return false
}

func dispatchCoreutilsTool(name string, args []string, stdio tool.Stdio) int {
	t := tool.Lookup(name)
	if t == nil {
		fmt.Fprintf(stdio.Err, "bashy: %s: No such command\n", name)
		return 127
	}
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stdio.Err, "bashy: %s: %v\n", name, err)
		return 1
	}
	rc := &tool.RunContext{
		Ctx:   context.Background(),
		Dir:   dir,
		Env:   os.Environ(),
		FS:    tool.NewLocalFS(),
		Stdio: stdio,
	}
	return t.Run(rc, args)
}

// skillsOptions assembles the skill catalog's sources, standalone-first
// ("cloud as a thin replaceable relay" — the mechanism needs no control
// plane): the embedded ring compiled into bashy, then any shared catalog
// dirs from $BASHY_SKILLS_PATH (path-list of git clones / synced folders,
// read-only), with the host-local store last (~/.config/bashy/skills;
// $BASHY_SKILLS_DIR overrides) so local installs/learning shadow all.
func skillsOptions() []coreskills.Option {
	opts := []coreskills.Option{
		coreskills.WithBashSharpRunner(runSkillBashSharp),
		coreskills.WithBashSharpRan(skillRan),
		coreskills.WithSource(coreskills.EmbedSource(skills.FS, coreskills.RingEmbedded)),
		// Bridges the moved command docs (skills/bashy/commands/*) back in
		// under their own names, so `skill show/run conductor|sprint|...`
		// keeps resolving after their top-level skill folder folded into
		// bashy's. Same ring as the embed above; a later source still shadows
		// it on a name collision.
		coreskills.WithSource(commandDocSource{}),
		coreskills.WithHostVersion("bashy", cli.BashyVersion()),
	}
	// The org catalog pulled by `bashy skill sync`. Mounted BEFORE
	// BASHY_SKILLS_PATH so an explicitly-pointed directory still wins, and
	// below the local store so what you added or learned here always wins.
	// Without this the sync would report "N pulled" and the skills would never
	// appear — a wiring gap that reads as an empty org catalog.
	opts = append(opts, coreskills.WithSource(coreskills.SharedDirSource(coreskills.CloudRingDir())))
	for _, dir := range filepath.SplitList(os.Getenv("BASHY_SKILLS_PATH")) {
		if dir != "" {
			opts = append(opts, coreskills.WithSource(coreskills.SharedDirSource(dir)))
		}
	}
	if dir := bashySkillsDir(); dir != "" {
		opts = append(opts, coreskills.WithConfigDir(dir))
	}
	return opts
}

// wireLexicon injects everything pkg/lexicon needs from this host, in ONE
// place, for EVERY entry point into it.
//
// It is a function rather than three assignments at each dispatch site because
// the three assignments drifted, and the drift was silent. `bashy define` set
// all three; `bashy lexicon` set two — so `bashy lexicon study`, which is where
// the study verb actually lives, found RecordDiscovery nil, reported "no fact
// store wired, nothing recorded", and dropped every address it had just
// collected. Nothing failed: the command exited 0 and printed a term count, so
// the only evidence was one line of prose nobody reads on a success path.
//
// The lesson generalises past this bug. A package configured through exported
// vars has as many chances to be misconfigured as it has callers, and a hook
// left nil is indistinguishable from a hook deliberately unset. Collapsing the
// callers to one makes the wiring a property of the package pair rather than a
// thing each dispatch arm must remember.
func wireLexicon() {
	lexicon.Synopses = verbSynopsis
	lexicon.KnownCommands = append(atlasCommandNames(), registeredNames()...)
	lexicon.RecordDiscovery = recordDiscovery
	// The skill catalog is bashy's ring, not lexicon's: hand define the rows
	// so `bashy define <skill>` carries the action facet `inspect actions` shows.
	lexicon.SkillSource = lexiconSkillRows
	// The ref registry is the fifth hook, and the one the coverage test
	// guards: `define <kind>:<id>` is answered by these, not by a projection.
	wireRefResolvers()
}

// newLexiconCmd builds `bashy lexicon` — the glossary + its admin verbs
// (list/resolve/emit/scan/study), whose argument sets are CLOSED.
func newLexiconCmd() *cobra.Command {
	wireLexicon()
	return lexicon.NewLexiconCmd()
}

// newDefineCmd builds `bashy define` — the one question an agent actually asks,
// at top level rather than buried under `lexicon`, because an agentic tool
// reaches for the shortest name that works.
//
// NO subcommand is ever mounted here. `define` takes an ARBITRARY token, so
// every subcommand name would permanently remove a word from the definable
// vocabulary: mount `study` and `bashy define study` stops meaning "what is the
// word study" and starts printing a help screen. The hole is invisible until
// somebody asks about that exact word. Actions belong on `lexicon`, whose
// arguments are a closed set — and TestDefineCmdHasNoSubcommands fails the
// build if one appears here.
func newDefineCmd() *cobra.Command {
	wireLexicon()
	return lexicon.NewDefineCmd()
}

// recordDiscovery routes an identity-bearing collection finding into the
// host-local fact store.
//
// The wiring lives HERE rather than inside pkg/lexicon on purpose: a glossary
// that could write to a fact store would eventually be asked to read from one,
// and identity would start flowing toward the shareable side. Keeping the two
// packages unaware of each other means the only path between them is this
// function, which is short enough to audit.
//
// A side effect worth knowing: every address recorded this way makes the fold
// admission gate STRICTER, because HostScrubber seeds from the fact store — so
// collecting identity is what teaches the system to refuse leaking it.
func recordDiscovery(d lexicon.Discovery) error {
	store := craft.OpenFacts(craftStoreDir())
	return store.Record(craft.Fact{
		Entity: craft.Entity{Kind: craft.EntityKind(d.EntityKind), Name: d.EntityName},
		Key:    d.Key,
		Value:  d.Value,
		// The verb that produced it, spelled the way an operator would type it.
		// It was "define study", which is not a command and never was — a
		// provenance field that names a nonexistent source is worse than an
		// empty one, because it looks checkable.
		Source: "lexicon study",
	})
}

// bashySkillsDir is the ONE resolver for the skills store, shared by the
// catalog, the craft graph, the learning hook, and the repo-hint marker.
//
// It has to be one function. Four call sites each spelling out the same ladder
// is not a style problem: the moment one of them grows a rung the others lack,
// the catalog and its own history point at different directories — and that
// splits silently. `craft facts` would read one store while the learn hook
// wrote another, so facts would be recorded and then simply not be there. The
// craftOptions comment already asserted the two "move together"; this is what
// makes that true rather than a convention.
//
// The ladder itself now lives with the catalog — coreskills.DefaultStoreDir — so
// the reader in coreutils (`graph space`) and the writer here cannot diverge
// again; this is a name for it, not a second copy:
//
//	$BASHY_SKILLS_DIR   the specific override, most precise, wins
//	$BASHY_HOME/skills  the whole bashy home relocated (test isolation, a
//	                    per-workspace home, a sandboxed run)
//	~/.config/bashy/skills
//
// $BASHY_HOME was the missing rung. Setting it moved the audit log and the
// foreman state but left facts writing to the real home, which makes a store
// that looks isolated and is not — the worst version, because a test that
// believes it is hermetic will pass on data it did not create.
//
// An empty return means no home could be determined. Callers must treat it as
// "no store" rather than as a path.
func bashySkillsDir() string { return coreskills.DefaultStoreDir() }

func craftStoreDir() string { return bashySkillsDir() }

// atlasCommandNames is the standard command surface — the pure-Go userland plus
// bashy's own verbs — which the lexicon subtracts when enumerating this host's
// LOCAL commands.
//
// The atlas is the right source precisely because it is ratcheted: its coverage
// tests fail the build when a registered tool has no entry, so this set cannot
// silently fall behind the surface it is meant to describe. Anything on PATH and
// not in here is, by construction, something this machine has and a stock one
// does not — which is the definition of local jargon.
func atlasCommandNames() []string {
	names := atlas.ToolNames()
	return append(names, atlas.VerbNames()...)
}

// craftOptions points the living skill graph at the SAME store the skills
// catalog writes to — craft is a reader over that evidence, not a second
// store. $BASHY_SKILLS_DIR therefore moves both together, which is what keeps
// a redirected store from silently splitting the catalog from its history.
func craftOptions() []craft.Option {
	// The SAME catalog options the skills CLI gets, so `craft find` indexes
	// exactly what `skills list` shows. Two views of one store that disagree
	// about what exists surfaces only as a skill mysteriously not being found.
	opts := []craft.Option{craft.WithSkillOptions(skillsOptions()...)}
	if dir := bashySkillsDir(); dir != "" {
		opts = append(opts, craft.WithStoreDir(dir))
	}
	return opts
}

// runFleet dispatches one of the fleet registry nouns. The catalog is
// standalone-first: the compiled-in baseline answers every read with no
// store, no shared dir, and no cloudbox. $BASHY_FLEET_DIR (and the
// per-noun $BASHY_{TOOLS,MODELS,AGENTS}_DIR / _PATH) are read inside the
// package, so nothing needs wiring here.
func runFleet(noun string, args []string) {
	var cmd *cobra.Command
	exit := fleet.ExitCode
	// The typed spelling is what --help and errors echo back; the plural is
	// a hidden alias of the singular (nouns are singular — see
	// hiddenFrontDoorVerbs), so both reach one command.
	typed := noun
	noun = fleetNoun(noun)
	switch noun {
	case "tool":
		// M2b: `tool show bashy` carries live source provenance (same
		// fields as the doctor rows) over the registry record.
		if ok, code := tryBashyToolShow(args); ok {
			dispatchExit(code)
		}
		cmd = fleet.NewToolsCmd(
			fleet.WithLiveProbe(liveProbeAgent),
			fleet.WithUpgradeApproval(ask.RequestUpgrade),
			fleet.WithUpgradeFeedback(func(verb string, argv []string, code int, class, cause string) {
				feedback.Capture(nil, verb, argv, code, class, cause)
			}),
		)
		// `tool cmd`: run a tool's declared vendor commands (slash commands,
		// skills, subcommands) — Sprint #324, yoke/pkg/toolcmd. It needs
		// pkg/chat, which the registry cannot import, so it is mounted here.
		cmd.AddCommand(toolcmd.NewCmd())
		wrapFleetListEnvelope(cmd, noun, true)
	case "model":
		cmd = newModelsResourcesCmd()
		wrapFleetListEnvelope(cmd, noun, true)
	case "agent":
		// `agents verify --live` actually launches each agent, and `agents clone`
		// branches its conversation store. Both live in pkg/chat, which reads the
		// fleet registry — so the registry cannot import it, and the binary is the
		// one place both are in scope. The registry declares the holes; here is
		// where they get filled.
		cmd = newAgentsRosterCmd(
			fleet.WithLiveProbe(liveProbeAgent),
			fleet.WithContextCloner(chat.CloneAgentContext),
		)
		// The bare `agent --json` is the live roster (bashy-agents-v1); only
		// the catalog verb gets the fleet-list envelope.
		wrapFleetListEnvelope(cmd, noun, false)
	case "person":
		cmd = principal.NewPeopleCmd()
	case "whois":
		// whois adds exit 3 for an ambiguous name — neither "missing" nor a
		// usage error, and the caller must qualify the query to proceed.
		cmd, exit = principal.NewWhoisCmd(), principal.ExitCode
	default:
		fmt.Fprintln(os.Stderr, "bashy: unknown fleet noun:", noun)
		dispatchExit(2)
	}
	cmd.Use = typed
	applyFleetVersion(noun, cmd)
	setCobraArgs(cmd, args)
	if err := cmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "bashy %s: %v\n", typed, err)
		dispatchExit(exit(err))
	}
	dispatchExit(0)
}

// applyFleetVersion gives the core fleet verbs (agent, model, tool — not
// person, whois or optional tools) a --version that prints the same banner
// line as line 1 of `bashy --version` (Sprint #749 M2).
func applyFleetVersion(noun string, cmd *cobra.Command) {
	switch noun {
	case "agent", "model", "tool":
		cmd.Version = cli.VersionBanner()
		cmd.SetVersionTemplate("{{.Version}}\n")
	}
}

// fleetNoun folds a fleet noun's hidden plural spelling onto its canonical
// singular. whois has no number.
func fleetNoun(n string) string {
	switch n {
	case "tools":
		return "tool"
	case "models":
		return "model"
	case "agents":
		return "agent"
	case "people":
		return "person"
	}
	return n
}

// WireExec appends the coreutils ExecHandler so any registered tool resolves
// in-process (pure-Go-first) before PATH lookup. It is wired into the shell
// core via cli.AgentOSWireExec. Shell builtins (echo, pwd, test, …) are handled
// by the interpreter before the ExecHandler runs, so they are never shadowed —
// only external-command names (ls, cat, grep, ast, …) are intercepted. The one
// exception is the host path-spelling converters (hostConvertersHandler): a
// cygpath/wslpath on PATH outranks bashy's own, which is what `type` already
// reported for them.
func WireExec(opts []interp.RunnerOption, posix bool, env []string, stdin io.Reader, stdout, stderr io.Writer) []interp.RunnerOption {
	if bodyName != "" {
		opts = append(opts, interp.WithArgv0(bodyName))
	}
	return wireExec(opts, posix, env, stdin, stdout, stderr, dryRunRequested())
}

// WireSessionExec is WireExec with request-local initial dry-run state. It is
// the embedding seam: unlike WireExec, it never reads parsed CLI flags.
func WireSessionExec(initialDryRun bool) func([]interp.RunnerOption, bool, []string, io.Reader, io.Writer, io.Writer) []interp.RunnerOption {
	return func(opts []interp.RunnerOption, posix bool, env []string, stdin io.Reader, stdout, stderr io.Writer) []interp.RunnerOption {
		return wireExec(opts, posix, env, stdin, stdout, stderr, initialDryRun)
	}
}

// observingExecMiddlewares is the common record-only prefix for shell and
// front-door commands. Every middleware here observes and returns the exact
// result it received; middleware that can advise, refuse, learn, or rewrite
// output belongs only in wireExec below.
func observingExecMiddlewares(gwCap ...*GatewayCap) []func(interp.ExecHandlerFunc) interp.ExecHandlerFunc {
	mws := []func(interp.ExecHandlerFunc) interp.ExecHandlerFunc{telemetry.ExecMiddleware}
	aw := newAuditWriter()
	mws = append(mws, auditHandler(aw, auditActor(), auditHost()))
	// The gateway cap sits just inside audit: the ledger records every
	// dispatched command, including the ones this rung refuses.
	var gw *GatewayCap
	if len(gwCap) > 0 {
		gw = gwCap[0]
	}
	mws = append(mws, gatewayCapMiddleware(gw))
	if execHistEnabled() {
		mws = append(mws, execHistHandler(newRecorder()))
	}
	mws = append(mws, indexVisitMiddleware, claimGuardMiddleware, writesOnlyHandler())
	return mws
}

func wireExec(opts []interp.RunnerOption, posix bool, env []string, stdin io.Reader, stdout, stderr io.Writer, initialDryRun bool, sessions ...*autopilotSession) []interp.RunnerOption {
	// The environment-carried gateway cap (gatewaycap.go): a malformed cap
	// fails the runner closed, a valid one is pinned read-only in the
	// runner's environment and enforced by gatewayCapMiddleware below.
	gwOpt, gwCap, gwErr := gatewayCapOption(env)
	if gwErr != nil {
		return append(opts, func(*interp.Runner) error { return gwErr })
	}
	if gwOpt != nil {
		opts = append(opts, gwOpt)
	}
	session, levelErr := autopilotEnvironment(env)
	if len(sessions) > 0 {
		session = sessions[0]
	}
	if levelErr != nil || (posix && session != nil) {
		return append(opts, func(*interp.Runner) error {
			if levelErr != nil {
				return levelErr
			}
			return fmt.Errorf("autopilot: --posix cannot enforce a level")
		})
	}
	if session != nil {
		opts = append(opts, interp.OpenHandler(session.openHandler()))
	}
	if os.Getenv(adapterExecEnv) == "1" {
		if token := os.Getenv(adapterBuildTokenEnv); token != "" {
			os.Unsetenv(adapterBuildTokenEnv)
			env = stripEnvKey(env, adapterBuildTokenEnv)
			opts = append(opts, interp.ExecHandlers(adapterExecBoundary(token)))
		}
	}
	if os.Getenv(adapterExecEnv) == "1" && session == nil {
		_ = os.Unsetenv(adapterExecEnv)
		cleanEnv := env
		if len(cleanEnv) == 0 {
			cleanEnv = os.Environ()
		}
		cleanEnv = stripEnvKey(cleanEnv, adapterExecEnv)
		return append(opts,
			interp.Env(expand.ListEnviron(cleanEnv...)),
			interp.StdIO(stdin, stdout, stderr),
			interp.CommandResolver(commandResolverFor(posix)),
			interp.ServedInProcess(func(name string) bool { return tool.Lookup(name) != nil }),
			interp.ExecHandlers(coreutilsshell.Handler()),
		)
	}
	// --dry-run (bashy-only, inert under --posix). The handlers are installed
	// whenever NOT in posix mode (they no-op when dry-run is off) so the runtime
	// `set -o dryrun` toggle works even without the flag. EnableDryRunOption
	// makes the engine recognize `set -o dryrun`; the pure bash drop-in never
	// passes it, so it rejects the option exactly like Bash.
	//
	// Record each detached `foo &` real OS PID in the shared coreutils/pkg/jobs
	// registry so `bashy jobs/fg/bg/kill` (Dispatch above) can manage it — the
	// shared real-PID job-control model. Harmless in posix mode (recording only).
	opts = append(opts, interp.WithBgPidCallback(func(pid int) {
		_ = jobs.DefaultRegistry().Record(pid, "(detached)")
	}))
	configuredStdout := stdout
	if !posix && initialDryRun && agentModeForEnv(env) {
		// Agent dry-run emits its manifest outside the runner. Suppress script
		// stdout first, then let the reducer wrap that chosen sink below.
		configuredStdout = io.Discard
	}
	var output *shellOutputReducer
	var err error
	// Stage 0 owns the MODEL-visible streams of a bashy run and nothing else.
	// It canonicalizes HOME before any Stage 1 redaction/spill work, while
	// leaving Stage 1's reduction policy explicit opt-in inside the reducer.
	// A sink no model reads — a terminal, a plain pipe to a program, anything
	// under BASHY_OUTPUT_REDUCE=raw — is passed through byte-exact
	// (modelVisible); see stories 05c51640 and a12e6629a03a.
	output, err = newShellOutputReducer(configuredStdout, stderr, env)
	if err == nil {
		var captured bool
		output.stdin, _ = stdin.(*os.File)
		configuredStdout, stderr, captured = output.wrapSinks(configuredStdout, stderr)
		if !captured {
			output = nil
		}
	}
	// Exactly one StdIO option owns the final composed sinks. This is above the
	// POSIX return so `bashy --posix` remains reducible when explicitly enabled.
	opts = append(opts, interp.StdIO(stdin, configuredStdout, stderr))
	outputMW := func(next interp.ExecHandlerFunc) interp.ExecHandlerFunc { return next }
	if output != nil {
		outputMW = output.middleware
	}
	// The ring answers `type` / `command -v` too, on both branches: what
	// dispatch runs, introspection must see (registered.go, registeredResolver).
	opts = append(opts, interp.CommandResolver(commandResolverFor(posix)))
	// The pure-Go userland (coreutilsshell.Handler below) serves its applets
	// by name: never hash them, or the second `jq` runs the host's /usr/bin/jq
	// (or fails on a host with none) instead of bashy's own.
	opts = append(opts, interp.ServedInProcess(func(name string) bool { return tool.Lookup(name) != nil }))
	if posix {
		// The registered-command rung takes its place in --posix too (operator,
		// 2026-09-14: POSIX and agentic at the same time) — resolution is
		// shared, the agentic chrome above is not. registeredHandler itself
		// stands down under VSC_PROFILE=cert.
		handlers := []func(interp.ExecHandlerFunc) interp.ExecHandlerFunc{outputMW, hostConvertersHandler(), coreutilsshell.Handler(), registeredHandler()}
		if len(runClaims) > 0 {
			handlers = append([]func(interp.ExecHandlerFunc) interp.ExecHandlerFunc{writesOnlyHandler()}, handlers...)
		}
		if gwCap != nil || len(runClaims) > 0 {
			// A gateway cap holds here as well: `sh` in a capped shell is
			// `bashy --posix`. Without a cap this mode stays as it is.
			opts = append(opts, interp.OpenCheck(capOpenCheck), interp.NativeCheck(capNativeCheck), interp.ExecCheck(capExecCheck))
			if gwCap != nil {
				opts = append(opts, interp.ExecKeepsShell(func() bool { return true }))
			}
			handlers = append([]func(interp.ExecHandlerFunc) interp.ExecHandlerFunc{gatewayCapMiddleware(gwCap)}, handlers...)
		}
		return append(opts, interp.ExecHandlers(handlers...))
	}
	// R0-pre: file a presence card for the agent this shell runs under, so an
	// agent launched outside `bashy chat` stops being invisible to the address
	// book. Best-effort, silent, and never a claim — see shellsession.go.
	registerShellSession()
	// Bash++ native decorators (trace · guard · retry · confirm · require · ensure) and registration-time
	// policy advice — decorators.go. Agentic branch only (the posix return
	// above keeps both out of --posix, and cmd/bash never links this package);
	// inert outside Bash++, where decorator syntax does not parse and the
	// engine never consults advice, so the rules file is never even opened.
	// Function-call attestation (attest.go) rides both: the decorators append
	// a completed call's receipt to the skills/craft ledger, and advice puts
	// the `attest` rung on every agentic{} function so it is reached too.
	sink := newAttestSink(env, stderr)
	opts = append(opts,
		interp.Decorators(nativeDecorators(stderr, sink)),
		interp.CodeDecorators("require", "ensure"),
		interp.OnBackground(func(ctx context.Context, stmt *syntax.Stmt, fn func(string) (syntax.Node, []*syntax.BashPPDecorator)) (context.Context, func()) {
			return checksFor(ctx).background(ctx, stmt, fn)
		}),
		interp.ExecKeepsShell(func() bool {
			keep := len(runClaims) > 0 || endTurn != nil || gwCap != nil
			// When cleanup keeps the shell alive, ExecReplace will be false
			// even though exec has ended the script.
			if keep {
				retainedExec.Store(true)
			}
			return keep
		}),
		interp.OpenCheck(capOpenCheck),
		interp.NativeCheck(capNativeCheck),
		interp.CarryContext(advice.CarryCap),
		interp.ExecCheck(capExecCheck),
		interp.Advice(newAdviceCallback(env, stderr, sink != nil)),
	)
	initial := initialDryRun
	opts = append(opts, interp.EnableDryRunOption(initial))
	r := newReporterMode(stdout, agentModeForEnv(env))
	// The dry-run-only open override catches `>` truncations (records, never
	// writes). When dryrun is off, leave native task/FIFO opens intact. The
	// override remains installed for runtime `set -o dryrun` toggles; the exec
	// handler separately prints+skips external commands and rm destructions.
	opts = append(opts, interp.DryRunOpenHandler(dryRunOpenHandler(r)))

	// The nudge subsystem (non-intrusive). Two halves sharing one session memory:
	//   - advisor (reactive): OUTERMOST ExecHandler middleware; on a command's
	//     non-zero exit, appends one advisory line explaining a space-determined
	//     failure (wrong cwd, host gone remote, OOM, full/ro disk) so an agent
	//     stops the doomed retry loop. Always returns the exit unchanged.
	//   - nudger (proactive): a WithAuditHandler callback; when an agent uses a
	//     legacy builtin (cd/pushd/popd) it emits one rate-limited hint toward the
	//     better counterpart (`awd`). Never alters the command.
	// Both are stderr-only, gated (agent mode / BASHY_ADVISOR / BASHY_HINTS, with
	// BASHY_AGENTIC as master kill), and never active in posix mode / cmd/bash.
	// Compose the ExecHandler middleware chain, OUTERMOST first. Audit is
	// outermost so it records the final outcome after every other middleware has
	// run; the advisor is next (it reads the exit to advise); dry-run and the
	// coreutils userland handler are innermost.
	mws := append([]func(interp.ExecHandlerFunc) interp.ExecHandlerFunc{limitExecHandler()}, observingExecMiddlewares(gwCap)...)
	if session != nil {
		mws = append([]func(interp.ExecHandlerFunc) interp.ExecHandlerFunc{session.middleware}, mws...)
	}
	// The agentic history recorder sits just inside audit and just outside the
	// advisor. Inside audit because audit's chained record must remain the
	// outermost account of what happened; outside the advisor because the
	// advisor SPEAKS on failure while this one only WRITES, and a store that
	// missed whatever the advisor did to the outcome would be recording a
	// different command from the one that ran.
	//
	// It records every dispatched command (the TIME plane) and folds what each
	// one taught about hosts, endpoints and accounts into the entity graph (the
	// SPACE plane). Off entirely for interactive humans, and never linked into
	// cmd/bash — WireExec returns above before any of this in posix mode.
	if advisorEnabled() || hintsEnabled() {
		a := newAdvisor()
		if hintsEnabled() {
			// Observe the previous call's hints before this command can emit
			// its own. Only builtin navigation uses the pre-execution event.
			nd := newNudger(a.mem)
			mws = append(mws, nd.afterExec)
			live := processAdoption()
			opts = append(opts, interp.WithAuditHandler(func(ev interp.AuditEvent) {
				live.observe(ev.Args, ev.IsBuiltin)
				nd.onAudit(ev)
			}))
		}
		if advisorEnabled() {
			mws = append(mws, advisorHandler(a))
		}
	}
	// The command-not-found hint (notfound.go) is the reactive counterpart to
	// the advisor on the single largest class of agent shell failures: when a
	// bare name exits 127 having provably failed to resolve, it appends one
	// structured bashy-hint-v1 line (resolution tier · nearest provided name ·
	// install door). It leaves the 127 and Bash's error text untouched, is
	// silent for interactive humans (BASHY_AGENTIC gate), and never reaches the
	// posix return above or cmd/bash.
	if notFoundHintsEnabled(env) {
		mws = append(mws, notFoundHintHandler(newNotFoundHinter()))
	}
	// Learning sits just inside the advisor: it reads the same exit code, but
	// where the advisor SPEAKS on failure this one LISTENS on success. Passive,
	// stderr-silent, and it never alters an outcome.
	if learnEnabled() {
		mws = append(mws, learnHandler())
	}
	// The weave isolation guard speaks BEFORE the command, where the advisor
	// speaks after it. weave already detects that the live checkout moved while
	// a run held its workspace — but only on the read path, so the person who
	// caused it learns at the next `weave list`, by which point the run is
	// unmergeable without --force. Advisory only: one line, exit untouched.
	if weaveGuardEnabled() {
		mws = append(mws, weaveGuardHandler)
	}
	// The registered-command ring (`bashy commands add`) is the innermost rung:
	// after the applet handler so a record can never pre-empt an applet, and
	// inside every middleware above so they all see argv[0] = the registered
	// name. See registered.go.
	//
	// The @confirm rung (confirm.go) sits just outside dry-run: it decides a
	// governed operation per dispatched command — describe (--what-if), ask
	// the human, honour a pre-supplied answer, or yield exit 6 — after
	// autofix has settled the argv it describes, and outside the userland
	// handler so in-process tools are governed too. Inert unless a @confirm
	// call put its state on the context.
	// contain (contain.go) and limit (limit.go) are the last rungs: what
	// reaches them is about to run as an external child, so inside @contain it
	// is re-executed isolated and inside @limit under `bashy limit`, which
	// wraps the contained command so its guard watches that whole tree. In
	// agent mode the host floors (limit.go) judge the command first.
	mws = append(mws, outputMW, autofix.Handler(), recommend.Handler(), confirmHandler(), dryRunHandler(r), observeExec, defineSessionHandler(), gnuMakeHandler(), dagMakeHandler(), hostConvertersHandler(), macosSearchSkipHandler(), coreutilsshell.Handler(), registeredHandler(), packHandler)
	if agentModeForEnv(env) {
		mws = append(mws, hostFloorHandler())
	}
	mws = append(mws, containHandler(), limitHandler())
	return append(opts, interp.ExecHandlers(mws...))
}

// liveProbeAgent is the launcher behind `bashy agent verify --live`.
//
// It is a thin adapter, and the thinness is the point: it hands the work to
// chat.ProbeAgent, which drives the SAME Invoke path a real turn takes. A probe
// with its own launch logic could pass while production failed — and a probe that
// says "verified" about something that cannot run is worse than no probe at all.
func liveProbeAgent(ctx context.Context, agent string, timeout time.Duration) (string, string, bool) {
	status, note := chat.ProbeAgent(ctx, agent, timeout)

	// Feed the verdict back into the capability matrix, because the router's
	// operability gate was measuring the wrong thing: capability.Operable() is
	// exec.LookPath — "the binary is on disk". agy sat in that matrix at
	// operability 1.0 across 8 samples while rejecting its own model flag on every
	// single run. A binary on disk is not an operable agent, and until now nothing
	// in the fleet could tell the difference.
	//
	// Record against the CANONICAL binding, never the nickname the caller typed.
	// The matrix is keyed by tool:model precisely so that every name for an agent
	// folds into one row — write `opencode-kimi-k2.7-code` instead of
	// `opencode:kimi-k2.7-code` and you have fragmented one agent's evidence
	// across two rows, which is the thing MatrixKey exists to prevent.
	//
	// Best-effort: an unwritable matrix must not fail the verification the
	// operator actually asked for.
	key := agent
	if a, ok := fleet.New().Agent(agent); ok {
		key = a.MatrixKey()
	}
	if err := capability.RecordProbe(key, status.OK()); err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not record probe result for %s: %v\n", key, err)
	}
	return string(status), note, status.OK()
}
