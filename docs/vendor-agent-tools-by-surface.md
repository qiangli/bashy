# Vendor agent tools by surface

9 December 2026. A stock-take of the agent tools from five vendors, by the
surface they run on: terminal, desktop, browser and mobile. What dhnt and bashy
have actually tested in each is tracked in the companion page,
[vendor-integration-status.md](vendor-integration-status.md). Sources are listed
at the end. Where sources disagree, the table says so.

## The same four surfaces, forty years apart

Personal computing reached people in four waves, each with a new main
interface:

| Decade | Surface | What it brought |
|---|---|---|
| 1980s | Terminal (command line) | Text commands; the shell and Unix tools |
| 1990s | Desktop | Windows, mouse, native apps |
| 2000s | Browser | The web as the place where work happens |
| 2010s | Mobile | Phones, touch, apps, always online |

Agent tools went through the same four surfaces again, in under two years:

| When | Surface | Examples |
|---|---|---|
| 2025 | Terminal | Claude Code, Codex CLI (April 2025), Gemini CLI, OpenCode |
| Late 2025 to 2026 | Desktop | Codex app (February 2026), Claude Cowork (January 2026), Antigravity desktop, ZCode (July 2026), Muse for Mac (September 2026) |
| Late 2025 to 2026 | Browser | Claude in Chrome, ChatGPT Atlas (October 2025, now folded into the ChatGPT desktop app), Muse Chrome extension, Gemini Spark in Chrome (announced) |
| Autumn 2026 | Mobile | Muse (September), dots (October), Claude Duet (October), OpenCode mobile (beta) |

The 2026 step is the **proactive agent**: Duet, dots, Spark and Muse keep
working in the vendor's cloud while your laptop is closed, and ask you before
they send, pay, sign or delete. They are reached mainly from the phone.

## By vendor

| Vendor / product | Terminal / CLI | Desktop | Browser | Mobile |
|---|---|---|---|---|
| **Anthropic** | Claude Code | Claude desktop app (chat, Cowork, Claude Code inside it); Cowork has its own built-in browser | claude.ai; Claude in Chrome extension (its side panel is a Cowork session; Chrome only) | Claude app (iOS, Android); phone can hand a task to Cowork on the desktop or to Claude Code (Remote Control) |
| Anthropic: Claude Duet (proactive agent, research preview since 21 October 2026) | none | no installer; used in a browser on a computer | claude.ai; works in its own cloud browser | Duet apps (iOS, Android); waitlist |
| **OpenAI** | Codex CLI (open source, April 2025; voice commands since DevDay 2026) | ChatGPT desktop app, which absorbed the Codex app and Atlas in 2026; Codex is a mode in it | chatgpt.com; Atlas browser (October 2025) being retired into the desktop app (sources differ on the exact date) | ChatGPT app |
| OpenAI: dots (proactive agents, DevDay autumn 2026) | none | through ChatGPT | through ChatGPT | yes (creating dots from the phone since October 2026) |
| **Google** | Gemini CLI, moving to an Antigravity CLI (one secondary source) | Antigravity desktop app (many agents in parallel); Gemini desktop app (Spark arriving there) | Gemini on the web; Spark in Chrome as an agentic browser (announced, not confirmed shipped) | Gemini app |
| Google: Gemini Spark (24/7 agent, I/O May 2026) | none | Gemini desktop app (announced) | Chrome (announced) | Gemini app; US Ultra subscribers first |
| **Meta: Muse** (agent, 8 September 2026, US only; bashy also connects a Muse terminal coding agent) | Muse CLI (per bashy's recipes) | Mac app (17 September 2026); no native Windows app (use the web) | muse.ai; Chrome side-panel extension | iOS, Android, WhatsApp |
| **OpenCode** (open source, Anomaly, the SST team) | OpenCode TUI | OpenCode desktop (macOS, Windows, Linux) | OpenCode web | OpenCode mobile: iPhone beta (TestFlight), Android coming |
| **Z.ai / GLM** (formerly Zhipu) | ZCode agent CLI and TUI | ZCode desktop (Electron, July 2026; open source since September 2026) | ZCode web client | AutoGLM (operates phones and the web; no 2026 release details found) |

GLM models also run inside OpenCode, Claude Code and other agents through
Z.ai's OpenAI-compatible API.

## How each one works with third-party tools

What a person or agent can plug into each product, by surface.

| Mark | Meaning |
|---|---|
| **M** | MCP, both a local server and a remote connector |
| **Mr** | MCP, remote connector only (added by URL) |
| **C** | runs shell commands, so any command-line tool works |
| **X** | another route: plugins, extensions, skills, apps, or operating apps and pages on screen |
| **–** | no product on this surface |
| **\*** | documented by the vendor, not yet verified by bashy's connect checks |

| Vendor / product | Terminal / CLI | Desktop | Browser | Mobile |
|---|---|---|---|---|
| **Anthropic**: Claude Code, Claude apps, Cowork, Claude in Chrome | M C X | M C X | Mr X | Mr |
| Anthropic: Claude Duet | – | – | Mr X | Mr |
| **OpenAI**: Codex CLI, ChatGPT apps (Chat, Work, Codex) | M C X | M C X | Mr X | Mr X |
| OpenAI: dots | – | Mr | Mr | Mr |
| **Google**: Antigravity CLI (agy, was Gemini CLI), Antigravity, Gemini | M C X | M C X (Antigravity); Mr\* (Gemini app) | Mr X | Mr X |
| Google: Gemini Spark | – | Mr\* (announced) | Mr | Mr |
| **Meta**: Muse | M C | X | X | X |
| Meta: Meta AI | – | – (MCP waitlisted) | – (MCP waitlisted) | – (MCP waitlisted) |
| **OpenCode** | M C X | M C X | M C X | M C (steers sessions on the shared service)\* |
| **Z.ai / GLM**: ZCode, AutoGLM | M C\* | M C\* | M C\* | X\* (AutoGLM operates the phone) |

Reading the table:

- The terminal and the desktop carry the full set (M C X): the agent runs on
  your machine, so it can start local MCP servers and run any command.
- The browser and the phone mostly take **remote MCP connectors** (Mr): the
  agent runs in the vendor's cloud and can reach only servers on the public
  internet. That is why dhnt offers both a local server (`bashy mcp serve`)
  and a hosted one (`https://ai.dhnt.io/mcp`).
- The 2026 proactive agents (Duet, dots, Spark) inherit their account's remote
  connectors and add nothing local.
- Meta's consumer agent works through its own apps and screen operation (X),
  with no MCP connector yet; Meta's terminal agent, Muse, does take MCP.
- Sources for the marks: bashy's per-vendor recipes
  (`internal/agentos/connect_recipes.yaml`, each with its own verification
  date and sources) and the vendor sources listed below.

## How dhnt meets each one

The vendor assistant is the person's dhnt screen. This summary comes from the
kb page `use-dhnt-from-your-vendor-assistant` and
`docs/today-supported-surfaces.md`.

| Assistant | Connect | today |
|---|---|---|
| ChatGPT (web, desktop, mobile) and dots | connector, added once by the person | inline view |
| Claude (web, desktop, mobile) and Duet | connector, added once by the person | inline view |
| Claude Code, Codex CLI, OpenCode, ZCode and other terminal agents | the agent adds the MCP server or `bashy install-agent` (one yes) | text |
| Gemini, Gemini Spark | connector | text |
| Antigravity | local bashy server | text |
| Meta Muse | not yet: MCP connector access is on a waitlist | none |

The pattern holds across vendors: terminal agents connect themselves, and the
chat, desktop and mobile apps need the person to add a connector once.

## Caveats

Most dates come from news and review sites, not vendor announcements, and
several disagree (Atlas's end date, Duet's regions, ZCode's launch day,
Gemini CLI's future). Check the vendor's own pages before quoting a date
publicly. Store listings and submission routes for each product are tracked
separately (Sprint 819, story B).

## Sources

- Anthropic: [Claude Duet (TechCrunch)](https://techcrunch.com/2026/10/22/claude-duet-app-is-anthropics-bet-on-agents/), [Duet (MacRumors)](https://www.macrumors.com/2026/10/21/anthropic-claude-duet/), [Duet platforms](https://munderdiffl.in/blog/claude-duet-app/), [Chrome side panel is Cowork](https://claude.com/blog/cowork-chrome-side-panel), [Cowork research preview](https://claude.com/blog/cowork-research-preview), [Cowork built-in browser](https://claude.com/blog/cowork-built-in-browser), [Claude download](https://claude.com/download)
- OpenAI: [Codex (Wikipedia)](https://en.wikipedia.org/wiki/OpenAI_Codex_(AI_agent)), [Introducing the Codex app](https://openai.com/index/introducing-the-codex-app/), [ChatGPT Atlas (Wikipedia)](https://en.wikipedia.org/wiki/ChatGPT_Atlas), [Desktop superapp](https://hypebeast.com/2026/3/openai-merges-chatgpt-codex-and-atlas-into-desktop-superapp), [Codex folded into ChatGPT](https://thenewstack.io/openai-codex-work-atlas/), [DevDay: dots](https://ai.dosa.dev/blog/today-in-ai-2026-09-30)
- Google: [Gemini app, proactive help](https://blog.google/innovation-and-ai/products/gemini-app/next-evolution-gemini-app/), [Google Antigravity (Wikipedia)](https://en.wikipedia.org/wiki/Google_Antigravity), [I/O 2026 (DataCamp)](https://www.datacamp.com/blog/google-i-o-2026), [I/O 2026 and Gemini CLI](https://ai-solutions.wiki/news/google-io-2026/)
- Meta: [Muse guide](https://codersera.com/blog/meta-muse-ai-agent-app-guide-2026/), [Muse Chrome extension](https://pasqualepillitteri.it/en/news/33147/meta-muse-ai-agent-chrome-extension-side-panel), [Muse on Mac](https://ai-tldr.dev/releases/meta-muse-mac/), [Muse on Windows](https://museai.im/en-US/blog/meta-muse-windows-pc)
- OpenCode and Z.ai: [OpenCode 2 shared service](https://thenewstack.io/opencode-2-shared-service/), [opencode.ai](https://opencode.ai/index.md), [ZCode launch (VentureBeat)](https://venturebeat.com/technology/z-ai-launches-zcode-to-challenge-cursor-claude-code-and-github-copilot-in-ai-coding), [AutoGLM and ZCode](https://www.ventureatlas.org/product/zhipu-ai-autoglm-zcode-agents-and-coding), [ZCode vs Claude Code](https://mcp.directory/blog/zcode-vs-claude-code-2026)
