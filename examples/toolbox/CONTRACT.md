# Toolbox CLI Contract (`CONTRACT.md`)

Behavioural specification for `toolbox` (`schema_version`: `"bashy-toolbox-v1"`). Spec v0.2 (2026-11-29), written from Sprint 756 (stories F1, F2, F3, A1 and the owner rulings on the card). Owner review done 2026-11-29: all open questions settled (SKILL.md, Decisions). Every feature is `tbd`.

## How assertions are judged

- Placeholders `{NAME}`, `{ADDR}`, `{COMMIT}` and `{TIME}` bind on first match and apply consistently across later steps.
- `--json` outputs are compared structurally. `"..."` marks an open value: `"key": "..."` means any value, and `"...": "..."` in an object means that object may carry **extra keys**. An object without `"...": "..."` is **closed**: exactly the keys shown.
- Plain text is checked only where a console block gives it. Otherwise only the exit code is required.
- Assertions run in order with one `HOME`, so a tool added in one step is seen by the next. The fixture MCP server is bashy's own (`bashy mcp serve --tools echo`), so the suite needs no network.

## Output rules

- **Envelope.** Every `--json` output is one JSON object on one line, and it always includes `"schema_version": "bashy-toolbox-v1"` (T-01 to T-12).
- **Open outputs.** Every `toolbox` output is open: an implementation may add keys.
- **Errors** go to stderr as `error: <message>` with exit 1 (T-05, T-09, T-11).

## Kinds and routes

- **Follow today's conventions; invent no format.** Every route below is an existing convention, read as its owners define it. Where a case is not covered here, an implementation follows the convention current at build time and records the choice, rather than inventing a manifest or a field.
- **Kinds.** An added tool has exactly one `kind`: `shapeware` (a shapeware app: a `SKILL.md` with `metadata.type: shapeware`), `mcp` (an MCP server), `skill` (an Agent Skill), `binary` (a release executable) or `package` (a Node or Python package run through bashy's pinned `npx` or `uv`, or a Go module).
- **Address forms.** `toolbox add NAME -- CMD ARGS...` attaches a local MCP server command (T-01). `toolbox add ADDRESS` takes a git repository address, an `https` URL or a local folder (T-06, T-07, T-15).
- **Telling an address apart.** A local path is a folder. An address on a git host (`github.com/OWNER/REPO`, or any URL ending in `.git`) is a repository. An `https` URL ending in `SKILL.md` is a skill. Any other `https` URL is tried as a hosted MCP endpoint (streamable HTTP, then the older SSE transport, as MCP clients do today) and is refused if it does not answer the MCP `initialize` request.
- **Detection order** for a repository or folder, first match wins:
  1. a shapeware app: a root `SKILL.md` whose frontmatter has `metadata.type: shapeware` (kind `shapeware`; shapeware is favoured over every other route) (T-15);
  2. an Agent Skill: a root `SKILL.md` (kind `skill`) (T-06);
  3. a Claude plugin manifest `.claude-plugin/plugin.json` (its skills and MCP servers) or an `.mcp.json` naming `mcpServers` (kind `mcp`; hooks are ignored) (T-07);
  4. an MCP registry manifest `server.json`: its `remotes` (a hosted endpoint) before its `packages` (kind `mcp`);
  5. release executables on the repository's latest release (kind `binary`);
  6. a package: `package.json` with `bin` (run with `npx`), `pyproject.toml` with `[project.scripts]` (run with `uvx`), or a `go.mod` with a main package (`go install`) (kind `package`).
  When one repository offers several routes within the MCP kind, a hosted endpoint wins, then a release binary, then a package.
- **A shapeware app** is added by recording it; its own `dag.md` lifecycle (`build`, `install`) runs only after `toolbox grant`, which is the person's consent to run it on this machine.
- **No manifest** is refused with a pointer to `bashy shape` (T-09).
- **Pinning.** A tool added from a git address records the commit it fetched as `commit` (A1 on fresh hosts; a local folder has none).
- **Every added tool is an ordinary bashy registered command** named `NAME`. There is no second registry. `bashy NAME TOOL [JSON]` is the same call as `toolbox call NAME TOOL [JSON]` (T-12), and `bashy mcp serve` serves `NAME` to every connected agent (T-10).
- **Kept running.** A locally run tool (a local MCP server command, a package or a binary MCP server) gets a `bashy service` unit on `add`, which `bashy supervisord` keeps up behind `toolbox serve NAME`. The unit is published as an outpost app that requires login; nobody else reaches it until it is shared with `outpost apps share` (a tool is an app).

## Grant rules

- **No effects are granted by default.** A tool is added with `"granted": false` (T-01).
- **One grant per tool.** A call before the grant is refused with exit 1 (T-05). `toolbox grant NAME` records the person's grant (T-03); after it, calls run (T-04). Through `bashy mcp serve`, the server's `--allow` grants apply on top, as for any bashy command.
- **Secrets.** `add --secret ENV=NAME` binds an environment variable the tool needs to a bashy secret by name; the value is read at call time and never written into a record or printed. `toolbox grant` is refused while a variable the tool's manifest names has no secret bound.
- **Results.** `result` is the MCP tool's structured result when it returns one (T-04), otherwise its text content joined with newlines.

## Find rules

- `toolbox find QUERY` searches GitHub with bashy's managed `gh` and returns `candidates`, each with `address`, `owner`, `licence`, `pushed` (last push), `archived` and `stars`, plus `query`.
- `toolbox find QUERY --add N` raises a `bashy approve` request carrying the candidate's address, commit, licence and detected kind, and adds it with `toolbox add` once the request is approved; without an approval nothing is added.

## Lifecycle rules

- **`--dry-run`** on `add` prints the record it would register with `"registered": false` and changes nothing (T-06, T-07).
- **`toolbox rm NAME`** removes the tool and its registered command; it exits 0 whether or not the tool existed (T-13, T-14).

### T-01
Attach a local MCP server command under a name; nothing is granted yet.
```console
$ toolbox add probe --json -- bashy mcp serve --tools echo
{"granted":false,"kind":"mcp","name":"{NAME}","registered":true,"schema_version":"bashy-toolbox-v1","...":"..."}
```
exit: 0

### T-02
List the added tools.
```console
$ toolbox list --json
{"schema_version":"bashy-toolbox-v1","tools":[{"kind":"mcp","name":"{NAME}","...":"..."}],"...":"..."}
```
exit: 0

### T-05
A call before the grant is refused.
```console
$ toolbox call {NAME} echo '{"args":["hello"]}' --json
```
exit: 1

### T-03
Grant the tool.
```console
$ toolbox grant {NAME} --json
{"granted":true,"name":"{NAME}","schema_version":"bashy-toolbox-v1","...":"..."}
```
exit: 0

### T-04
Call one tool of the attached server; `result` is the tool's structured result.
```console
$ toolbox call {NAME} echo '{"args":["hello"]}' --json
{"name":"{NAME}","result":{"exit_code":0,"stdout":"hello\n","...":"..."},"schema_version":"bashy-toolbox-v1","tool":"echo","...":"..."}
```
exit: 0

### T-12
A shell agent runs the same call as an ordinary bashy command.
```console
$ bashy {NAME} echo '{"args":["hello"]}' --json
{"name":"{NAME}","result":{"exit_code":0,"stdout":"hello\n","...":"..."},"schema_version":"bashy-toolbox-v1","tool":"echo","...":"..."}
```
exit: 0

### T-10
The added tool is served by `bashy mcp serve` with no config change.
```console
$ bashy mcp tools --tools {NAME} --json
{"registered":["{NAME}"],"schema_version":"bashy-mcp-tools-v1","...":"..."}
```
exit: 0

### T-06
Detect a skill in a folder without registering it.
```console
$ toolbox add examples/repos/skill-repo --dry-run --json
{"kind":"skill","registered":false,"schema_version":"bashy-toolbox-v1","...":"..."}
```
exit: 0

### T-07
Detect MCP servers from a plugin's `.mcp.json` without registering them.
```console
$ toolbox add examples/repos/mcp-repo --dry-run --json
{"kind":"mcp","registered":false,"schema_version":"bashy-toolbox-v1","...":"..."}
```
exit: 0

### T-08
A dry run registers nothing.
```console
$ toolbox list --json
{"schema_version":"bashy-toolbox-v1","tools":[{"kind":"mcp","name":"{NAME}","...":"..."}],"...":"..."}
```
exit: 0

### T-15
A shapeware app is detected first, before its plain skill.
```console
$ toolbox add examples/repos/shapeware-repo --dry-run --json
{"kind":"shapeware","registered":false,"schema_version":"bashy-toolbox-v1","...":"..."}
```
exit: 0

### T-09
A folder that offers nothing is refused with a pointer to `bashy shape`.
```console
$ toolbox add examples/repos/empty-repo --json
```
exit: 1

### T-11
A name that bashy already ships is refused.
```console
$ toolbox add echo --json -- bashy mcp serve --tools echo
```
exit: 1

### T-13
Remove the tool.
```console
$ toolbox rm {NAME} --json
{"name":"{NAME}","removed":true,"schema_version":"bashy-toolbox-v1","...":"..."}
```
exit: 0

### T-14
Removing it again still exits 0.
```console
$ toolbox rm {NAME} --json
{"name":"{NAME}","removed":false,"schema_version":"bashy-toolbox-v1","...":"..."}
```
exit: 0
