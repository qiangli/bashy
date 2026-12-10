# Agent-ready sites

Deep companion to `skills/bashy/SKILL.md`, moved there so the main page stays short. Read it when a task involves a page that follows the agent-ready convention.

## Agent-ready sites (any page that follows the convention)

Treat any page with a visible `## For agents {#agents}` block as a repo root:
read that block first (Markdown twin first; DOM-first
`<p id="agent-note" role="note">` in HTML), then `/agents.txt`,
`/llms.txt`, `/AGENTS.md` as it directs. Channels: `/agents.txt`
(`key: value` + prose), `Bashy-Shaped` header, `Link` relations
(`alternate`, `describedby`, `edit`, `via`, `service-doc`, `service-desc`,
`canonical`, `author`, `help`), `<script type="text/bashsharp">` +
`<div hidden>`/`<noscript>` twins (must equal the visible block; shown,
never run by default), `/skill.md`,
`/.well-known/agent-skills/index.json` (0.2.0),
`/.well-known/mcp/server-card.json`, `/.well-known/oauth-protected-resource`.
Markdown-first serving breaks `Accept` ties by listing order and serves
listed `agent_user_agents`. Verbs: `bashy site
explore|attach|cite|shape|recipe <url>`, `bashy skills add <url>`,
`bashy fetch <url>`. Prefer the same-origin `<origin>/mcp` MCP endpoint
(Streamable HTTP `POST` + SSE `GET`) for `list_pages`, `read_page` and
`cite`. Members can send a `shape_wish`. With shape scope, pull the owner's
source and revision with `shape_pull`, then send `base_revision` and a
unified diff in `patch` to `shape_push`. The host verifies the candidate.
Scoped members can also use `shape_verify` and `shape_preview`. Owners
control `shape_approve` and `shape_undo` and serve the endpoint via
`bashy mcp serve --transport http --tools site --site-app <app>` (or
`--site-dir <dir>`; add `--outpost` behind outpost's `<app>/mcp` proxy).
Identity: `bashy site key [--json]` (Ed25519 JWK + RFC 7638 `keyid`),
`--sign` (`BASHY_SIGN_REQUESTS=1`) / `--signature-agent <https-url>`
(`BASHY_SIGNATURE_AGENT`) on `bashy fetch`/`bashy site` under
`bashy-fetch/<version>` / `bashy-site/<version>`; `site.json`
`trusted_bot_keys`/`trusted_key_directories`/`trusted_origins` yield
`Bashy-Verified-Agent` and never gate content. Vice versa: pages you
publish should carry the same block so other agents treat them this way.
