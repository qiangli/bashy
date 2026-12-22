---
id: ec184e194b6c
kind: bug
title: 'bashy NAME runs any shipped tool: find it, register it, build it, run it'
seq: 3551
status: done
priority: p1
labels:
    - release
created: 2026-12-22T15:01:09.303652Z
assignee: claude-fable5.1
sprint: 958
sprint_id: 0cfd04ba-bb5c-5f6e-b8f8-a579adfd5205
sprint_title: 'Any tool shipped with bashy runs by name: find it, register it, build it, run it'
closed: 2026-12-22T15:44:26.179997Z
closed_by: claude-opus5.6
---

Owner request (2026-12-22): for any tool shipped with bashy, wherever it lives (embedded, optional, toolchain, examples): registered, run it; not registered, find it, register it, build it, run it.

## Root cause (product defect, seen on eff40172)
`bashy viewer` failed three times in a row on a machine with bashy installed:
1. `bashy: viewer: command not found`. The front door (`internal/agentos/agentos.go`, just before `isMissingCommandToken`) consults adapted verbs, the user's command ring, skill docs and tool shortcuts, then exits 127. It never looks at the tools under `examples/`. Those are registered only by `bashy-defaults` (the DEFAULT_COMMANDS table) or by a hand-run `register.sh`. Also failing today: form, chart, notepad, page, whiteboard, brainstorm, session, calendar, notes, update.
2. `viewer.bsh: line 39: go: command not found`. Scripts call bare `go`, although bashy manages its own Go (`bashy go version` works). About 36 example scripts mention `go build/run/env/mod`; ADAPTERS.md already promises a `bashy go` fallback.
3. The build then needs the desk kit and chart modules in the local module proxy. Only `examples/desk/viewer/register.sh`, through `examples/desk/register-modules.sh`, publishes them.
optional/, toolchain/ and yoke/ adapters already resolve through `adaptedVerbs`; examples are the gap.

## What to build (smallest change)
At the last step before the 127, look NAME up in an index of shipped tools. On a hit: say on stderr, in one line, what is being set up; get the release-pinned source the way Go adapters do (`resolveAdapterScript` / `adapterSourceFetch`); register it with the mechanism the tool already has (its `register.sh`, or its DEFAULT_COMMANDS row); then run it through `runRegisteredFrontDoor` with the original arguments, stdio and exit status. Bashy's managed Go must be reachable by the registration, build and run steps when the host has no `go`; fix that in one place, not in 36 scripts, if possible.

## Rules
- The index is derived from what is shipped (register.sh files, DEFAULT_COMMANDS, adapted verbs), embedded in the binary, with a test that fails when it drifts. No hand-kept second list.
- The user's own registration always wins and is never overwritten. Only names in the embedded index are ever set up; never the current directory, PATH or the network catalog.
- Register from the persistent release source under BASHY_HOME, never from a temporary directory (see umbrella todo acffbc4a639c).
- Registration keeps each tool's declared effects and requirements; it grants nothing. No tool is registered at certification (`VSC_PROFILE=cert`) or in the plain bash drop-in mode; both keep 127.
- Setup output goes to stderr only. A failed setup exits non-zero, names the cause and the command that fixes it, and leaves no half-made registration.
- An unknown name keeps today's message and exit 127.
- Two first runs at the same time must not corrupt the registration.

## Not in scope
Bare names inside scripts, prebuilt binaries or smaller first-use downloads (8635d6757a7c, 7100d31bcb5e), sealed no-network venues beyond a clear error (4f8f81c2ad8c), rewriting examples, renames.

## Prior art
- Inside bashy: first-use build in `internal/agentos/adapter_dispatch.go`; `healRegisteredScript` in `internal/agentos/registered.go`; `bashy-defaults`; the per-tool `register.sh`; `examples/catalog.yaml`.
- Outside: mise and asdf shims, `npx`/`uvx`, and the distro command-not-found handlers. Idea taken: resolve on a miss, then run. Not taken: fetching an arbitrary package by the name typed. No outside code is used, so no licence applies.
- Known pitfall: typosquatting when any typed name can be fetched and run. Avoided by the closed, release-pinned index.

## Acceptance
1. Contract first: add assertions to `shapeware/command-kinds/CONTRACT.md` (or a better-fitting surface) for: shipped and unregistered runs; registered runs as before; the user's own record wins; unknown name is 127; then make its judge pass.
2. Table-driven Go test over every shipped name: each resolves to a runnable or registrable tool.
3. End to end, from a fresh HOME with no `go` on PATH: `bashy viewer --help`, one other Go app (notepad or calendar) and one DEFAULT_COMMANDS script work on the first command and on the second.
4. `go test ./internal/agentos/...` has no failure that is not already red on the base commit (compare by test name; Sprint 957 tracks the known reds).
5. The agent-identity judge (`shapeware/agent-identity`: source, build, test) passes on the candidate, because the front door changed.
6. Nothing in the diff names a machine, login, address or home path.

## Manager notes (2026-12-22)
- Index the names a `register.sh` registers, not its directory name; some register several or none. Leave out test fixtures (`examples/desk/kit/internal/fixture`). If a shipped tool cannot be set up unattended, keep it in the index and make the test name it and say why; never drop it silently.
- Put the look-up in a new file (`internal/agentos/shipped.go`, `shipped_test.go`); `agentos.go` gets only the call. Name every new test `TestShipped...`: the recorded verify runs `-run Shipped`.
- Build with `GOWORK=off CGO_ENABLED=0`. A host without `go` can use `bashy go`.
- Every hand run uses a throwaway HOME, BASHY_HOME and XDG_CACHE_HOME, with no `go` on PATH. Never register anything in the real home.
- A user record that appears while setup runs also wins: re-check under the lock before registering.
- Commit the contract, code and judge results together, with the Sprint, Story and Story-ID trailers, then submit. The manager merges and moves the pins; do not push.
