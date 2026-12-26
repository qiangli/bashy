# dhnt and bashy with vendor agent tools: what is tested

14 December 2026. Companion to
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
| **OpenAI**: Codex CLI | ✓ C, ? M (L2 route recorded) | ? M (Codex in the ChatGPT app) | ✗ (Codex Cloud: route not built) | ✗ (Codex Cloud: route not built) |
| OpenAI: ChatGPT apps | – | ? M, ? Mr | ✓ Mr | ? Mr |
| OpenAI: dots | – | ? Mr | ✓ Mr | ✓ Mr |
| **Google**: Antigravity CLI (agy) | ✓ M | ? M (Antigravity app) | ✗ (remote agents: route not built) | ✗ (remote agents: route not built) |
| Google: Gemini | – | ✗ (no custom apps in the desktop app) | ? Mr | ? Mr |
| Google: Gemini Spark | – | ✗ (not built) | ? Mr | ? Mr |
| **Meta**: Muse (terminal agent) | ✓ M, ✓ C; ? Mr | ✗ (no route) | ✗ (no route) | ✗ (no route) |
| Meta: Meta AI and the Muse consumer apps | – | ✗ waitlist | ✗ waitlist | ✗ waitlist |
| **GitHub Copilot CLI** | ? M, ? Mr | – | – | – |
| **Grok Build CLI** | ? M, ? Mr | – | – | – |
| Grok web | – | – | ? Mr | – |
| **Shopify Shell** ([guide](https://github.com/dhnt/examples/blob/main/shopify-shell/README.md)) | – | ? Mr (macOS) | ? Mr | – |
| **OpenCode** | ? M (L2 route recorded) | ? M | ? M | ✗ (not built) |
| **Z.ai / GLM**: ZCode | ? M (generic MCP setup) | ? M | ? M | – |
| Z.ai: AutoGLM | – | – | – | ✗ (no MCP route known) |

## Evidence

| Product and surface | Status | Evidence |
|---|---|---|
| Claude Code, terminal | ✓ M, ✓ C | Live daily: this conductor runs in Claude Code with bashy's MCP server and bashy as its shell (2026-12-09) |
| Claude chat, web | ✓ Mr | Live check 2026-12-01 (vendor ranking): custom connector connects and is called; in-chat cards not yet shown live |
| Claude Duet, web | ✓ Mr | Owner's live test 2026-12-08: today answered from Duet through the Claude account connector. The person had to say "use the dhnt connector" once |
| Claude Duet, mobile | ✓ Mr | Owner's live test on the phone, 2026-12-09: works through the same account connector |
| Claude desktop, mobile | ? | Documented (2026-12-04 and 2026-12-08); the connector is shared by the account, not yet tested on these surfaces |
| ChatGPT, web | ✓ Mr | Live check 2026-12-01: the connected plugin is seen and called; in-chat cards not yet shown live |
| dots, web | ✓ Mr | Owner's live test 2026-12-08: dots answered through `run` after hub v0.18.100 generated the missing idempotency key |
| dots, mobile | ✓ Mr | Owner's live test on the phone, 2026-12-09: works through the same account connector |
| ChatGPT desktop and mobile, dots desktop | ? | Inherit the account's connector (documented 2026-12-04 to 2026-12-08); dots on the phone now verified, which makes ChatGPT mobile likely |
| Codex CLI, terminal | ✓ C; ? M | The fleet's codex workers run bashy commands in every sprint (✓ C). `bashy install-agent codex --mcp` is the recorded zero-touch MCP route (L2, docs 2026-12-01) |
| Codex Cloud (web, mobile) | ✗ | Designed only: the hub connector inside a cloud session is not built or checked |
| Antigravity CLI (agy), terminal | ✓ M | Local stdio and loopback HTTP verified with agy 1.5.25 on macOS, 2026-12-06 (story 9a47658f9127); remote sign-in unverified |
| Gemini and Spark, web and mobile | ? Mr | Google documents custom Connected Apps (re-checked 2026-12-03); the live check is owed after this release |
| Muse (terminal agent) | ✓ M, ✓ C; ? Mr | Local stdio and loopback HTTP verified 2026-12-06 (story 676c08bd0974); the muse workers run bashy commands; remote sign-in passes against the fake gateway only |
| Meta AI | ✗ | No custom connector by URL on any plan; Meta AI Connectors early access applied for (live 2026-12-01) |
| GitHub Copilot CLI | ? M, ? Mr | [GitHub MCP setup](https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-mcp-servers). Copilot 1.0.125 wrote a test HTTP endpoint in an isolated home on 2026-12-14. Use `bashy connect --gateway copilot --cli` for hosted access. Sign-in and calls pending. |
| Grok Build CLI | ? M, ? Mr | [Grok Build MCP setup](https://docs.grok.com/build/features/mcp-servers). Grok 2.0.21 wrote a test HTTP endpoint in an isolated home on 2026-12-14. Use `bashy connect --gateway grok --cli` for hosted access. Sign-in and calls pending. |
| Grok web | ? Mr | [Custom connectors](https://docs.grok.com/grok/connectors) require a public endpoint. `bashy connect --gateway grok --guide` provides the steps. Documentation checked 2026-12-14. |
| OpenCode | ? M | `bashy install-agent opencode --mcp` recorded (L2, docs 2026-12-01); not yet run live |
| ZCode | ? M | Takes standard MCP server configuration; no bashy recipe or live test yet |

## Next checks

In order of value for the first public release:

1. **Gemini web and mobile**: the live connector check owed after this release train.
2. **Claude and ChatGPT desktop and mobile**: one live today call each; the connector is already on the account.
3. **Codex CLI and OpenCode over MCP**: run `bashy install-agent codex --mcp` and `bashy install-agent opencode --mcp` on a clean test host (Sprint 819 story A covers this for six tools).
4. **ZCode**: add a recipe, then a live local check.
5. **Meta AI**: re-check the connector waitlist.

## How to update this page

The source of truth is bashy's per-vendor recipes,
`internal/agentos/connect_recipes.yaml`. Each surface there records its route
(`door`), its level on the ladder (L0 catalog, L1 connects, L2 zero-touch,
L3 in-chat UI, L4 collaboration, L5 listed, from
`docs/vendor-ranking-2026-12.md`), and whether its evidence is `docs DATE` or
`live DATE`. When a check runs, update the recipe first, then the mark here,
with the date and how it was tested.
