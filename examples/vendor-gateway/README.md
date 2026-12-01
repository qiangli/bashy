# vendor-gateway: bashy shapeware for any agent UI

One portable package that lets a user of any vendor agent UI find and connect
bashy shapeware through the gateway MCP endpoint.

| Path | What it is |
|---|---|
| `plugin/skills/bashy-shapeware/SKILL.md` | the Agent Skills skill: what shaping is, the typed `shape_*` tools, wish, preview, approve, undo |
| `plugin/.claude-plugin/plugin.json` | the plugin manifest: the skill plus the gateway MCP server at `<gateway origin>/mcp` |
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

## Validation

- Skill: `agentskills validate plugin/skills/bashy-shapeware` (the Agent
  Skills reference validator).
- Manifest: the schema named in its `$schema`.
- `GOWORK=off go test ./...` restates both rule sets offline and runs the
  script against a loopback fake gateway.

Listing the connector in a vendor directory is outward-facing and needs the
owner's approval for each directory. Nothing here submits anything.
