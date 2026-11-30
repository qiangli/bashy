---
name: toolbox
description: Extend bashy once so every agent can use it - find a tool, skill or MCP server on GitHub, add it by address or command, grant it, and call it; added tools are ordinary bashy commands served by bashy mcp serve. Use when an agent needs a capability bashy does not have yet.
compatibility: Runs with bashy (pure-Go Bash 5.3 + Bash#); without bashy the steps are guidance only.
metadata:
  type: shapeware
  shapeware: "0.1"
  version: "0.1.0"
  min-band: "unmeasured"
  requires: "has=bashy"
---
# toolbox

Type: shapeware (v0.1). Status: spec only, every feature `tbd`; no build yet.

## Behaviour (what the app does)
The behaviour spec is [CONTRACT.md](CONTRACT.md): rules plus numbered
assertions. [features.yaml](features.yaml) holds the features and their
acceptance lines, and [examples/repos/](examples/repos/) holds one fixture
folder per detection case. Any implementation that passes them is a
`toolbox`. In short:
- An agent that can run bashy never adds a tool, skill or MCP server itself.
  One agent extends bashy with `toolbox`; every agent on the host, and every
  member the tool is shared with, can use it.
- `toolbox find QUERY` searches GitHub and lists candidates; the chosen one
  is added only after the person approves.
- `toolbox add ADDRESS` detects what a repository, URL or folder offers and
  registers it; `toolbox add NAME -- CMD ARGS...` attaches a local MCP
  server. Nothing is granted until `toolbox grant NAME`.
- `toolbox list`, `toolbox call NAME TOOL [JSON]`, `toolbox rm NAME`.
- Every added tool is an ordinary bashy registered command: `bashy NAME`
  from a shell, and served by `bashy mcp serve` to connected agents.
- A tool is an app (bashy `docs/commands-utils-tools.md`): a locally run
  tool is kept up by a `bashy service` unit and shared through the existing
  outpost app share list.

## Delivery rules (Sprint 756 directive #1)
- An example command under `bashy/examples/toolbox`, registered with
  `bashy commands add`; a Go fence with its own `go.mod` where Go is needed.
- Every tool it reaches stays external: executed or connected, never linked
  into bashy. No change to core Go; stop and ask the owner first.
- No per-vendor code, no hand-written records, no name list.

## Venue
The contract runs offline with a fresh home on the dev box or a test host:
`bashy conform run CONTRACT.md --dir . --fresh-home --path ./bin`, with the
launcher on that path as `toolbox`. The fixture MCP server is bashy's own
`bashy mcp serve --tools echo`. Network features (`find`, git addresses,
release binaries, packages) and sharing are proven by story A1 on fresh
hosts: Windows native first, then macOS, then Linux, and in the sandbox with
fake accounts for sharing.

## Decisions
- No top-50 list or alias file: a popular name resolves through `find`
  (owner, 2026-11-29; supersedes F5 and the top-50 acceptance).
- A tool is an app; one share list (owner, 2026-11-29).
- Keep-alive comes from `bashy supervisord`, not toolbox code (F4 cut).
- Hosted MCP endpoints are attached by each person with their own token,
  never re-shared with the owner's token.

## Open questions (the owner settles these before anyone builds)
1. **Names.** The spec author chose the verbs `find add list grant call rm
   serve`, the kinds `mcp skill binary package`, and the keys `granted`,
   `registered`, `removed`, `result`, `candidates`. Keep or rename?
2. **Grant model.** One grant per tool (`toolbox grant NAME`), or per
   declared effect? How does it relate to `bashy mcp serve --allow`?
3. **Local folders.** `add` accepts a local folder (used by the contract
   fixtures). Keep it as a user-facing address form?
4. **Service unit on add.** Is the `bashy service` unit written and enabled
   on every `add` of a locally run tool, or only when the tool is shared?
5. **Tokens.** How a tool's token is supplied: a bashy secret name passed at
   `add` (`--secret ENV=NAME`), or detected from the manifest's environment
   variables and asked for at `grant`?
6. **find and approve.** Does `find` add the pick itself after `bashy
   approve`, or print the address for `toolbox add`? What does the approval
   request carry?
7. **URL detection.** How an `https` address is told apart: a git host
   repository, a hosted MCP endpoint, or a `SKILL.md` URL.
8. **Result shape.** `result` is the MCP structured result when present;
   for a text-only result, is it the joined text?

## Known issues
None (no build yet).
