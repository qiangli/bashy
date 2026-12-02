---
id: 01a2329c-018d-744d-b92f-fead467cbb09
seq: 47
form: page
type: runbook
title: Get a free AI agent with bashy (no account, no key)
description: 'Two commands give a person with no AI subscription a working agent: install bashy, then bashy opencode (OpenCode''s free models, no sign-in). Also a table of other agent CLIs with free access. WHEN someone has no AI agent yet, or an agent must bootstrap a person from zero (keywords: free, no subscription, no API key, first agent, chicken and egg, opencode, big-pickle)'
tags:
    - free
    - bootstrap
    - opencode
    - vendor-assistants
status: candidate
evidence: '2026-12-01: pinned opencode 1.18.35 from an empty HOME answered with opencode/big-pickle, mimo-v2.6-flash-free and nemotron-3.5-lightning-free (six other -free ids failed); research of vendor pricing pages the same day; bashy passthrough installs the pin (bashy 513bed36), binding opencode-free (yoke ef663386).'
source:
    tool: claude
created: "2026-12-01T17:16:54Z"
---

Start here when the person has NO AI agent, subscription or API key. Using an AI agent to install the
first AI agent is a chicken-and-egg problem: the first step is one command the person types, and it
brings a free agent with it. For agents of any vendor's tool helping a person, and for people reading
directly.

## Two commands, no account, no key

| OS | 1. Install bashy | 2. Start a free agent |
|---|---|---|
| macOS, Linux | `curl -fsSL https://dhnt.io/install.sh \| sh -s -- --no-service` | `bashy opencode --model big-pickle` |
| Windows (PowerShell) | `& ([scriptblock]::Create((irm https://dhnt.io/install.ps1))) -NoService` | `bashy opencode --model big-pickle` |

bashy downloads a pinned, checksum-verified opencode on first use (no npm, nothing else to install).
OpenCode serves free models with no sign-in. Always name the free model: with no `--model`, opencode
picks its own default, which may be a paid provider whose key happens to be in the environment. One-shot,
for scripts and other agents:

```sh
bashy opencode -- run --model opencode/big-pickle "Summarize this folder"
```

Free models that answered with no account on 2026-12-01: `opencode/big-pickle`,
`opencode/mimo-v2.6-flash-free`, `opencode/nemotron-3.5-lightning-free`. The list rotates; see the
current one with `bashy opencode -- models opencode`. The bashy fleet binding for scripted work is
`opencode-free` (`bashy agent list`).

**Before using a free model:** the vendor calls them limited-time with no published quota, and some free
models keep prompts to improve models. Keep confidential code and data off them; for that, use a paid
plan or a local model (`bashy ollama`).

## Other free options (checked 2026-12-01)

| Tool | Free access | Sign-in |
|---|---|---|
| OpenCode | yes: built-in free models, no published quota | none |
| Kilo Code CLI | yes: "Auto Free" router and free models | none stated |
| Antigravity CLI (Google) | limited weekly quota (Gemini CLI free users moved here 2026-06-18) | personal Google account |
| GitHub Copilot CLI | limited allowance on Copilot Free (usage-based since 2026-06-01) | GitHub account |
| Codex CLI | limited on ChatGPT Free | ChatGPT account |
| Kiro CLI (was Amazon Q Developer CLI) | 50 credits/month | social login or AWS Builder ID |
| Cursor CLI | limited on Hobby | Cursor account |
| Claude Code, Muse Code, Kimi Code, Qwen Code (free tier closed 2026-04-15) | no | n/a |

Quotas change often; check the vendor's pricing page before relying on one.

## Next

- Connect the agent (or any vendor assistant) to your machines and apps: kb page `connect-vendor-agent-uis`.
- Desktop apps: kb page `install-a-vendor-assistant-s-desktop-app-dots-duet-spark-muse-an`.
- Versions and upgrades: kb page `check-and-upgrade-vendor-assistant-desktop-apps-and-cli-agents-m`.
