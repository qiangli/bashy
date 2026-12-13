# Plan: the self-build path as dag.md targets (Sprint 227, Story 4189)

Owner, 2026-12-12: "keep in mind the build should use bash# fenced code dag.md
etc the bashy way". The roll, dist and receipt ran chains of `#!` scripts
(`tools/bashy-build/build.sh` → `run.sh`, `scripts/dist.sh` → `run.sh` →
`scripts/dist.sh` again in the image, `scripts/local-release-gate.sh`). They are
now Bash# (` ```bsh `) targets in `dag.md`, run by `bashy dag`. Base: the Go
port of the release glue (`tools/release`); nothing here reintroduces Python.

## What moved

| Was | Is |
|---|---|
| `tools/bashy-build/run.sh` (the image runner) | `bashy dag image-run RUN_SRC=DIR RUN_CMD=…`; `run.sh` is a thin caller |
| `tools/bashy-build/build.sh roll V SRC` | `bashy dag roll VERSION=V SOURCES=SRC`; `build.sh` is a thin caller |
| `tools/bashy-build/build.sh seed V BIN` | `bashy dag roll-seed VERSION=V BINARY=BIN` |
| `scripts/dist.sh` on the host | `bashy dag dist` (script removed) |
| `scripts/dist.sh` in the image | `bashy dag dist-image` (`dist` in the image hands over to it) |
| `scripts/local-release-gate.sh` | `bashy dag receipt` (script removed) |

`run.sh` and `build.sh` stay because other lanes take a runner path
(`go.sh`, `fixedpoint-offline.sh`, `test-bash-container.sh`,
`build-conformance-image.sh`, `release.yml`); each is a dozen lines that
forward to its target.

## Shape

- **A chain is a chain of targets.** `roll` is `roll-args` → `roll-preflight` →
  `roll-payload` → `roll-rootfs` → `roll-toolchains` → `roll-images` →
  `roll-smoke` → `roll-lock` → `roll`; `receipt` is `receipt-frozen` →
  `receipt-siblings` → `receipt-license` → `receipt-govulncheck` → `receipt`.
  `bashy dag --dry-run roll …` therefore prints the planned steps natively, and
  each body's first command announces the step (that line is what the dry run
  shows).
- **State between steps is a context directory**, not shell variables: each
  target body is its own shell. `roll-args` validates the operands, reads
  `image.lock` and writes `$BASHY_BUILD_CTX/env` (`printf %q` assignments);
  later steps source it and append what they learn (digests, the unique tag).
  The last step removes the directory; a failed roll leaves it for diagnosis
  and the next roll of that version recreates it.
- **Seed and roll share the chain.** `roll-args` takes `SOURCES` (roll) or
  `BINARY` (seed), never both; `roll-preflight` and the in-image compile are
  roll-only. The goal (`roll` / `roll-seed`) checks that the operands matched.
- **`image-run` keeps `run.sh` semantics**: digest verified before the run and
  never a pull on mismatch; mandatory preflight when
  `BASHY_BUILD_PREFLIGHT_MODE` is set; `BASHY_BUILD_PREFLIGHT=off` warns and
  skips; `BASHY_BUILD_OFFLINE=1`/`BASHY_OFFLINE=1` seals the container
  (`--network=none`, `GOTOOLCHAIN=local`, `GOPROXY=off`); the same engine argv.
- **Exit status.** `bashy dag` exits 1 for any failed target, whatever the body
  returned. A runner must return the command's own status, so `image-run`
  writes it to `BASHY_BUILD_STATUS_FILE` and `run.sh` returns that.
- **No external text tools in the bodies.** Lock and `commits.txt` values are
  read with `read`; digests are cut with parameter expansion. (bashy's
  `sed`/`cut`/`sort` refuse the macOS default locale; the old scripts leaned on
  them.)
- **Go where logic belongs in Go** is `tools/release` (dist, evidence) and the
  preflight, both already Go; the targets call them. No `~~~go` fence is used:
  a fence worker is compiled on first use, which the sealed runner and the
  previous release's image should not be asked to do in the release path.

## Preflight inventory

`tools/bashy-build/preflight` statically inventories every command the release
path starts and checks it against the host's and the image's command atlas. It
read `build.sh`, `run.sh` and `scripts/dist.sh`; it now reads the dag.md target
bodies (Bash# parser): the driving checkout's `image-run`, `roll*` and `dist`
as host commands, the candidate's `build-bashy-scratch`, `dist-image` and
`dist-plan` as image commands. It follows `RUN_CMD='…'` into the image, reads
option arrays (`NAME_flags=(…)`, `run_args+=(…)`), and reports a release target
that is missing from dag.md instead of leaving it unchecked.

## Tests

`go test ./tools/bashy-build/...` (needs `bashy` on PATH, as the script
drivers did): fake engines drive the real targets — digest mismatch, sealed
argv, exit status, the roll across a Go bump, the seed, mandatory preflight /
failure / `off` bypass for roll, dist and gate, `dist-image` stage handling,
the receipt steps on a frozen tree, `--dry-run` step order, `--list`.

## Not moved here

`scripts/build-bashy-artifact.sh`, `go-product.sh`, `go-tool.sh`,
`fetch-signed-runner.sh` and `govulncheck-release.sh` are still scripts. They
are leaf tools called from many places (every build target, the Go dist driver,
Go tests, CI on three operating systems), not the roll/dist/receipt chain, and
two of them carry their own script-level test suites. Moving them is a
follow-up; the targets above call them through `"$BASHY"`.

The real roll and dist need the gate host's container engine and were not run
on the development machine.
