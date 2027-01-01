# dhnt and bashy with vendor agent tools: what is tested

1 January 2027. Companion to
[vendor-agent-tools-by-surface.md](vendor-agent-tools-by-surface.md), which
lists the products. This page tracks whether **dhnt and bashy actually work**
in each one, and how we know.

## Status marks

| Mark | Status | Meaning |
|---|---|---|
| ✓ | **Verified** | Tested live, on a real product and account or on a dev or test host, with a date |
| ? | **Should work, not verified** | The vendor documents the route, or it passes against our fake gateway, or it inherits a verified route from the same account; no live test yet |
| ✗ | **Won't work (yet)** | The vendor offers no route we can use today (no custom connector, waitlist), or we have not built one |
| – | No product | The vendor has nothing on this surface |

The route follows the mark: **M** local MCP server (`bashy mcp serve`),
**Mr** the hosted MCP server (`https://ai.dhnt.io/mcp`), **C** the agent runs
bashy commands in a shell.

## Matrix

| Vendor / product | Terminal / CLI | Desktop | Browser | Mobile |
|---|---|---|---|---|
| **Anthropic**: Claude Code | ✓ M, ✓ C | – | – | – |
| Anthropic: Claude apps (chat, Cowork, Code tab) | – | ? M, ? Mr | ✓ Mr | ? Mr |
| Anthropic: Claude Duet | – | – | ✓ Mr | ✓ Mr |
| **OpenAI**: Codex CLI | ? M, ✓ C | ? M (Codex in the ChatGPT app) | ✗ (Codex Cloud: route not built) | ✗ (Codex Cloud: route not built) |
| OpenAI: ChatGPT apps | – | ? M, ? Mr | ✓ Mr | ? Mr |
| OpenAI: dots | – | ? Mr | ✓ Mr | ✓ Mr |
| **Google**: Antigravity CLI (agy) | ✓ M, ✓ C | ? M (Antigravity app) | ✗ (remote agents: route not built) | ✗ (remote agents: route not built) |
| Google: Gemini | – | ✗ (no custom apps in the desktop app) | ? Mr | ? Mr |
| Google: Gemini Spark | – | ✗ (not built) | ? Mr | ? Mr |
| **Meta**: Muse (terminal agent) | ✓ M, ✓ C; ? Mr | ✗ (no route) | ✗ (no route) | ✗ (no route) |
| Meta: Meta AI and the Muse consumer apps | – | ✗ waitlist | ✗ waitlist | ✗ waitlist |
| **GitHub Copilot CLI** | ? M, ? Mr | – | – | – |
| **Grok Build CLI** | ? M, ? Mr | – | – | – |
| Grok web | – | – | ? Mr | – |
| **Shopify Shell** ([guide](https://github.com/dhnt/examples/blob/main/shopify-shell/README.md)) | – | ? Mr (macOS) | ? Mr | – |
| **OpenCode** | ✓ M, ✓ C | ? M | ? M | ✗ (no route) |
| **Z.ai / GLM**: ZCode | ? M (generic MCP setup) | ? M | ? M | – |
| Z.ai: AutoGLM | – | – | – | ✗ (no MCP route known) |

## Evidence

| Product and surface | Status | Evidence |
|---|---|---|
| Claude Code, terminal | ✓ M, ✓ C | Live daily (2026-12-09). Re-checked 2027-01-01 on v1.0.0-rc.71-dev (Claude Code 2.1.355) in an isolated home: `install-agent claude --all --yes` + `claude mcp get bashy` pass; a separate local stdio MCP `todo list` call returned seven made-up todos on the same date (check 1); sprint/todo start and cross-tool handover pass (checks 3, 5); `today` lagged on pending approvals while `sprint agenda` refreshed (repaired, check 2); `approve show` and unseated-agent refusal pass, live human allow/deny awaits an attended terminal or signed-in page (check 4) |
| Claude chat, web | ✓ Mr | Live check 2026-12-01 (vendor ranking): custom connector connects and is called; in-chat cards not yet shown live |
| Claude Duet, web | ✓ Mr | Owner's live test 2026-12-08: today answered from Duet through the Claude account connector. The person had to say "use the dhnt connector" once |
| Claude Duet, mobile | ✓ Mr | Owner's live test on the phone, 2026-12-09: works through the same account connector |
| Claude desktop, mobile | ? | Documented (2026-12-04 and 2026-12-08); the connector is shared by the account, not yet tested on these surfaces |
| ChatGPT, web | ✓ Mr | Live check 2026-12-01: the connected plugin is seen and called; in-chat cards not yet shown live |
| dots, web | ✓ Mr | Owner's live test 2026-12-08: dots answered through `run` after hub v0.18.100 generated the missing idempotency key |
| dots, mobile | ✓ Mr | Owner's live test on the phone, 2026-12-09: works through the same account connector |
| ChatGPT desktop and mobile, dots desktop | ? | Inherit the account's connector (documented 2026-12-04 to 2026-12-08); dots on the phone now verified, which makes ChatGPT mobile likely |
| Codex CLI, terminal | ? M, ✓ C | Fleet codex workers run bashy commands (✓ C). Configured (1 Jan 2027), a local tool call not shown yet, on v1.0.0-rc.71-dev (Codex CLI 0.177.4) in an isolated home: `install-agent codex --all --yes` wrote `[mcp_servers.bashy]` and `codex mcp list` reports `enabled` (configuration listing only, check 1; login-shell shim still requires manual `/etc/shells` + `chsh`); sprint/todo and cross-tool handover pass (checks 3, 5); check 2 `today` lag repaired; check 4 human allow/deny awaits an attended terminal or signed-in page |
| Codex Cloud (web, mobile) | ✗ | Designed only: the hub connector inside a cloud session is not built or checked |
| Antigravity CLI (agy), terminal | ✓ M, ✓ C | Local stdio and loopback HTTP verified with agy 1.5.25 on macOS, 2026-12-06 (story 9a47658f9127). The stdio configuration was re-checked 2027-01-01 on v1.0.0-rc.71-dev (agy 1.6.5) in an isolated home: `install-agent agy --all --yes` and `agy mcp list` (`bashy stdio enabled`) pass; a separate local stdio MCP `todo list` call returned seven made-up todos on the same date (check 1; HTTP evidence remains dated 2026-12-06); sprint/todo and cross-tool handover pass (checks 3, 5); check 2 `today` lag repaired; check 4 human allow/deny awaits an attended terminal or signed-in page; remote sign-in unverified |
| Gemini and Spark, web and mobile | ? Mr | Google documents custom Connected Apps (re-checked 2026-12-03); the live check is owed after this release |
| Muse (terminal agent) | ✓ M, ✓ C; ? Mr | Local stdio and loopback HTTP verified 2026-12-06 (story 676c08bd0974); the muse workers run bashy commands; remote sign-in passes against the fake gateway only; 2027-01-01 five-check run: not run (no quota until 4 January) |
| Meta AI | ✗ | No custom connector by URL on any plan; Meta AI Connectors early access applied for (live 2026-12-01) |
| GitHub Copilot CLI | ? M, ? Mr | [GitHub MCP setup](https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-mcp-servers). Copilot 1.0.125 wrote a test HTTP endpoint in an isolated home on 2026-12-14. Use `bashy connect --gateway copilot --cli` for hosted access. Sign-in and calls pending. |
| Grok Build CLI | ? M, ? Mr | [Grok Build MCP setup](https://docs.grok.com/build/features/mcp-servers). Grok 2.0.21 wrote a test HTTP endpoint in an isolated home on 2026-12-14. 2027-01-01: offline `install-agent grok --all --yes` and `--check` passed in an isolated home; Grok CLI not installed on test host. Sign-in and calls pending. |
| Grok web | ? Mr | [Custom connectors](https://docs.grok.com/grok/connectors) require a public endpoint. `bashy connect --gateway grok --guide` provides the steps. Documentation checked 2026-12-14. |
| OpenCode | ✓ M, ✓ C | Local stdio verified 2027-01-01 by a real MCP `todo list` call returning seven made-up todos, on v1.0.0-rc.71-dev (OpenCode 1.18.35) in an isolated home: `install-agent opencode --all --yes` wrote `opencode.json` and `opencode mcp list` reported (`✓ bashy connected`, check 1; no turn hook, stderr unread hint fallback); sprint/todo and cross-tool handover pass (checks 3, 5); check 2 `today` lag repaired; check 4 human allow/deny awaits an attended terminal or signed-in page |
| ZCode | ? M | Takes standard MCP server configuration; no bashy recipe or live test yet |

## Five-check summary (2027-01-01, v1.0.0-rc.71-dev)

Each terminal tool ran sequentially in an isolated home and shared practice
sprint on macOS arm64 (no live settings or sign-ins copied). Check 1 records
configuration and connection status from the first run, plus a separate
2027-01-01 local stdio call check: Claude, OpenCode and agy each returned seven
made-up todos through MCP `todo list`. Codex is configured; a local call is
not shown. Shell-command checks do not establish MCP calls. Older HTTP evidence
keeps its original date; no HTTP retest is claimed:

| Tool (version) | 1. Connect | 2. What needs me | 3. Start task in sprint | 4. Approval allow + refuse | 5. Handover |
|---|---|---|---|---|---|
| Claude Code (2.1.355) | ✓ Local stdio call (`todo list`; seven made-up todos) | Fixed (`today` hid pending approvals while `sprint agenda` lagged) | ✓ (`sprint` thread records tool/model; `todo show` omits actor) | Partial (read + refusal pass; live person allow/deny awaits attended terminal/page) | ✓ (continued Codex task on sprint #1) |
| Codex CLI (0.177.4) | Configured; local call not shown (`codex mcp list` enabled; login-shell shim needs manual `chsh`) | Fixed (same `today` lag) | ✓ (same) | Partial (same) | ✓ (continued agy task on sprint #1) |
| OpenCode (1.18.35) | ✓ Local stdio call (`todo list`; seven made-up todos; no turn hook, stderr hint fallback) | Fixed (same `today` lag) | ✓ (same) | Partial (same) | ✓ (continued Claude task on sprint #1) |
| Antigravity CLI / agy (1.6.5) | ✓ Local stdio call (`todo list`; seven made-up todos; PATH shim dir; stale `agy-gemini3.8-flash` rejected by 1.6.5) | Fixed (same `today` lag) | ✓ (same) | Partial (same) | ✓ (continued OpenCode task on sprint #1) |
| Muse | not run (no quota until 4 January) | not run | not run | not run | not run |
| Grok Build CLI | offline config only (CLI not installed on test host) | not run | not run | not run | not run |

Desktop, browser and vendor phone-app checks (Claude, ChatGPT/dots, Gemini)
require the owner's live signed-in session and remain open; Muse, agy and
OpenCode have no usable vendor phone route (`no route`).

## Next checks

In order of value for the first public release:

1. **Human approval check (check 4) & Muse re-run**: complete one allow and one refuse in an attended terminal or signed-in console page, and run Muse after 4 January when quota resets.
2. **Hosted web, desktop and mobile checks**: run the live connector checks for Claude/Duet, ChatGPT/dots and Gemini/Spark with the owner's signed-in browser/phone.
3. **Local MCP calls**: Codex remains unverified for local calls; Claude, OpenCode and agy passed the separate 2027-01-01 stdio call check.
4. **ZCode and Grok Build CLI**: live local check once the Grok CLI is installed; add a ZCode recipe.
5. **Meta AI**: re-check the connector waitlist.

## How to update this page

The source of truth is bashy's per-vendor recipes,
`internal/agentos/connect_recipes.yaml`. Each surface there records its route
(`door`), its level on the ladder (L0 catalog, L1 connects, L2 zero-touch,
L3 in-chat UI, L4 collaboration, L5 listed, from
`docs/vendor-ranking-2026-12.md`), and whether its evidence is `docs DATE` or
`live DATE`. When a check runs, update the recipe first, then the mark here,
with the date and how it was tested.
