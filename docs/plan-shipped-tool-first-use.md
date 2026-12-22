# Shipped tools on first use

Sprint 958 · Story 3551 (`ec184e194b6c`) · 2026-12-22

Owner request: for any tool shipped with bashy, wherever it lives (embedded,
optional, toolchain, examples): registered, run it; not registered, find it,
register it, build it, run it.

## Defect

`bashy viewer` on a host with bashy installed failed three times in a row:

1. `bashy: viewer: command not found`. The front door consulted adapted
   verbs, the user's command ring, skill docs and tool shortcuts, then exited
   127. The tools under `examples/` were registered only by `bashy-defaults`
   (the `DEFAULT_COMMANDS` table) or by a hand-run `register.sh`.
2. `viewer.bsh: line 39: go: command not found`. Shipped scripts call bare
   `go`, although bashy manages its own Go (`bashy go version` works).
3. The build needed the desk kit and chart modules in the local module proxy,
   which only `examples/desk/viewer/register.sh` publishes.

`optional/`, `toolchain/` and `yoke/` adapters already resolved through
`adaptedVerbs`; the examples were the gap.

## Change

Three files carry the change; everything else is derived.

- `internal/agentos/shipped.go` (new). At the last step before the 127 the
  front door looks the name up in an index of shipped tools. On a hit it says
  on stderr, in one line, what it is setting up; gets the release-pinned
  source under `BASHY_HOME` the way Go adapters do (`refreshSrcPinForAdapters`,
  `src.ResolveCheckout`, `adapterSourceFetch`); takes a per-tool file lock;
  re-checks the ring; runs the mechanism the tool already has (its
  `register.sh`, or `bashy-defaults apply` for a `DEFAULT_COMMANDS` row) with
  all output on stderr; then runs the record through `runRegisteredFrontDoor`
  with the original arguments, stdio and exit status.
- `internal/agentos/agentos.go`: one call, `lookupShippedTool`, inside the
  existing `isMissingCommandToken` branch.
- `internal/agentos/registered.go`: `runRegisteredFrontDoor` passes the child
  env through `withManagedGo`.

### The index is derived, not kept

Three embedded sources, read once at first use:

| Source | How the names are read | Kind |
|---|---|---|
| `examples/**/register.sh`, now embedded as data in the adapter mirror (`layout.IsShippedRegisterScript`; the kit test fixture excluded) | `registerScriptNames`: a static parser for the five shapes the shipped scripts spell `commands add` in (literal, `name=${1:-X}`, `name=X`, `for spec in a:… b:…`, a wrapper function assigning `$1`, and a `while read` loop over a sibling YAML list, embedded as a companion) | `register` |
| the `DEFAULT_COMMANDS` table of the embedded `bashy-defaults.bsh` | `embeddedDefaultCommands` (already there for self-heal) | `default` |
| `adaptedVerbs` | the map itself; these never miss, the index carries them so the table test proves every shipped name | `adapter` |

`TestShippedIndexMatchesSourceTree` fails when an embedded `register.sh`
differs from the source tree, when a script registers in a shape the parser
cannot read, when a fixture name leaks in, or when a default row or adapted
verb is missing. `TestShippedEveryNameResolvesOrIsRegistrable` is the
table-driven test over every shipped name; it names the tools that cannot be
set up unattended and why (`shippedOperatorOnly`: the two transcribe
register scripts take an absolute executable path) and the one register.sh
whose default name bashy already ships a verb for (`site`).

### Managed Go in one place

`withManagedGo(env)`: when `go` is not on the child's PATH, append one shim
directory (`$BASHY_HOME/managed-go/bin`) whose `go` (or `go.cmd`) execs this bashy's
`go` by absolute path. Used by the setup child and by every registered-command
run. A host toolchain is never shadowed (the directory goes last); no shipped
script changed. Verified on this host that the shim does not recurse:
`bashy go` builds its own adapter through the in-process provisioner.

### Rules enforced

- The user's registration wins: the ring is consulted before the fallback and
  again under the lock right before registering.
- Only index names are set up; `cert` profile keeps 127; the `bash` drop-in
  never wires this dispatch.
- Registration runs from the persistent release checkout, never a temp dir,
  with the tool's own declared effects; nothing is granted.
- A failed setup exits non-zero, names the cause and the command that fixes
  it, and removes a registration the failed setup itself created.
- Two first runs serialize on `$BASHY_HOME/shipped/<name>.lock`.

## Contract

`shapeware/command-kinds/CONTRACT.md` S-01 to S-04 (first use runs; a
default row runs through `bashy-defaults apply`; the user's record wins;
unknown name is 127), feature `shipped-tool-first-use` in `features.yaml`,
SKILL version 0.5.0.

## Evidence (2026-12-22, this host, no `go` on PATH)

Fresh `HOME`, `BASHY_HOME`, `XDG_CACHE_HOME`; candidate built with
`GOWORK=off CGO_ENABLED=0`:

| Command | First call | Second call |
|---|---|---|
| `bashy viewer --help` | set up from `examples/desk/viewer/register.sh`, exit 0, 44 s | exit 0, no setup |
| `bashy notepad --help` | set up, exit 0 | exit 0, no setup |
| `bashy inventory --help` | `bashy-defaults apply`, 74 registered, exit 0 | exit 0, no setup |
| `bashy nope-xyz` | `command not found`, exit 127 | — |

Judges on the candidate (managed Go on PATH): `command-kinds` source, build
and test pass, 27/27 assertions including S-01 to S-04. `agent-identity`
source and build pass; its test step fails 16 assertions on this host, the
same 16 with the same output on the base commit (macOS `script` has no `-c`,
no `timeout` on PATH, and a Claude harness in the judge's process tree), so
they are venue failures, not regressions. `go test ./internal/agentos/...`
has no red test that is not red on the base commit;
`TestEmbeddedAdaptersMatchSourceTree` turned green because the regenerated
mirror now matches the tree.

Not in scope: bare names inside scripts, prebuilt binaries or smaller
first-use downloads, sealed no-network venues beyond the clear error
`adapterSourceFetch` already gives, rewriting examples, renames.
