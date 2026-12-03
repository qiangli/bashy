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

Type: shapeware (v0.1). Status: spec v0.8, owner-reviewed 2026-11-29 (sign-in
addendum from Sprint 781 story B3, 2026-12-03); every feature `tbd`; no build
yet.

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
- `toolbox add ADDRESS` detects what a repository, URL or folder offers
  (a shapeware app first, then today's conventions) and registers it; `toolbox add NAME -- CMD ARGS...` attaches a local MCP
  server. Nothing is granted until `toolbox grant NAME`.
- `toolbox signin NAME` is the one generic browser sign-in for a hosted MCP
  endpoint: standards-only discovery, a loopback redirect in the person's own
  browser with state and PKCE, tokens kept in `bashy secret` and refreshed on
  use, revoked on `rm`. Nothing is registered, opened or stored before
  `bashy approve` allows that issuer and scope set, and a token never reaches
  a record, an output, a log or a model's context (CONTRACT.md,
  **Sign-in rules**).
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

## Owner review (gate 1, 2026-11-29)
All eight open questions are settled; the rules are in CONTRACT.md.
1. Names kept: verbs `find add list grant call rm serve`; kinds `shapeware
   mcp skill binary package`; keys `granted registered removed result
   candidates`.
2. One grant per tool, applied alongside `bashy mcp serve --allow`.
3. Local folders are a user-facing address form.
4. A locally run tool gets its `bashy service` unit on every `add`.
5. Tokens: `add --secret ENV=NAME` names a bashy secret; grant is refused
   while a manifest's variable has none.
6. `find --add N` adds the pick itself after `bashy approve`; the request
   carries address, commit, licence and kind.
7. Address rules: local path = folder; git host = repository; `…SKILL.md` =
   skill; other `https` = hosted MCP endpoint, refused if it does not
   answer. Shapeware is favoured when detected; everything else follows
   today's conventions (Agent Skills, Claude plugins and `.mcp.json`, the
   MCP registry `server.json`, GitHub releases, `npx`, `uvx`, `go install`)
   and invents no format.
8. `result` is the structured result, else the text joined.
10. Grant goes through a typed `bashy approve request --kind approval`
   (owner, 2026-11-29): `toolbox grant`
   raises the request and grants only once it is allowed; a tool bound to a
   secret is tagged `credentials` and stays with the person.
   Grant and `find --add` require Bashy built from commit `851b4c4f` or later.
11. Chain of command for that request (owner, 2026-11-29): agent, sprint
   manager, steward, personal assistant, person. The personal assistant is
   deferred; until one is assigned, a request the steward's delegation does
   not cover goes to the person directly. No chain code in toolbox: it raises
   the request and `bashy approve` routes it.
9. Addresses are standard URIs; `file:` is supported and optional: a bare
   path (`./`, `../`, absolute or relative) resolves to a `file:` URI
   (owner, 2026-11-29).
