# Toolbox CLI Contract (`CONTRACT.md`)

Behavioural specification for `toolbox` (`schema_version`: `"bashy-toolbox-v1"`). Spec v0.8 (2026-12-03): v0.7 (2026-11-30) written from Sprint 756 (stories F1, F2, F3, A1 and the owner rulings on the card), plus the Sprint 781 story B3 addendum below (**Sign-in rules**, T-21). Owner review done 2026-11-29: all open questions settled (SKILL.md, Decisions). Every feature is `tbd`.

## How assertions are judged

- Placeholders `{ID}` (here the tool's name), `{PORT}`, `{TIME}` and `{KEY}` bind on first match and apply consistently across later steps; they are the judge's whole placeholder set.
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
- **Address forms.** `toolbox add NAME -- CMD ARGS...` attaches a local MCP server command (T-01). `toolbox add ADDRESS` takes a standard URI (RFC 3986) or a local path (T-06, T-07, T-15, T-16, T-17).
- **Verbs.** `find add list signin grant call rm serve` (`signin` added by Sprint 781 story B3; see **Sign-in rules**).
- **Addresses are URIs; `file:` is optional for local paths.** A local path with no scheme (`./x`, `../x`, `/abs/x`, or a bare relative path such as `examples/repos/x`) resolves against the current directory to a `file:` URI (RFC 8089, `file:///abs/x`), and `add` reports that URI as `address`. `file:///abs/x` and `file:/abs/x` are the same address. A `file:` address names a folder (T-16, T-17).
- **Telling an address apart by scheme**, following today's conventions:
  - `file:` (or a bare path): a local folder.
  - `https:` or `http:` on a git host (`github.com/OWNER/REPO` and similar), and `ssh:`, `git:`, `git+https:` or `git+ssh:` URIs, or any URL ending in `.git`: a git repository. The scp-like form `git@HOST:OWNER/REPO` is accepted as git's own convention.
  - `https:` or `http:` ending in `SKILL.md`: an Agent Skill.
  - any other `https:` or `http:` URL: tried as a hosted MCP endpoint (streamable HTTP, then the older SSE transport, as MCP clients do today); refused if it does not answer the MCP `initialize` request. Plain `http:` is accepted only for a loopback host.
  - any other scheme is refused.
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
- **Choosing the name.** `toolbox add ADDRESS --name N` registers the tool as `N` instead of the detected name; a detected or chosen name that bashy already resolves is refused (T-11), so `--name` is how a person adds a tool whose own name collides (T-20).
- **Pinning.** A tool added from a git address records the commit it fetched as `commit` (A1 on fresh hosts; a local folder has none).
- **Every added tool is an ordinary bashy registered command** named `NAME`. There is no second registry. `bashy NAME TOOL [JSON]` is the same call as `toolbox call NAME TOOL [JSON]` (T-12), and `bashy mcp serve` serves `NAME` to every connected agent (T-10).
- **Works as shipped.** On a fresh install, where bashy's defaults registered `toolbox` itself, `toolbox add ADDRESS` finds its own launcher and registers the tool (`TestAppsThroughRegisteredCommand` in `examples/defaults`).
- **Kept running.** A locally run tool (a local MCP server command, a package or a binary MCP server) gets a `bashy service` unit on `add`, which `bashy supervisord` keeps up behind `toolbox serve NAME`. The unit is published as an outpost app that requires login; nobody else reaches it until it is shared with `outpost apps share` (a tool is an app).

## Grant rules

- **No effects are granted by default.** A tool is added with `"granted": false` (T-01).
- **One grant per tool, decided through `bashy approve`** (owner, 2026-11-29). `toolbox grant NAME` never grants by itself: the first call raises a `bashy approve` request for the exact argv `toolbox grant NAME`, carrying the tool's address, commit, licence, kind and declared effects, and exits 6 (input required) with the request's id as `approval` (T-03). The request is decided by whoever `bashy approve` routes it to: the person, or a delegate within its scope. An agent never decides its own request, and a request for a tool bound to a secret carries the `credentials` risk tag, which keeps it with the person. Once the request is allowed, `toolbox grant NAME` records the grant (T-18, T-19); once it is denied, `toolbox grant NAME` exits 1. A call before the grant is refused with exit 1 (T-05); after it, calls run (T-04). Through `bashy mcp serve`, the server's `--allow` grants apply on top, as for any bashy command.
- **Secrets.** `add --secret ENV=NAME` binds an environment variable the tool needs to a bashy secret by name; the value is read at call time and never written into a record or printed. A call whose bound secret cannot be read (no secret store, or no such secret) exits 1 and never starts the tool without it (conductor decision under owner delegation, 2026-11-29). `toolbox grant` is refused while a variable the tool's manifest names has no secret bound.
- **Results.** `result` is the MCP tool's structured result when it returns one (T-04), otherwise its text content joined with newlines.

## Sign-in rules

Sprint 781 story B3 addendum. `--secret ENV=NAME` covers a server that issues
a long-lived token; most app MCP servers ask for a browser sign-in instead.
`toolbox signin NAME` is that flow, and there is exactly one of it: standards
only, with nothing in it that knows a vendor or an app.

- **One generic flow.** RFC 9728 protected-resource metadata and RFC 8414 (or
  OpenID Connect Discovery) locate the authorization server; RFC 7591 dynamic
  registration mints a client when the person passes no `--client-id`; RFC
  8252 native-app rules put the redirect on `127.0.0.1` with an
  operating-system-chosen port; RFC 7636 PKCE with `S256` and a fresh `state`
  are on every flow; RFC 8707 sends the endpoint as the `resource`; RFC 7009
  revokes the grant on `rm`.
- **Attaching comes first.** A hosted endpoint that answers `initialize` with
  a `401` and a Bearer challenge is attachable: `add` registers it and reports
  `"signin_required": true`. A server that is simply unreachable is still
  refused (T-06 rules unchanged).
- **Nothing happens without `bashy approve`.** `toolbox signin NAME` reads the
  authorization server's metadata, then raises the same typed approval
  `grant` uses — carrying the issuer, the loopback redirect and the scopes,
  tagged `credentials` — and exits 6. No client is registered, no browser
  opens and no token is taken until it is allowed. `--dry-run` previews the
  issuer and the resource's `scopes_supported` and stops there.
- **Narrowest scopes.** The request asks for exactly the scopes `--scope`
  names, repeated once per scope. With no `--scope` it carries none, so the
  authorization server applies its own minimum; what the resource offers is
  reported as `scopes_available` so a person can choose. The record keeps the
  scopes the server granted, so a refresh never asks for more.
- **Loopback only.** The redirect is `http://127.0.0.1:PORT/toolbox-callback`
  and nothing else. A callback whose `state` is not this flow's is answered
  and discarded, and the flow keeps waiting. The page never shows the code.
  Every other address the flow touches is HTTPS, or HTTP on loopback, and
  every authorization server endpoint must sit on the issuer's own origin and
  be named by metadata whose `issuer` matches. A server that does not offer
  `S256` is refused.
- **Tokens only in `bashy secret`.** One secret per attachment,
  `toolbox/NAME/oauth`, holding the access token, the refresh token, the
  expiry and a dynamically registered client's secret. It is written on
  stdin, never as an argument, and read back by name — the value crosses as a
  child's environment and no argv in the chain ever holds it, so an audit hook
  that records resolved arguments has nothing to record. The attachment record
  keeps the resolved endpoints, the client id and that secret's NAME. **A
  token never appears in a record, an output, a log or a model's context.**
  Nothing is stored at a gateway.
- **Refreshed on use.** A call renews the token when it is at or within 30
  seconds of its expiry and stores the new set. With nothing to refresh from,
  the call is refused with the `toolbox signin NAME` to run; it never
  contacts the server without a credential. `toolbox serve` resolves and
  renews the token as it connects, so a bridge left running past the expiry
  is restarted rather than renewed in place.
- **Signing in again** replaces the earlier sign-in and revokes the grant it
  would otherwise leave live, best effort: a server that cannot revoke does
  not block the new sign-in.
- **Revoked on removal.** `toolbox rm NAME` posts the refresh token and then
  the access token to the revocation endpoint, reports `"revoked"`, and
  deletes the secret either way, so a server that cannot revoke still leaves
  nothing behind.
- **The same on all three systems.** The browser is the operating system's
  own (`rundll32` on Windows, `open` on macOS, `xdg-open` otherwise);
  `BROWSER` or `BASHY_TOOLBOX_BROWSER` overrides it, and `--no-browser`
  prints the address instead, for a headless host.

The round trip is proven against a fake authorization server by this module's
own tests (`signin_test.go`: `TestSigninRoundTrip` covers discovery, state and
PKCE, dynamic registration, the exchange, the secret store, the call, the
refresh on expiry, revocation on removal and the no-token-anywhere check).
Absence has its own test (`leak_test.go`:
`TestNoTokenReachesAReadableSurface`): across sign-in, grant, call, refresh and
removal it keeps stdout, stderr, both of bashy's audit logs, everything under
HOME, the approval store, the toolbox record and the registered command's
record, and fails if any issued access or refresh token value appears in one of
them — with the vault as its positive control, so absence everywhere else is a
fact rather than a search that could not find anything.
The assertions here stay offline, so only T-21 is a console assertion.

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
{"granted":false,"kind":"mcp","name":"{ID}","registered":true,"schema_version":"bashy-toolbox-v1","...":"..."}
```
exit: 0

### T-02
List the added tools.
```console
$ toolbox list --json
{"schema_version":"bashy-toolbox-v1","tools":[{"kind":"mcp","name":"{ID}","...":"..."}],"...":"..."}
```
exit: 0

### T-05
A call before the grant is refused.
```console
$ toolbox call {ID} echo '{"args":["hello"]}' --json
```
exit: 1

### T-03
Granting raises an approval request and grants nothing yet.
```console
$ toolbox grant {ID} --json
{"approval":"{KEY}","granted":false,"name":"{ID}","schema_version":"bashy-toolbox-v1","...":"..."}
```
exit: 6

### T-18
The person allows the request (outside any agent identity).
```console
$ env -u BASHY_AGENT bashy approve allow {KEY}
```
exit: 0

### T-19
After the approval, granting records the grant.
```console
$ toolbox grant {ID} --json
{"granted":true,"name":"{ID}","schema_version":"bashy-toolbox-v1","...":"..."}
```
exit: 0

### T-04
Call one tool of the attached server; `result` is the tool's structured result.
```console
$ toolbox call {ID} echo '{"args":["hello"]}' --json
{"name":"{ID}","result":{"exit_code":0,"stdout":"hello\n","...":"..."},"schema_version":"bashy-toolbox-v1","tool":"echo","...":"..."}
```
exit: 0

### T-12
A shell agent runs the same call as an ordinary bashy command.
```console
$ bashy {ID} echo '{"args":["hello"]}' --json
{"name":"{ID}","result":{"exit_code":0,"stdout":"hello\n","...":"..."},"schema_version":"bashy-toolbox-v1","tool":"echo","...":"..."}
```
exit: 0

### T-10
The added tool is served by `bashy mcp serve` with no config change.
```console
$ bashy mcp tools --tools {ID} --json
{"registered":["{ID}"],"schema_version":"bashy-mcp-tools-v1","...":"..."}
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
{"schema_version":"bashy-toolbox-v1","tools":[{"kind":"mcp","name":"{ID}","...":"..."}],"...":"..."}
```
exit: 0

### T-15
A shapeware app is detected first, before its plain skill.
```console
$ toolbox add examples/repos/shapeware-repo --dry-run --json
{"kind":"shapeware","registered":false,"schema_version":"bashy-toolbox-v1","...":"..."}
```
exit: 0

### T-16
A `file:` URI names the same folder as its bare path.
```console
$ toolbox add "file://$PWD/examples/repos/skill-repo" --dry-run --json
{"address":"...","kind":"skill","registered":false,"schema_version":"bashy-toolbox-v1","...":"..."}
```
exit: 0

### T-17
A bare `./` path resolves to the `file:` URI of that folder, reported as `address` (the drive form follows the operating system, so only the scheme and the folder's tail are compared).
```console
$ toolbox add ./examples/repos/skill-repo --dry-run --json | grep -c '"address":"file:///[^"]*/examples/repos/skill-repo"'
1
```
exit: 0

### T-20
`--name` chooses the registered name.
```console
$ toolbox add examples/repos/skill-repo --name hello-two --dry-run --json
{"kind":"skill","name":"hello-two","registered":false,"schema_version":"bashy-toolbox-v1","...":"..."}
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

### T-21
A local MCP server command has no browser sign-in: the flow needs an endpoint a browser can reach.
```console
$ toolbox signin {ID} --json
```
exit: 1

### T-13
Remove the tool.
```console
$ toolbox rm {ID} --json
{"name":"{ID}","removed":true,"schema_version":"bashy-toolbox-v1","...":"..."}
```
exit: 0

### T-14
Removing it again still exits 0.
```console
$ toolbox rm {ID} --json
{"name":"{ID}","removed":false,"schema_version":"bashy-toolbox-v1","...":"..."}
```
exit: 0
