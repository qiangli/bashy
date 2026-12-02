---
id: 01a2328f-c3bd-7c06-a5f0-86f39eedcdeb
seq: 45
form: page
type: runbook
title: Install a vendor assistant's desktop app (dots, Duet, Spark, Muse) and connect it to bashy
description: 'Which desktop app hosts each always-on vendor assistant on macOS, Windows and Linux, where to download it, and how to connect it to bashy: the remote connector or a local bashy mcp serve server. WHEN a person or agent wants dots, Duet, Spark or Muse on a desktop with bashy (keywords: desktop app, ChatGPT, Claude Desktop, Gemini, Meta AI, local MCP, stdio)'
tags:
    - vendor-assistants
    - desktop
    - mcp
    - connect
status: candidate
evidence: Vendor download and help pages checked 2026-12-01 (catalog desktop entries, bashy da626556, 7 URLs 200); bashy mcp serve answered initialize over stdio 2026-12-01.
source:
    tool: claude
created: "2026-12-01T17:03:32Z"
---

> **No AI agent, subscription or key yet?** Start with kb page `get-a-free-ai-agent-with-bashy-no-account-no-key`:
> install bashy, then `bashy opencode --model big-pickle` (free, no sign-in).

For agentic tools of any vendor helping a person (Claude Code, Codex, Gemini CLI, Cursor, Copilot,
OpenCode, Muse, ...), and for those tools themselves: install the desktop app of an always-on vendor
assistant and connect it to bashy. Versions and upgrades: kb page
`check-and-upgrade-vendor-assistant-desktop-apps-and-cli-agents-m`. The assistants
live inside their vendor's app: **dots** in ChatGPT, **Duet** in Claude, **Spark** in Gemini, **Muse**
in Meta AI. Install the host app for your OS, sign in with the account that has the assistant, then
connect bashy. Facts below come from the vendor assistant catalog (`bashy connect --gateway CLIENT`
prints the current entry; `https://ai.dhnt.io/connect.json` serves it) and were checked from vendor
pages on 2026-12-01; re-check the vendor page when a step does not match.

## Which app, per OS

| Assistant | Host app | macOS | Windows | Linux | Runs local MCP servers |
|---|---|---|---|---|---|
| dots | ChatGPT desktop app | yes (macOS 14+) `https://chatgpt.com/download/` | yes (installer, or `winget install --id 9PLM9XGG6VKS -s msstore`) | preview (Ubuntu 24.04/26.04, Debian 13, Fedora 43/44, Arch; x64, ARM64) `https://learn.chatgpt.com/docs/linux/linux-app` | yes |
| Duet | Claude Desktop | yes `https://claude.com/download` | yes (x64, ARM64) | beta (Ubuntu 22.04+, Debian 12+; `apt install claude-desktop`) `https://code.claude.com/docs/en/desktop-linux` | yes |
| Spark | Gemini desktop app | yes (Apple silicon, macOS 15+) `https://gemini.google/desktop/` | yes (Windows 10+) | none | not documented |
| Muse | Meta AI desktop app | yes `https://ai.meta.com/meta-ai/download/` | none | none | not documented |

Where an app does not exist for your OS, use the assistant in the browser; nothing below needs the
desktop app.

## Connect it to bashy

Two routes; use either or both.

1. **Remote connector (every app, every OS).** Add `https://ai.dhnt.io/mcp` as a custom connector in
   the assistant's settings and approve the dhnt sign-in. Steps per vendor: kb page
   `connect-vendor-agent-uis`, or `https://ai.dhnt.io/connect`. It reaches all your hosts.
2. **Local server (apps that run local MCP servers).** The app starts bashy on the same computer:
   add a local (stdio) MCP server whose command is `bashy mcp serve`.
   - ChatGPT desktop app: Settings > MCP servers > add a server > STDIO, command `bashy`, arguments
     `mcp serve`. The list is shared with the Codex CLI (`~/.codex/config.toml`), so
     `codex mcp add bashy -- bashy mcp serve` configures both.
   - Claude Desktop: Settings > Developer > Edit Config, add under `mcpServers`:
     `"bashy": {"command": "bashy", "args": ["mcp", "serve"]}`; restart the app.
   Commands then run on this computer directly, without a round trip through the remote connector.

## For agents

- Installing an app, signing in, adding a server and approving consent are the person's actions. Ask
  first; continue with the remote connector in the browser if they decline.
- Detect the OS with `uname -s` (or `$env:OS` on Windows) and give only that OS's row, plus the
  browser fallback.
- Verify: ask the assistant to call the `hosts` tool (remote) or run `bashy --version` through the
  local server, and report the real tool result.
- "not documented" means the vendor's pages do not say; do not promise local servers for that app.
