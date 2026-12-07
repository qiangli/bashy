---
id: 01a232ad-f469-7c35-884a-3180f1292725
seq: 50
form: page
type: runbook
title: 'Inventory: what is installed, and what is left for the fullest dhnt.io experience'
description: 'Take stock of a computer for dhnt/bashy (agents, outpost pairing, the bashy live extension, browsers, vendor desktop apps, CLI agents, the assistant connector) with bashy inventory or by hand per OS, then recommend what to add, in order. WHEN an agent helps a person set up or check their machine (keywords: inventory, what is installed, check setup, recommend, fullest experience, desktop, TUI, extension)'
tags:
    - inventory
    - onboarding
    - setup
status: candidate
evidence: '2026-12-01: bashy --bashsharp examples/inventory/inventory.bsh on macOS printed 15 rows and ''Fullest dhnt.io experience: 11 of 15 in place''; registered in bashy-defaults DEFAULT_COMMANDS (examples/defaults tests pass).'
source:
    tool: claude
created: "2026-12-01T17:36:30Z"
---

The checklist toward **the fullest dhnt.io experience**: an agent (free, or a vendor assistant), this
computer paired with the person's account, the bashy live browser extension, the assistant connected to
dhnt, and the desktop apps the person wants. For agents of any vendor's tool helping a person, and for
people. The map of the whole path: `start-here`.

## With bashy: one command

```sh
bashy inventory
```

Read-only. It prints a table (ITEM, STATUS, DETAIL, NEXT kb page) for bashy, outpost pairing, the
browser extension, Chromium browsers, the ChatGPT/Claude/Gemini/Meta AI desktop apps, the CLI agents
(codex, claude, agy, muse, opencode), the free agent and the assistant connector, and ends with
"Fullest dhnt.io experience: N of M in place". `bashy inventory --json` gives the same as one JSON object
(schema `bashy-inventory-v1`). The skill-script is `examples/inventory/inventory.bsh`.

The browser extension check is local and exact: installed means a Chrome, Edge or Brave profile holds
bashy live (the store copy's `Extensions/lfbmlehkecabhobacnppikmhgmpnfclm` folder, or an unpacked copy
named in the profile preferences; nothing else is read), connected means the local bashy hub reports
`extension_connected=true`. Not installed: recommend installing it. Installed but not connected: check
`bashy browser hub status` (it lists every connected browser profile); extension 0.15.0 or newer
connects by itself, an older one needs Connect this tab in its popup. Steps: `bashy-live-browser-extension`.

It also reads the default browser (macOS LaunchServices `https` handler, Linux `xdg-settings get
default-web-browser`, Windows `https` UserChoice ProgId) and aims the recommendation there: a Chromium
default (Chrome, Edge, Brave) gets the extension first; when the copy is in another browser it suggests
adding one to the default too (optional); a Safari or Firefox default cannot run it, so the
recommendation goes to an installed Chromium browser.

Checks are gradual: some become possible only after a prerequisite is in place. A row whose
prerequisite is missing says `blocked` and names it (the browser extension needs a Chromium browser; the
assistant connector needs a dhnt account), and opens up on a later run. "Next step:" names the first row
that can be done now; optional rows (desktop apps) come only when nothing required is left.

## Without bashy: check by hand

| Item | macOS | Linux | Windows (PowerShell) |
|---|---|---|---|
| bashy | `bashy --version` | same | same |
| outpost paired | `outpost status --json` (has a `cloudbox` block) | same | same |
| Chromium browser | `ls /Applications \| grep -iE 'chrome\|edge\|brave\|chromium'` | `command -v google-chrome chromium microsoft-edge brave-browser` | `Test-Path "$env:ProgramFiles\Google\Chrome\Application\chrome.exe"` (Edge: `msedge.exe` under `${env:ProgramFiles(x86)}\Microsoft\Edge\Application`) |
| bashy live extension | `ls -d ~/Library/Application\ Support/Google/Chrome/*/Extensions/lfbmlehkecabhobacnppikmhgmpnfclm` (Edge: `Microsoft Edge`); connected: the extension icon shows Connected | `ls -d ~/.config/google-chrome/*/Extensions/lfbmlehkecabhobacnppikmhgmpnfclm` | `Test-Path "$env:LOCALAPPDATA\Google\Chrome\User Data\*\Extensions\lfbmlehkecabhobacnppikmhgmpnfclm"` |
| desktop apps | `ls /Applications \| grep -iE 'chatgpt\|claude\|gemini\|meta'` | `dpkg -s claude-desktop` (and the vendor's Linux package) | `winget list --name ChatGPT` (Claude, Gemini) |
| CLI agents | `codex --version`, `claude --version`, `opencode --version` | same | same |
| assistant connector | ask the assistant: "call the dhnt hosts tool and show the result" | same | same |

## What to recommend, in order

1. **An agent that works.** None: the free path, `get-a-free-ai-agent-with-bashy-no-account-no-key`.
2. **bashy, and this computer paired** with the person's own account: `start-here` steps 3 and 4.
3. **The assistant connected to dhnt:** `connect-vendor-agent-uis`.
4. **The bashy live browser extension** (saves time on online forms): `bashy-live-browser-extension`.
5. **Desktop apps** the person wants: `install-a-vendor-assistant-s-desktop-app-dots-duet-spark-muse-an`.

Show the person the table as it is, recommend at most three next steps, and ask before each install,
sign-in or approval. Rerun the inventory afterwards to confirm.
