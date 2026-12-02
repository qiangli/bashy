---
id: 01a23291-a072-7a0a-957d-c81a881b3fdc
seq: 46
form: page
type: runbook
title: Check and upgrade vendor assistant desktop apps and CLI agents (macOS, Windows, Linux)
description: 'Find the installed version of ChatGPT, Claude, Gemini or Meta AI desktop apps and of the CLI agents bashy runs (codex, claude, agy, muse, opencode), and upgrade them, per OS. WHEN an agent of any vendor''s tool helps a person check or upgrade, or a tool checks itself (keywords: version, upgrade, update, winget, defaults read, dpkg, bashy tool verify, pin)'
tags:
    - vendor-assistants
    - desktop
    - cli
    - version
    - upgrade
status: candidate
evidence: '2026-12-01: bashy tool verify/show checked live (claude PATH 2.1.331 vs pin 2.1.325); defaults read on Claude.app returned 1.46388.4; managed CLI download path read from yoke pkg/agentlaunch/managed.go and pkg/binmgr.'
source:
    tool: claude
created: "2026-12-01T17:05:34Z"
---

> **No AI agent, subscription or key yet?** Start with kb page `get-a-free-ai-agent-with-bashy-no-account-no-key`:
> install bashy, then `bashy opencode --model big-pickle` (free, no sign-in).

For agentic tools of any vendor (Claude Code, Codex, Gemini CLI, Cursor, Copilot, OpenCode, Muse, ...)
helping a person, and for those tools checking themselves: how to find out which version of a vendor
assistant's desktop app or CLI agent is on this computer, and how to upgrade it, on macOS, Windows and
Linux. Install steps: kb page `install-a-vendor-assistant-s-desktop-app-dots-duet-spark-muse-an`.
Connecting to bashy: kb page `connect-vendor-agent-uis`.

## Desktop apps (ChatGPT for dots, Claude for Duet, Gemini for Spark, Meta AI for Muse)

Find and read the installed version:

| OS | Command |
|---|---|
| macOS | `ls /Applications \| grep -iE 'chatgpt\|claude\|gemini\|meta'`, then `defaults read "/Applications/<App>.app/Contents/Info" CFBundleShortVersionString` (for example `Claude.app`) |
| Windows | `winget list --name ChatGPT`, `winget list --name Claude`, `winget list --name Gemini` (PowerShell) |
| Linux | `dpkg -s claude-desktop \| grep '^Version'` (Debian/Ubuntu); `rpm -q <package>` (Fedora); `pacman -Q <package>` (Arch) |

Upgrade:

- macOS and Windows: the apps update themselves; to force it, use the app menu's "Check for Updates"
  or reinstall from the vendor download page (links in the install page). On Windows with winget:
  `winget upgrade --name <App>`.
- Linux: through the package manager, for example
  `sudo apt update && sudo apt install --only-upgrade claude-desktop`.
- Upgrading is the person's action: ask first, and say which version will be replaced.

## CLI agents run by bashy (codex, claude, agy, muse, opencode)

bashy downloads a pinned, checksum-verified build of each CLI on first use (its own cache, no npm,
vendor self-update off), so a host may carry two copies: the person's own (on PATH) and bashy's pin.

| Question | Command |
|---|---|
| Which tools, and are they usable here? | `bashy tool list`, `bashy tool verify [NAME]` (shows the version it found) |
| Which version does bashy pin? | `bashy tool show NAME` (`cli.managed.version`) |
| Upgrade bashy's pin | update bashy (`bashy update`); pins move with bashy releases |
| Use a specific build instead | `bashy tool install NAME --source PATH --version V`, or `BASHY_TOOL_BINARY_<NAME>=PATH` |
| Sign in (per host, never automatic) | the tool's own login, for example `codex login --device-auth`, `muse login`, `claude` then `/login` |

bashy's own TUI (`bashy ycode`, agent genie) is part of bashy: `bashy --version` is its version, and
`bashy update` upgrades it.

## For agents

- Report versions as found (command and output); never guess "latest".
- On a mismatch between the person's PATH copy and bashy's pin, say which one bashy will run
  (the pin, unless `cli.binary` or `BASHY_TOOL_BINARY_<NAME>` points elsewhere).
- Upgrades, installs and sign-ins are the person's decisions; ask first.
