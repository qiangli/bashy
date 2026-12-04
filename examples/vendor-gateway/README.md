# vendor-gateway: bashy shapeware for any agent UI

One portable package that lets a user of any vendor agent UI find and connect
bashy shapeware through the gateway MCP endpoint.

| Path | What it is |
|---|---|
| `plugin/skills/bashy-shapeware/SKILL.md` | the Agent Skills skill: what shaping is, the typed `shape_*` tools, wish, preview, approve, undo |
| `plugin/skills/bashy-apps/SKILL.md` | the first-contact guide for the person's own apps: ask which apps they use, then `next_steps`, `apps_host_list`, `apps_discover`, `apps_add`/`apps_build`, `list_tools`/`run_tool`. The general gateway endpoint, not the shaping-only profile; those tools arrive with a later hosted release |
| `plugin/plugin.json` and `plugin/mcp.json` | the Agent Plugins 1.0 manifest and Streamable HTTP configuration |
| `plugin/.mcp.json` | the Claude Code plugin MCP file (same server, reserved example endpoint) |
| `plugin/gemini-extension.json` | the Gemini CLI extension (same server via `httpUrl`) |
| `plugin/.claude-plugin/plugin.json` | the Claude Code manifest with a user-configured gateway origin |
| `connect.bsh` | the Bash# skill-script: per-vendor connect checklist, gateway round-trip probe, discovery index entry |

```sh
bashy --bashsharp connect.bsh checklist [claude|chatgpt|gemini|any|all] [--origin ORIGIN]
BASHY_GATEWAY_TOKEN=... bashy --bashsharp connect.bsh probe ORIGIN
bashy --bashsharp connect.bsh index
```

`probe` checks discovery (protected-resource metadata), the 401 challenge and
`tools/list` with a token. It exits 0 when all three pass, 1 when a step
fails, and 3 when no token was given and only the first two could run.

`index` prints the skill's entry for a site's
`/.well-known/agent-skills/index.json` (discovery schema 0.2.0), with the
digest of the shipped `SKILL.md`. Serve the file at the `url` it names.

For `apps_discover` and `apps_build`, the on-machine JSON response includes a
local duration estimate (median and 90th percentile, or `no_history_yet`). The
gateway passes those numbers through without profile or query text. A hosted
live route should derive its time limit from the estimate's 90th percentile
with a bounded grace period, using a conservative first-run limit when no
history exists; a fixed 25-second limit is insufficient for app builds.

## Connect from an agent or browser

Give an agent the gateway origin and let it read the site's agent block or
MCP server card. To connect locally, run `bashy connect --gateway CLIENT`
for browser assistance or a copy sheet. Add `--cli` to configure a
supported local CLI after confirming once. The client handles OAuth and
the person reviews and approves any permission prompts.

## Install the portable plugin

Use the manifest and MCP configuration linked from the gateway's indexed
skill. Place those files at the plugin root as `plugin.json` and `mcp.json`
and save the skill as `skills/bashy-shapeware/SKILL.md` in the same directory.
When installing from source, copy `plugin/` and set the copied `mcp.json`
server URL to the literal HTTPS gateway endpoint ending in `/mcp`.
The checked-in origin uses the reserved `.example` domain.

## Validation

- Skill: `agentskills validate plugin/skills/bashy-shapeware` (the Agent
  Skills reference validator).
- Plugin manifest and MCP configuration: the Agent Plugins 1.0 schemas
  named by each file’s `$schema`. The Claude manifest names its own schema.
- `GOWORK=off go test ./...` restates both rule sets offline and runs the
  script against a loopback fake gateway.

Listing the connector in a vendor directory is outward-facing and needs the
owner's approval for each directory. Nothing here submits anything.
