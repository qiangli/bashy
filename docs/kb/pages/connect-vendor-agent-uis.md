---
id: 01a23104-0caa-7668-b690-4b7c69896745
seq: 32
form: page
type: runbook
title: Connect a person's vendor agent UI (ChatGPT/dots, Claude/Duet, Gemini/Spark, Meta/Muse) to the dhnt MCP gateway
description: 'When an agent helps a person add the dhnt/bashy MCP connector to ChatGPT, Claude, Gemini or Meta AI, or diagnoses a failed vendor connect: per-vendor paths, consent rules, live-mode tricks, known gaps (verified 2026-12-01)'
tags:
    - vendor-gateway
    - mcp
    - oauth
    - browser-live
    - connect
status: candidate
evidence: 'Live recon with the owner 2026-12-01 in Chrome live mode: ChatGPT and dots and Claude hosts call PASS; Gemini DCR refused (allowlist fix pending release); Meta has no custom connectors. Recorded on umbrella Sprint 767 thread.'
source:
    tool: claude
created: "2026-12-01T09:51:18Z"
---

# Connect a person's vendor agent UI to the dhnt MCP gateway

The gateway is `https://ai.dhnt.io/mcp`: Streamable HTTP, OAuth 2.1 with PKCE and dynamic client registration (DCR). CIMD comes later (Sprint 767 V4). Every vendor below was checked live on 2026-12-01 in the person's own logged-in Chrome, driven by `bashy browser --mode live`.

## Rule: the person makes the trust decisions
An agent may open settings, fill in the URL and name, and run a read-only test. The person must do these themselves:
- tick or confirm the vendor's "custom/unreviewed server" risk notice;
- sign in and approve on the dhnt consent page;
- answer any onboarding that sets data-use choices.

Never type their credentials. Never pick "Always allow" for them.

## Per-vendor steps

| Vendor | Path | Notes |
|---|---|---|
| ChatGPT (also dots) | Settings > Plugins > Browse directory > **Add** > **Add custom MCP server** > Name, Description, Server URL (Auth: OAuth, prefilled) > person ticks "I understand" > Create as a plugin > **plugin page > Connect** (the OAuth step) | Two steps: before Connect, chat reports `{"plugins":[]}`. ChatGPT discovers DCR and notes that CIMD is unavailable. A dot inherits the account plugin with no extra step. "Continue to <name>" only opens the server's home page. The same Add menu has "Upload plugin archive". |
| Claude (claude.ai) | Plugins (`/plugins/yours`) > **Add** > **Add custom connector** > Name + URL > Continue > page 2: "Sign in now" (Detected), "Register automatically" (DCR, Detected) > Add > dhnt approve | The first use of each tool asks Allow once / Always allow. Claude Duet (`/duet`) is a waitlisted research preview. |
| Gemini (also Spark) | `gemini.google.com/apps` (redirects to `/customize/connectors`) > **+ Custom** > "Connect to an MCP server" > URL > Next | The callback is per Google account: `https://oauth-redirect.googleusercontent.com/r/user_bound_custom-mcp-<google-user-id>-<server-host>`. The gateway allowlist needs a prefix entry for it; the fix ships with the next release. Before that ships, Gemini shows "The Google redirect URL was rejected by the server". The documented `vertexaisearch.cloud.google.com/oauth-redirect` callback is Gemini Enterprise only. |
| Meta AI (also Muse) | Settings > Apps lists only Meta's own connectors | There is no custom connector by URL. Third parties apply to the Meta AI Connectors early-access program (dev.meta.ai/products/connectors). Application submitted 2026-12-01. |

## The test after connecting
Ask the assistant: "Use the dhnt / bashy connector: list my bashy hosts (call its hosts tool, read-only) and report exactly what it returned." A pass is `{"route":"pull","state":"done",...}` with the host list.

## Live-mode gotchas
- Radix dropdown triggers (Meta's avatar menu, ChatGPT's Add) ignore synthetic clicks. Focus the trigger, then press `keyboard-press Enter`, which is trusted. ChatGPT's Add opened via Tab from the search box, then Enter. Inside the menu use ArrowDown and Enter.
- `navigate` with no tab id may open a new tab. Check `tabs` (the `*` marks the active one).
- Some screenshots catch the previous page. Re-check `tabs` before concluding where an OAuth window went.
- A "Copy" button clicked by CDP does not reach the system clipboard. Ask the person to paste, or find the value in documentation.
- Forms the browser half-fills, or with custom radio/combobox widgets: open a `bashy browser copysheet` beside the page and let the person finish.

## Related
Sprint 767 V13 (zero-touch connect: agent self-connect, `bashy connect` recipes, connect sheet); the bashy live extension (Chrome Web Store item lfbmlehkecabhobacnppikmhgmpnfclm).
