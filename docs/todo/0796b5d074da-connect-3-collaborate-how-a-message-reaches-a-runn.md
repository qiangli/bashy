---
id: 0796b5d074da
kind: spike
title: 'connect 3: collaborate: how a message reaches a running session, per tool (turn hook or stated fallback) for agy, muse and opencode'
seq: 3430
status: done
priority: p1
created: 2026-12-07T12:59:12.810364Z
assignee: claude-fable5.2
sprint: 809
sprint_id: 26f045c7-76e7-5005-87c6-c130df37150b
sprint_title: 'Discover, connect, collaborate: one view and one step for every agent tool on a host'
closed: 2026-12-07T19:04:34.085005Z
closed_by: claude-fable5.2
---

The inbox turn hook exists for claude and codex only; install-agent reports hooks 'not supported' for agy, muse and opencode, so a message sent to one of those waits until the agent happens to run bashy inbox. Spike, per tool, at source and in the tool's current documentation: does it offer a session-start or per-turn hook, a plugin point, or a rules file that is read every turn. Deliver: one data row per tool in the parts table (hook kind, or the fallback and its limit), a hook writer where the tool has a real hook point, and the --check text saying which it is. No vendor branch in Go beyond the writers table pattern. Sprint 801 stories M3 and G3 prove the MCP and skill parts for muse and agy with real executables; this story is only the inbox channel.

## Findings (2026-12-07)

| Tool | Hook / event | Settings file | Output form accepted | Verified how | Plainly unverified |
|---|---|---|---|---|---|
| `agy` (`1.5.25`, alias `antigravity`) | `SessionStart` + `PreInvocation` command hooks under a named top-level key (`"bashy-inbox"`), flat handler arrays (`[{"type":"command","command":"...","timeout":30}]`) | User: `~/.gemini/config/hooks.json`; `--project`: `.agents/hooks.json` | JSON object on stdout on **every** invocation (`bashy inbox-hook --format inject-steps`): `{"injectSteps":[{"systemMessage":{"systemMessage":"<hint>"}}]}` when mail waits; `{}` when quiet (`exa.hooks_pb.SessionStartHookResult` / `PreInvocationHookResult` protojson) | Read from `agy`'s built-in documentation (`agy-customizations/SKILL.md` and `docs/hooks.md`), embedded CLI changelog (`~/.gemini/config/hooks.json`), and compiled `exa.hooks_pb` protobuf descriptors in the `agy` `1.5.25` binary | Not verified by running a live `agy` turn (`agy` has no offline echo provider, is signed out on this host, and Sprint 809 runs no metered model turns) |
| `muse` (`Muse Code 1.4.3`) | `SessionStart` + `UserPromptSubmit` command hooks under `"hooks"` (`{"SessionStart":[{"hooks":[{"type":"command","command":"...","timeout":30}]}],"UserPromptSubmit":[...]}`) | User: `$XDG_CONFIG_HOME/muse/settings.json` (`~/.config/muse/settings.json`, `"schema_version": 1`); `--project`: `.muse/hooks.json` (trusted workspace; `.muse/settings.json` is not loaded) | `additional-context` (`{"hookSpecificOutput":{"hookEventName":"<event>","additionalContext":"<hint>"}}` with matching `hookEventName` when mail waits; empty stdout when quiet) | **Verified by running `muse` `1.4.3`** (`muse-bin-1.4.3-R5018.1 exec --provider echo` in an isolated temp `HOME` and workspace): both `muse/settings.json` and trusted `.muse/hooks.json` fired `SessionStart` and `UserPromptSubmit` on stdin JSON (`hook_event_name`) and logged `hook.execution.terminal` `status="completed" error_bytes=0` for matching `hookSpecificOutput.additionalContext` and for empty stdout | Live `meta`-provider LLM prompt consumption of `additionalContext` (the `echo` provider does not call a remote model; no metered model run) |
| `opencode` (`v2.4.1` on host / fleet-pinned `v1.18.35`) | **None** — no settings-file turn-boundary shell command hook (`AGENTS.md` / `instructions` load at session start, and `plugins` are JS/TS modules inside the shared background OpenCode service) | None for hooks (`opencode.json` wires `shell` and `mcp`; skills export to `skills/bashy`) | N/A — **stated fallback**: stderr unread hint on the session's next `bashy` shell command, and the message is read at the tool's next `bashy inbox` (limit: waits until the session runs a `bashy` command or `bashy inbox`) | Read from OpenCode's embedded V2 configuration/plugin guide and schema definitions in `/opt/homebrew/bin/opencode` (`v2.4.1`; Claude hook strings in the bundle belong to its `@anthropic-ai/claude-agent-sdk` dependency, not `opencode.json`) | A custom background-service JS/TS plugin package for OpenCode was not built or run (outside `install-agent`'s settings-file writers; no pretend hook) |
