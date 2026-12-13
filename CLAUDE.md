# CLAUDE.md

For app or example discovery, start with [examples/AGENTS.md](examples/AGENTS.md) and the local [catalog](examples/catalog.yaml).

This repo has shapeware: run `bashy --bashsharp shapeware/index.bsh`

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project

The downloadable **`bashy` executable contains both the Bash shell and Go
coreutils**. A link to that same file named `sh` or `bash` starts the plain
PATH-based shell; a link named for a supported utility starts that applet.
`bashy` itself starts the AgentOS shell. Users need only the `bashy` download;
links are entry points, not additional payloads.

This repo also builds a separate, lean `bash` executable for compatibility
work. It shares the shell core (`internal/cli`) with `bashy` but has a distinct
`main` package and import graph:

- **`bash`** (`cmd/bash`) — a pure-Go **Bash 5.3 drop-in**: runs Bash scripts
  and interactive sessions with the same flags and semantics as `bash` 5.3,
  resolving external commands through `PATH` exactly as bash does. Its import
  graph **never includes coreutils** or any AgentOS surface, so it stays lean
  (measured 2026-08-05 on darwin/arm64: **6.2 MB vs. bashy's 81 MB**; see
  §Binary size for where the difference goes). **The compliance harness drives `bin/bash`, so
  the conformance work measures this pure drop-in.**
- **`bashy`** (`cmd/bashy`) — the **AgentOS system shell**: the same shell core
  plus the coreutils `shell.Handler()` ExecHandler (pure-Go userland
  cat/ls/grep/… , the `ast` code-intel command (ast symbols/search/refs/map/query),
  the `graph` verb's code-knowledge-graph read subcommands (graph build/stats/neighbors/impact/path/hotspots/query,
  gfy-backed, model-free), and its knowledge-graph CONTRIBUTION subcommands
  (graph note/link/observe/forget write · graph recall/notes/pitfalls read —
  a durable, shared, per-repo "agentic wiki" agents enrich; append-only store at the repo root),
  and its EXECUTION subcommands (graph history/space/reached read · graph learn
  writes what was observed into kb as CANDIDATE pages · graph evidence resolves a
  page's pointer back to the raw records — the agentic replacement for the
  interactive-only `history` builtin; see `docs/agentic-history-and-space-graph.md`
  and, for the layer model, `../docs/knowledge-substrate-reconciliation.md`),
  in-process across
  Linux/macOS/Windows) and the front-door subcommands (`bashy weave …`,
  `bashy podman …`). It is the self-contained bootstrapper for a whole
  unix-like userland (bash + coreutils + pkg + external tools).

The AgentOS surface is injected by the `bashy` entry point: `internal/cli`
exposes two no-op hook vars (`AgentOSDispatch`, `AgentOSWireExec`); `cmd/bashy`
sets them to `internal/agentos.{Dispatch,WireExec}` only when invoked as
`bashy`; its `sh` and `bash` aliases leave the defaults. `cmd/bashy` also
registers Go coreutils applets and dispatches their alias names directly.
`cmd/bash` never imports coreutils or AgentOS. `bashy dag build` produces the
optional `bin/bash` alongside `bin/bashy`; release archives build the single
`bashy` payload directly from `cmd/bashy`.

The interpreter engine lives in the
[`qiangli/sh`](https://github.com/qiangli/sh) fork of `mvdan.cc/sh` (published
as the Go module `mvdan.cc/sh/v3`), which carries the unmerged Bash 5.3
interpreter patches.

This repo is **just the CLI + its compliance harness**: flag parsing, prompt
expansion, startup files, version vars, the interactive loops, and the bash
5.3 test-suite runner. The actual shell semantics (parameter expansion,
arrays, namerefs, `[[ ]]`, arithmetic, builtins, …) live in `mvdan.cc/sh/v3`'s
`interp`/`expand`/`syntax` packages. A feature that needs an interpreter
change is edited in `../sh`; this repo measures it via `bashy dag test-bash`.

### Source layout

File-by-file map: **`docs/source-layout.md`**. Orientation: `cmd/bash` is the
pure drop-in entry (no AgentOS imports), `cmd/bashy` wires `internal/agentos`
into the shared `internal/cli` core; `internal/agentos/` is the AgentOS wiring
over `../yoke` + `../coreutils` (ExecHandler ring, front-door dispatch, learn
middleware, contracts natives); `tools/bash53suite` is the ONE fixture runner;
`skills/` is embedded; `native/` is the unix C launcher; `scripts/` holds the
supply-chain and build-isolation lanes `bashy dag test` runs first.

## Name

**Three substrates, three names.** Bashy is built in three cumulative layers, and
each has exactly one short name. Use these words; the corpus previously carried
four competing framings for the same triple.

| # | Short name | What it covers | Carried by |
|---|---|---|---|
| 1 | **Classic** | GNU Bash 5.3 compatibility + POSIX 1003.1-2016 conformance, **plus the pure-Go coreutils userland** | `bin/bash` (shell) + the coreutils ExecHandler |
| 2 | **Bash++** | the opt-in language extension: Go-shaped constructs, plus the Python/TypeScript ergonomics Go omits (**Bash#** is a tier *inside* it, never a third dialect) | the `sh` parser/interpreter dialect seam |
| 3 | **Yoke** | the agentic framework — tools, policy, durable sessions, communication, coordination, workflow, observability | `bin/bashy` (`internal/agentos`, planned `coreutils/pkg/yoke`) |

Spoken as a ladder: **Classic → Bash++ → Yoke.** The ordering is load-bearing —
a higher layer may never weaken a lower one.

**Naming rules:**

1. **Classic** names *bashy's* layer 1. **GNU Bash** or **stock bash** names the
   external reference implementation. Never bare "Bash" for either — that
   ambiguity is why this vocabulary exists. Not "basic": this is the most
   rigorous layer in the repo, not a cut-down one.
2. **Bash++** in prose (capital B, `++`). Never `bashy++`. Machine tokens are
   separate and already settled: `--bashpp` canonical, `--bash++` human alias,
   `syntax.LangBashPP` / `"bashpp"`.
3. **Yoke**, capitalized, no prefix — never "bash yoke". Layer 3 does not exist
   in the `bash` binary at all (`cmd/bash` structurally cannot link
   `internal/agentos`), and Yoke is a general agent framework shared with ycode,
   not a bash feature.
4. Do **not** prefix all three with "bash". The prefix is not parallel: layer 1
   *is* Bash, layer 2 is a superset *of* Bash, layer 3 is *not Bash at all*.
5. `cert` still names the *workstream*; `compat` and `conformance` still name the
   two *promises* inside Classic. Those are a different axis and are not renamed.
   Retired as layer-3 names: "agentic extension", "agentic superset", "O3"
   (`O3` keeps its own meaning as the ollama/oci/otel tool bundle).

**Pillars are not substrates.** `docs/philosophy.md` §4 decomposes the thesis into
three *pillars* — compatibility → capability → agency — and that is a different
axis from the three substrates above. A pillar is what bashy must have to be
trustworthy (none is removable); a substrate is a surface you address by name. So
**Bash++ is not a pillar precisely because it is opt-in** (`--bashpp`, off by
default), and **the userland is not a substrate** because it is not separately
addressable — it is *how Classic keeps its compatibility promise on three
operating systems*. Pillars I and II both land in Classic; pillar III is Yoke.
Don't cite "the three pillars" when you mean the three substrates.

**The backronym nests; it does not collide.** BASHY expands to *Bashy's Agentic
Shell Harness Yoke*, whose head noun is **Yoke**, modified by *Agentic Shell
Harness*, possessed by *Bashy* — so the phrase names **a yoke belonging to
Bashy**, which is layer 3. The acronym names the product; its expansion names the
product's top layer. Recursive in the GNU lineage, which is the joke. Design of
record for layer 3: `../docs/bashy-yoke-framework.md` (planning-only, deferred).

**Layer-3 agent surfaces.** `genie` is bashy's own agent and backend: session,
memory, context, loop and tool-call behaviour are genie work (mechanism in the
ycode engine bashy links, policy in genie's YAML). It is headless — no input
box, scrolling, type-ahead or slash commands; invoked interactively it hands
off to `bashy ycode`, the TUI and web chat UI for human users, which opens on
genie. `bashy ycode` accepts a bare minimal slash set (`/config /init /clear /plan /save
/resume /model`, help, quit) for human convenience only; each is a shorthand
for a declared `bashy ycode` command, which remains the surface for scripts,
recipes and agents. `/config` reports the effective configuration or selects a
validated file without mixing session histories; `/init` uses repository
`GENIE.md` while preserving other agents' instruction files. `/clear` starts a
clean session retaining configuration and model, leaves the previous session
resumable, and refuses during a live turn or approval. bashy is the only binary users install; the ycode engine
has no release channel of its own, and tool `ycode` is an alias of tool
`genie` (`ycode:MODEL` equals `genie:MODEL`). Position of record:
`../docs/bashy-agent-tui-design.md` §5.1.

## Module wiring

`go.mod` pins every sibling at a real version (Sprint 390; rules in the
dhnt umbrella's `docs/bashy-go-module-contract.md`): requires at
pseudo-versions for coreutils, yoke (and its nested otel/oci/llmgw modules),
bashsharp, ycode/genie, gfy and outpost (a `tool` directive: the release
builds `github.com/qiangli/outpost/cmd/outpost` at that version, never linked
into bashy — `TestBashyBinaryDoesNotLinkOutpost`), and versioned replaces for
the forks published under an upstream path:

```
replace mvdan.cc/sh/v3                        => github.com/qiangli/sh/v3 <pseudo>
replace github.com/ergochat/readline          => github.com/qiangli/readline <pseudo>
replace github.com/gtsteffaniak/filebrowser/backend => github.com/qiangli/filebrowser-quantum/backend <pseudo>
replace github.com/odvcencio/gotreesitter     => github.com/qiangli/gotreesitter <pseudo>
replace github.com/benhoyt/goawk              => github.com/qiangli/coreutils/third_party/goawk <pseudo>
replace github.com/ollama/ollama              => github.com/qiangli/ollama <pseudo>
replace go.podman.io/podman/v6                => github.com/qiangli/podman/v6 <pseudo>
```

`../sh` is the interpreter engine; `../bashsharp` is the **Bash# language's
front door** (Sprint 211: `sh` ← `bashsharp` ← `bashy`; Bash# was Bash++
until 2026-09-18 — rail5/bashpp owns that name, see
`bashsharp/docs/naming-collision.md`; the engine's `BashPP` identifiers are
deliberately unchanged) — `bashsharp/front` is the dialect selector + the
direct Go-source interface that `internal/cli` calls (`--bashsharp`,
`--source=go`, `--check`, `--go-list`; `--bashpp`/`BASHY_BASHPP`/`.bpp` are
deprecated aliases that warn once), `bashsharp/transpile` is
what `bashy transpile` dispatches to and the import that wires the Go front
end into `cmd/bashy` (the `bash` drop-in never imports it — the
`TestGoSourceFrontEndIsNotLinkedIntoClassicBash` ratchet; it DOES reach
`front`, as it has carried `--bashpp` since Sprint 97). The engine itself —
the evaluator, `lower`, `gosource`, `polyglot`, the grammar — still lives in
`sh` (`bashsharp/docs/seam.md` says why), so a Bash# *semantics* change is an
`sh` change and a Bash# *front* change is a `bashsharp` change; the contract
natives (`@require`/`@ensure`/`@guard`/`@trace`/`@retry`) and advice stay
here in `internal/agentos` because they need yoke policy + OTel, which
`bashsharp` may not import. `cmd/bashsharp` (in bashsharp) is the language's
own binary, what the `bashsharp-tests` corpus harness measures. `../coreutils` is the AgentOS hub that
supplies the pure-Go userland + code-intel verbs the `bashy` binary injects (only
`agentos.go` imports it); `../readline` is the ergochat/readline fork the
interactive loop uses (the module path keeps the upstream name — the flat-layout
convention is about the sibling dir, not the module string). The files panel
uses the qiangli/filebrowser-quantum fork as a versioned module (no sibling;
the old `../filebrowser` v2 fork was removed 2026-11-16). A standalone clone builds with stock go (it downloads the pins); inside the
dhnt umbrella the root go.work builds the live sibling submodules instead.
The shell runtime stamp (`transpile.ShellRuntimeCommit`) is the sh fork
version on the go.mod replace line.

Release tooling and example apps that nothing shipped imports are their own
modules, so the root `go test ./...` covers only the product: `tools/{bash53aggregate,bashysignalprobe,licensegate,mergegate,release,releaseeligibility,verifyhost,windowswslocale,yashsuite,ztst}`
and `examples/{backup-pull,defaults,desk,film,local-knowledge/kb-ui,onboard,outpost-profile,satellite-member,satellite-provision,service-door,shaping/website,shaping/website/template,share-docs,vlog,team-space,wakeup,workflow}`
each have a `go.mod` (module path = import path, so no code moved). The
script-only `examples/showcase` embeds its Python renderer in Bash# and
uses `BASHY_BIN=/path/to/bashy examples/showcase/checks/smoke.sh` for its
local check. Run a tool
with `scripts/go-tool.sh NAME ARGS` (keeps the caller's cwd); test one with
`GOWORK=off go -C tools/NAME test ./...`. Tools importing bashy `internal/`
packages, plus `tools/{elfaudit,productgo}` (binary e2e, product build path),
stay in the root module. A nested module restates only the replaces it needs.

**A local umbrella build cannot catch code that needs a newer sibling than
go.mod pins** — the go.work hides it, and CI (no workspace) fails with
`no required module provides package` for code that plainly exists. So
`scripts/hooks/pre-push` resolves the standalone graph
(`GOWORK=off go list -deps`) at push time; install it with `bashy dag hooks`. To
move pins: push the sibling first (a pin must name a pushed commit), then
`bashy mod sync` (or `bashy dag sync` at the umbrella root), commit go.mod
and go.sum with the change that needs them. `bashy mod drift` shows what
trails. bashy and ycode require each other: that edge always trails and is
bumped by hand (`go get github.com/qiangli/ycode@<sha>`) when bashy needs a
newer ycode.

## Build / test / lint

```sh
bashy dag build              # -> bin/bash (pure drop-in, cmd/bash) + bin/bashy (AgentOS, cmd/bashy) — two independent binaries
bashy dag build-bash         # only bin/bash — all the conformance harness needs (skips the embed-heavy bashy build)
bashy dag build-host         # full unix host build (= BASHY_ENGINES=1 BASHY_OBS=1 + embed blobs)
bashy dag install            # install to $DHNT_BIN_DIR (default ~/.local/bin) — installs the .real pair too
bashy dag build-fips         # both binaries against the Go FIPS 140-3 module (GOFIPS140) — see docs/fips-140.md
bashy dag test               # scripts/test-build-fail-closed.sh, then go test ./...
bashy dag test-bash          # native non-root local diagnostic (serial)
bashy dag test-bash-parallel # native host diagnostic, fanned out across cores
bashy dag test-bash-gate     # THE release gate: sealed 86/86 in both Bash# modes
bashy dag test-bash-container # one sealed mode (BASH53_BASHPP=0), writes evidence JSON
bashy dag test-bash-list     # list available fixtures with per-fixture PASS/FAIL/TIME/SKIP
bashy dag test-yash          # yash POSIX (-p) scoreboard — the headline conformance-frontier metric
bashy dag test-yash-list     # print the current bashy-specific yash failure list
bashy dag test-zsh           # zsh-own-suite Tier-0 scoreboard (tools/ztst runner; INFO metric, not a gate)
bashy dag test-uutils        # REFUSES native host execution: use only the contained runner (OOM/root-walk landmines)
bashy dag test-uutils-safety # the only bounded uutils harness validation that may run natively
bashy dag dist               # cross-compile static binaries for all 6 platforms (pure Go, no siglaunch — see below)
bashy dag roll VERSION=… SOURCES=…  # gate host: the previous release builds the next build image (dry run: --dry-run)
bashy dag image-run RUN_SRC=… RUN_CMD=…  # run a command in the locked build image (tools/bashy-build/run.sh forwards here)
bashy dag receipt            # in the image: the local security receipt (tools/release evidence collect)
bashy dag contained-gate     # gate host: the per-merge gate (dist preflight, sealed build/vet/test, airgap smoke); exit status is the verdict
bashy dag merge-gate         # gate host: the poller that runs contained-gate on each merge to main (tools/mergegate; ledger in tools/bashy-build/README.md)
bashy dag smoke-chat AGENT=… # governed-launcher contract smoke (INFO, SKIPs without an agent or pty)
bashy dag hooks              # install scripts/hooks/pre-push (gofmt + standalone module graph)
bashy dag tidy               # go mod tidy + gofmt -s -w . + go vet ./...
bashy dag --list             # every target with its doc line
bashy dag --makefile         # regenerate the forwarding Makefile (verify: --makefile --check)
```

**There is no hand-written Makefile.** `dag.md` is the only build and test
source (Sprint 660); the committed `Makefile` is a GENERATED, forward-only
projection of its targets — every recipe is `bashy dag <target>`, and
`.DEFAULT` forwards anything else — kept so that an agent or a human who
reaches for `make` is taught the native form. Never edit it: `bashy dag
fmtcheck` fails when it drifts from `dag.md`, and `bashy dag --makefile`
regenerates it. `make <target>` still works everywhere (under GNU make and
under bashy's own POSIX make), and `VAR=value` operands pass through to the
dag target either way.

**The self-build path is dag.md targets** (Sprint 227): the image runner
(`image-run`), the rolling chain (`roll`, `roll-seed` and their `roll-*`
steps), `dist`/`dist-image` and `receipt` are Bash# (` ```bsh `) bodies, not
script chains; `tools/bashy-build/{run,build}.sh` only forward to them. A
change to what those bodies run must keep the preflight inventory
(`tools/bashy-build/preflight`, which parses them) and
`go test ./tools/bashy-build/...` green. Design:
`docs/plan-self-build-dag-targets.md`.

### Product runtime startup contract

Build shipped binaries through `scripts/go-product.sh build` (used by the dag
build targets, DAG artifact builds and release configuration). It applies a
source-hash-pinned
Go 1.27.2 overlay so ordinary inherited asynchronous signal ignores survive
before main. It never modifies the installed GOROOT. Plain upstream `go build`
does not supply this early-startup contract. The wrapper is build-only; use
ordinary `go test` to run tests, whose product-building helpers use the wrapper.
See `docs/plan-startup-signal-contract.md` for the precise scope and gates.

### The unix binaries are a C launcher over the Go binary

On linux/darwin, `bashy dag build` / `build-bash` / `build-bashy` / `build-fips` /
`install` emit **two files per shell**: `bin/bash.real` (the Go program) and
`bin/bash` (a small native C launcher compiled from `native/siglaunch.c.in` with
`cc`, which execs it). Same for `bashy`/`bashy.real`. The launcher exists because
the Go runtime resets most inherited `SIG_IGN` dispositions before `main`, and a
POSIX shell must remember them forever — siglaunch snapshots them pre-Go and
passes the names through the interpreter's sideband. Added 2026-08-07 for the
POSIX-cert startup-signal behavior — its regression test is
`internal/cli/signal_tp714_fault_unix_test.go` (plus `native/siglaunch_test.go`).

Consequences: `go build -o bin/bash ./cmd/bash` **overwrites the launcher with the
Go binary** and silently loses the snapshot — always go through `bashy dag
build` (or `make build`, which forwards to it). The harness, `bashy dag
install`, and the installer all know about the `.real` pair. Windows and every
`bashy dag dist` cross-compile are plain pure-Go binaries with no launcher
(`CGO_ENABLED=0`), so this is a host-build shape, not a shipped-artifact one.

The public 86-fixture Bash 5.3 gate is necessary but not the complete shell
regression gate. On the licensed native host, the sibling proprietary harness
must also run `make test-bash-system ARM=<unique-name>`: all 493 VSC shell TPs
drive `bin/bash` while `/vsc/cushim` is absent and external commands resolve to
VSC/host providers. Require it for release candidates and changes affecting
shell semantics. It is intentionally not a Bashy Make target or public-CI job:
the VSC suite is licensed and the OSS Bashy repository must not depend on the
proprietary harness checkout.

**dev-host delivery gate.** A verified Bashy change is not complete when tests
pass or a commit is pushed. After the umbrella pin is bumped, rebuild on dev-host,
install the canonical binary with `bashy dag install` (default
`~/.local/bin/bashy`), and smoke-test the changed command surface through that
installed PATH binary. Record the installed path and smoke result in the
handoff. Do not substitute a repo-local binary for this final check.

**Release checklist.** Releases are milestone-based semver bundles, not tags on
every commit. Before proposing a tag: the authoritative GNU Bash 5.3 gate has
zero regressions; the 493-TP VSC Bash-only/system-utility gate is green;
applicable POSIX/compliance and focused tests are green;
submodule commits and pins are pushed and clean; dev-host has passed the
rebuild/install/smoke gate above (including `bashy model`/`bashy agent` when
the fleet changes); and changelog/release notes are ready. The steward proposes
the tag/release after these gates; do not create one merely because a change
landed.

**Running a single test.** Two axes, depending on what you're iterating on:

```sh
bashy dag test-bash TESTS="comsub varenv"      # only those bash-5.3 fixtures (also honored by test-bash-parallel)
bashy dag test-bash-run TESTS="comsub"         # the fixture loop WITHOUT rebuilding bin/bash
go test -run TestPromptExpand ./internal/cli   # one Go test
go test -run TestDoctor -v ./internal/agentos
```

`TESTS=` is the fast inner loop for conformance work — the full serial suite is
minutes, one fixture is seconds.

### Conformance-suite host safety

`tools/bash53suite` arms a procguard before launching each fixture. Abrupt
harness death kills the fixture process group, and normal completion or timeout
also removes background descendants left in that group. On Windows the same
contract is provided by **Job Objects** (`proc_windows.go`, Sprint 216): the
harness puts itself in a kill-on-close job so every fixture is born contained,
and each fixture gets a nested job carrying the memory cap that is terminated
on reap. The Windows tests prove it on every push; the suite itself is
MEASURED there by `conformance.yml`'s `bash53-windows` job (tags /
`workflow_dispatch`, `scripts/ci-bash53-windows.sh`), which publishes exact
runnable/pass/fail/timeout/skip counts as an artifact. Since Sprint 245 that
leg runs against **bashy's own userland** (the pure-Go `yoke` multicall laid
out as a POSIX root under `BASHY_ROOT`, with the corpus's recho/zecho/xcase
helpers served by the harness binary itself). The final Sprint 253 production
artifact, run 35812307698, measured **86/86 on Windows and Linux**, with zero
failures, timeouts, or skips. A later Sprint 257 candidate with general POSIX
timezone handling passed **86/86** on two native Windows builds, native macOS,
and two Ubuntu test droplets. Quote the exact candidate and source of each
count (see `docs/plan-bash53-windows-leg.md` and the umbrella's
`docs/sprint-253-delivery-evidence.md`).

Never run the full uutils suite natively. A 2026-07-24 run triggered unbounded
reads from `/dev/zero`/`/dev/random` and recursive `--preserve-root` bypasses
that walked root-equivalent paths. Later contained runs found recursive `cp`
deadlocks on `test_cp_fifo` and the `--copy-contents` directory-permission race:
coreutils `40eb4b6` fixed both, and each exact public case passed separately
inside the capped `bashy-cert` VM. They are no longer quarantined, but must
still never run directly. A later process snapshot tentatively implicated
`test_cat::test_fifo_symlink`, but a bounded regression proved coreutils already
follows and opens the FIFO symlink, and the exact public case passed in
`bashy-cert`; that temporary skip is also retired. Attempt 5 then found
`test_dd::test_random_73k_test_lazy_fullblock` blocks forever because the test
opens its FIFO writer without a deadline after the current SUT rejects
unsupported `iflag=fullblock`; coreutils `c12313d` implemented full-block
reads with a bounded FIFO regression, and the exact public case passed in
`bashy-cert`, so that temporary skip is retired. Attempt 6 then found
`test_dd::test_seek_output_fifo` deadlocks because both the SUT output and test
producer open the FIFO write-only. Coreutils `55960c0` now consumes the output
offset through a readable FIFO endpoint, its bounded regressions pass, and the
exact public case passed in `bashy-cert`, so that temporary skip is retired.
Attempt 7 then found `test_dd::test_sync_delayed_reader` deadlocks because the
SUT rejects `conv=sync` before opening `if=fifo`, leaving the test producer
blocked in its write-only FIFO open. Coreutils `08a2a44` implements standard
sync/block/unblock padding and fixes audited `bs` precedence; all six pinned
public dd FIFO shapes have bounded regressions, and the exact observed case
passed in `bashy-cert`, so that temporary skip is retired.
`scripts/uutils-scoreboard.sh` is the only supported entry point: it always
uses a disposable, non-root OCI container with hard memory, PID, and wall-time
limits, no network, and no host-root/home mount. Its permanent known-case
quarantine has no override. A killed, truncated, or denominator-inconsistent
cargo transcript emits no scoreboard. Run only `bashy dag test-uutils-safety` for
bounded harness validation. See `docs/uutils-scoreboard.md` and
`../docs/conformance-test-landmines.md`.

Beyond the bash-5.3 fixture gate, the broader conformance matrix (engine
unit tests, POSIX-mode parity, the XCU/Oils/Austin/multi-shell differentials,
and the yash POSIX scoreboard) is driven via the `bashy dag` task runner — the
agent-first replacement for a hand-written Makefile:

```sh
./bashy dag build                   # fresh checkout bootstrap: builds bin/bashy if needed
./bashy dag install                 # install into $DHNT_BIN_DIR (default ~/.local/bin)
bashy dag suites.md -j8 -k          # whole conformance matrix in parallel (-k: don't halt on first failure)
bashy dag suites.md test-bash yash  # a subset of suites
bashy dag --list                    # every target with its doc line (what `make help` forwards to)
bashy dag --json test               # machine-readable envelope for an agent
```

`./bashy` (repo root) is a POSIX-sh bootstrap: it builds `bin/bashy` on first
use (preferring an already-installed `bashy` to compile itself) and then execs
it, so a fresh checkout can run `./bashy dag …` with nothing but Go on the box.
Once `bashy dag install` has run, drop the `./` and use the PATH binary.

`suites.md` and `dag.md` are literate task files: each `###` heading is a
target with `Requires:`/`Sources:`/`Effects:` metadata, run in topological
order through the in-process shell. `suites.md` is the conformance matrix
(`test-bash` is a native diagnostic; the release gate is `bashy dag test-bash-gate`;
the differentials are INFO probes);
`ci.dag.md` is the shared CI graph for dhnt Go projects — other repos pull it in
by pinned reference (`include: gh:qiangli/bashy@vX.Y.Z/ci.dag.md`) and override
only the vars that differ, so a change here is cross-repo.
`dag.md` carries the build/test/lint targets the Makefile used to hold, plus the
chunked / fleet / container conformance lanes (`test-bash-chunks`,
`test-bash-chunks-fleet`, `test-bash-chunks-container`, `yash-chunks`) the
Makefile never had. **The file is `dag.md`, lowercase** — `DAG.md` only resolves on a
case-insensitive filesystem (macOS) and breaks on Linux/CI.
**Bodies run in the invoking cwd (make parity, Sprint 185)** — `-f` only picks
the file; there is no `-C`: `bashy awd DIR -- bashy dag …` is the one
directory mechanism (`awd` is a front-door verb as well as a builtin). A
` ```bashpp ` body runs as Bash++ and may declare a `~~~py as py … ~~~`,
`~~~ts as ts … ~~~`, `~~~rs as rs … ~~~`, `~~~c as c … ~~~`,
`~~~cxx as cxx … ~~~`, `~~~go as go … ~~~`, `~~~powershell as ps … ~~~`,
or `~~~csharp as cs … ~~~` fence and call
`py.main()` / `ts.launch()` / `rs.launch()` / `c.launch()` /
`cxx.launch()` / `go.launch()` / `ps.Shout()` / `cs.Square()`;
`~~~bash` and `~~~sh` use fresh in-process Bash-5.3/POSIX child interpreters
(positional string args, stdout result, non-zero status error; never host bash);
`examples/dag/{mini-swe-agent,nanochat}/dag.md` (Python, `make
smoke-dag-python`), `examples/dag/{opencode,openclaw,hermes-agent}/dag.md`
(TypeScript — Hermes has both fences in one body; `bashy dag smoke-dag-typescript`,
Sprint 186), `examples/dag/{uv,codex,bun}/dag.md` (Rust — `smoke` reads the
workspace from a fence, `run` launches the `cargo build` output from one;
`bashy dag smoke-dag-rust`, Sprint 188) and
`examples/dag/{ffmpeg,curl,git,tesseract,llama.cpp,cmake}/dag.md` (C and
C++ — `smoke` includes the checkout's own self-contained header at compile
time, `run` launches the `configure`+`make` / `cmake --build` / `bootstrap`
output through `popen`; `bashy dag smoke-dag-c`, Sprint 190), and
`examples/dag/{gh,hugo,caddy}/dag.md` (Go — imports each checkout's package,
then launches its `go build` output; `bashy dag smoke-dag-go`, Sprint 192) are the
worked examples, one real repo each — see `docs/dag.md` §Bash++ bodies. A
body may also hold a TEXT fence (Sprint 234, B30): `~~~dockerfile as img` /
`~~~tf as iac` / `~~~k8s` / `~~~helm` / `~~~skill` / `~~~dag`, whose alias
exposes the processor's declared verbs with their effect atoms (`@guard`
denies an excess verb with 126), or `~~~<type> as <alias> !<runner>` for a
runner that declares its own `methods`; `examples/dag/caddy/dag.md` `image`
and `examples/quickstart/pipeline.bsh` under `bashy dag smoke-dag-text`. The
MANIFEST fences (Sprint 238) — `~~~cargo`, `~~~pyproject`, `~~~gomod`,
`~~~cmake`, `~~~makefile`, `~~~package` — carry a project manifest inline and
drive the toolchain bashy provisions in the directory `awd` chose, the tree
byte-identical (`examples/manifests/`, `bashy dag smoke-dag-manifests`); a
`~~~gomod` fence is the `~~~go` code fence's module. A dag body
must not lean on bashy's `sed`/`grep`/`cut`/`sort`/`tr` for a check: they
refuse the macOS default `LANG=en_US.UTF-8` (coreutils' ctype/collate locale
gate) — the examples cross-check with shell builtins only. Two more
body-vs-terminal differences (Sprint 190): `make` in a body is bashy's
in-process POSIX make; a directory whose makefile is a `GNUmakefile` is handed
to the host GNU make automatically, and any other GNU `Makefile` is driven with `env make …`; and
the body sees PATH only — the front-door shims (`bashy cmake`) are not
applied inside it, so a body's `cmake` must be on PATH. The TypeScript runtime is chosen per repo in the target's
`Env:` (`BASHPP_TYPESCRIPT_RUNTIME=bun` where the repo's own imports need Bun).
Inside DAG target bodies, use `"$BASHY" ...` for recursive bashy calls. Mirroring
GNU Bash's `BASH`/`BASH_ARGV0` split, `bashy dag` injects `BASHY`/`BASHY_EXE`
as the resolved executable path and `BASHY_ARGV0` as the raw argv0 string, so
targets do not drift to a stale PATH binary.

Under finer-grained `go`:

```sh
go build ./...
go test ./...
go test -run TestMain ./...
```

### Before pushing (what CI will run)

`.github/workflows/test.yml` runs a **3-OS matrix (ubuntu / macOS / windows)**,
and the Windows leg is the one that catches things a local unix run cannot:

- build + vet + `go test ./internal/agentos` on all three (Windows skips
  `internal/cli` — its readline / forced-interactive tests hang without a PTY);
- an **e2e dispatch gate** — `go test -tags e2e -run
  TestE2EAllListedCommandsDispatch ./internal/agentos` asserts every verb
  `bashy commands` advertises actually runs on that OS. Adding a verb without an
  atlas entry or a working stub fails here;
- a **cross-build of the lean `cmd/bashy` for all 6 release platforms** with
  `CGO_ENABLED=0`.

Push CI is unit and mock tests only (decided 2026-09-17). The GNU bash-5.3
conformance suite (the former `bash53-gate` job) runs from
`.github/workflows/conformance.yml` on `v*` tags and `workflow_dispatch`, and
the licensed POSIX shell arm never runs in Actions at all — both are release
gates (`kb:release-bashy`), not push gates.

So before pushing, at minimum cross-build for Windows (`CGO_ENABLED=0
GOOS=windows GOARCH=amd64 go build ./cmd/bashy`) plus `go test ./...`. Running
the workflow under `bashy act` does **not** cover this — act is Linux-only.

### Local-env PATH gotcha (wrapper shim)

If your `PATH` puts a wrapper shim in front of `sh` (some agentic dev tools
install one — `which sh` returns a `…/wrap/…/bin/sh`), Go tests that fork a
real shell can misbehave. Run the suite with a clean `PATH`:

```sh
PATH=/bin:/usr/bin:$(dirname $(which go)) go test ./...
```

## Workflow

All sprints use the same lifecycle and acceptance rules; no sprint number is
reserved for maintenance. Select a sprint explicitly or use `last` for the most
recently created card. Omitted sprint selection uses that same last card; it
does not create a sprint. Use `--no-sprint` for a standalone repository todo.
Personal todos remain standalone by default. Read `bashy sprint --help`.

Read `docs/TODO.md` to know what is open — it is the scoreboard and the todo
list. A todo needs no sprint to exist; sprint work is tracked as stories on
the card, and the sprint card (spec-ref, acceptance, continuity) carries the
request, plan and details. Delivery commits
carry `Sprint:` / `Story:` / `Story-ID:` trailers. After a change:
`go test ./...` and `bashy dag test-bash`, then commit.

The goal is **PASS-count flips**: `bashy dag test-bash-list` prints per-fixture
PASS/FAIL/TIME/SKIP, and the headline three-tuple at the top of `docs/TODO.md`
is the scoreboard. As of 2026-06 the bash-5.3 fixture suite is at **86 passing,
0 failing, 0 skipped (100% of 86 measured fixtures)** — so the active frontier
has shifted to the broader POSIX-conformance matrix in `suites.md` (the yash
POSIX scoreboard is the headline conformance-frontier metric there). A change
that flips a fixture FAIL → PASS without regressing anything else is worth
shipping; cleanup that doesn't move the count isn't the priority. Most flips
require a change in `../sh` (interp/expand/syntax) plus, sometimes, the CLI
glue here. Always re-read the live headline in `docs/TODO.md` rather than
trusting any count quoted here.

**Scoreboard reliability.** There is exactly **one fixture runner**:
`tools/bash53suite`. `bashy dag test-bash`, `bashy dag test-bash-parallel` and every
`bashy dag` chunk target drive that same binary — which is what makes
"chunked == serial" a checkable claim. (Until 2026-07-12 the Makefile
implemented a *second* runner in shell whose watchdog silently failed to kill a
wedged fixture; that hung CI for 20 minutes a run, and `continue-on-error: true`
reported it green while the gate went unmeasured for ~10 merges. Do not
reintroduce a second runner.)

The harness owns what the shell loop used to bolt on: the per-fixture transforms
(`expect`-line filtering, `cat -v` for control-char fixtures like `printf`), a
4 GB memory cap, a per-fixture timeout that always terminates, and a **private
per-run tree** — its own copy of the corpus plus its own `HOME` and `TMPDIR`. That
last part is load-bearing: the C helpers (`recho`/`zecho`/`xcase`) are built *into*
the fixture tree, so a shared tree lets a container run's ELF binaries poison a
native run (and vice versa) — measured at 47/86 vs 77/86 on the same container,
decided only by who built the helpers last. Private `TMPDIR` likewise kills the
`histexpand`/`history` cross-chunk race (they share `$TMPDIR/newhistory`).

Two things still bite:

- **A wrapper shim shadowing `sh` in `PATH`** (see the gotcha above) — run with a
  clean `PATH` (`PATH=/bin:/usr/bin:$(dirname $(which go))`).
- **A missing `external/bash-5.3` symlink false-*passes*** — the fixtures simply
  aren't there to run. The CI gate refuses a run with zero PASS lines for exactly
  this reason.

`BASH_TEST_SKIP` (and the harness's `-skip`) still exists for local iteration, but
**CI refuses any skipped fixture** (`scripts/ci-bash53-gate.sh`): a skip is silent
coverage loss, and the ratchet cannot see it (a SKIP is not a FAIL). That is how
this gate failed before — `coproc`, `jobs` and `trap` were skipped *because they
hung*, so CI stayed green while three fixtures went unmeasured. Nothing is skipped
today; all 86 run.

The authoritative release result is `bashy dag test-bash-gate`: it runs both
`BASH53_BASHPP=0` and `=1` through the sealed container, requiring 86/86 in
each mode. Each mode writes `bin/bash53-evidence-<mode>.json` (override with
`BASH53_EVIDENCE`). Set `BASH53_BASELINE` to previous evidence for the same
mode and fixture inventory to record NEW, RECOVERED, and UNCHANGED failures
by fixture name; any NEW failure fails even if the pass count is unchanged.
The sealed container bakes the
testee, this runner, and the pinned fixture corpus into one Linux image, then
runs non-root with an isolated tmpfs, no network, a read-only root, and a PTY.
That prevents host `/tmp`, locale, permission, and controlling-terminal state
from masquerading as shell regressions. Native `bashy dag test-bash` remains the
fast host-integration lane; it is useful diagnostics, but its result is not a
release verdict when the host cannot provide the fixture environment.

### Bash 5.3 fixtures (gitignored symlink)

`external/bash-5.3` is a **gitignored** Bash 5.3 fixture tree (a checkout or a
symlink into one). It is external GPL test data, so bashy never vendors it;
there are two hydration targets and they are NOT interchangeable:

- **`test-bash-data`** — what `bashy dag test-bash`, `test-bash-parallel` and
  `test-bash-list` actually require. It hard-codes no URL: name the source or it
  **fails loudly** rather than measuring nothing. An existing tree (git checkout
  or any directory with `tests/`) is accepted as-is.
- **`test-bash-fixtures`** — the pinned-tarball route (`tools/bash53fixtures`):
  SHA-256 verified, cached under the user cache directory, linked at
  `external/bash-5.3`. A custom `BASH_TESTS_DIR` is never downloaded.

```sh
BASH53_TESTDATA_REPO=https://github.com/qiangli/bash53-testdata \
  bashy dag test-bash            # clone on first use, --ff-only pull after
BASH53_TESTDATA_REF=<tag-or-sha> # pin the immutable Bash 5.3 ref
bashy dag test-bash-fixtures     # or hydrate from the SHA-256-pinned tarball
```

To provide a tree explicitly instead:

```sh
mkdir -p external
ln -s /path/to/bash-5.3 external/bash-5.3
```

`bashy dag test-bash-helpers` compiles the `recho`/`zecho` C helpers the suite
needs. Release binaries link no C; see [build evidence](docs/public-claims-evidence.md).

### Doc index

`docs/` holds the planning + status corpus; the index is **`docs/INDEX.md`**
(one entry per load-bearing doc — add yours there, not here). Where to start:
`docs/contracts.md`, `docs/command-atlas.md`, `suites.md` (root),
`docs/licensing-supply-chain-policy.md`, `docs/TODO.md` (the scoreboard).

## Skills

**`bashy` is the only installed skill** (Sprint 406). `skills/bashy/` is a
tier-2 **workplace** agentic skill — agent work and collaboration in the dhnt
execution-tiers vocabulary, where the userland is tier 1; the tier is its
purpose, and it runs from any execution environment (a weave workspace, a
container, a pod) — compiled into the `bashy` binary via the `//go:embed all:bashy` directive in
`skills/embed.go` (surfaced by `bashy skill`). It is brand-neutral and driven
by bashy's own tools, and its `SKILL.md` says plainly that it is all you need:
**every bashy command is a skill too**. `bashy <cmd> --help` renders the same
skill+MCP document a dedicated skill folder would (see
`internal/agentos/skillhelp.go`); list the surface with `bashy skill list` /
`bashy commands --agentic`, pick a format with `--format classic|mcp`.

A command whose help needs more than its own generated usage carries a
companion doc instead of a second top-level skill folder:
`skills/bashy/commands/<cmd>.md` (optional `skills/bashy/reference/<cmd>.md`,
and `skills/bashy/commands/<cmd>.dhnt` for a machine-checkable contract) —
still embedded through the one `bashy` folder. `--help --format skill` folds
that doc in ahead of the generated Usage/Commands/Flags sections
(`commandLongDoc` in skillhelp.go); the doc's own frontmatter+body is also
bridged back into the skill catalog under the command's name by
`commandDocSource` (internal/agentos/commanddocs.go), so `bashy skill show
conductor` / `bashy skill show sprint` / `bashy skill run force-agent-shell`
keep resolving exactly as if each still had its own folder. `conductor`,
`steward`, `supervisor`, `inbox`, `sprint`, `knowledge-transfer`, and
`force-agent-shell` all carry a doc this way today; `skills.CommandNames()`
and `bashy skill list` are the sources of truth for the set, not this prose.
`steward`/`conductor` have their own front-door case (`bashy steward`,
`bashy conductor`); `supervisor`/`knowledge-transfer`/`force-agent-shell` have
none — bare `bashy NAME` for those three falls through to the generic
`isSkillDocName` dispatcher (agentos.go), which is the same mechanism a
`skill show NAME` would hit.

**Record vs canonical.** `SKILL.md` is the on-disk canonical form of the
`bashy` skill — the de facto standard third-party harnesses read — and `bashy
skill show bashy` prints it byte-identical. `bashy skill show --yaml|--json`,
`add <file.yaml>|-`, and `export --yaml` project the same folder to and from
a `kind: skill` RECORD (a lossless bundle: frontmatter fields + files verbatim,
identity derived from the `skill.dhnt` canonical line, never from the YAML).
The record is for the catalog and the wire, never the authoring form. Edit a
skill with `skill set`/`edit` (copy-on-write into the local ring; embedded
skills are immutable), never by hand under `~/.config/bashy`. Design of
record: the umbrella's `docs/bashy-action-model.md`. Ecosystem-specific and internal
operational skills, including `go-repo-health`, live in the umbrella's
`skills/` overlay and are not compiled into the public binary.

`bashy skill run force-agent-shell` keeps working unchanged — attested check
that agentic CLIs route their shell commands through bashy (so the pure-Go
userland, the advisor, and OTel apply to everything an agent runs). Run as a
convergence gate before an unattended fleet run (exit 0 iff the contract
holds); wiring is `bashy install-agent <agent>` (`--check` to verify).

## Plans

Always save a copy of all implementation plans in `docs/`. Use a descriptive
filename (e.g. `docs/plan-feature-name.md`).

## Third-Party Libraries

Full policy: `docs/licensing-supply-chain-policy.md`. In brief:

- **Compiled-in / embedded / linked / vendored → permissive only**: MIT, BSD,
  Apache 2.0. No GPL/LGPL/MPL/SSPL/BSL/proprietary — nothing whose license could
  propagate. Record each in `THIRD_PARTY_LICENSES`.
- **Go core, no cgo in releases.** Every release builds with `CGO_ENABLED=0`.
  Inherited ignored signals come from the `tools/productgo` runtime overlay:
  a push-linkname accessor over `runtime.fwdSig`, read by
  `cmd/bashy/inherited_ignore_runtime.go` under the `bashy_runtime_snapshot`
  tag that only `scripts/go-product.sh` sets. This is separate from the test
  helpers and optional local `siglaunch` launcher. See
  [build evidence](docs/public-claims-evidence.md).
- **Runtime download + exec ≠ bundling**: tools bashy downloads and runs as
  separate processes (podman/ollama/gh/loom/act/…, and fetched test suites) are
  not bundled — separate programs on their own licenses, no propagation. Prefer
  permissive anyway.
- **Required + no permissive substitute → build from permissive source** via the
  self-provisioning toolchain (`bashy go`/`cmake`/`clang`), in CI or on demand —
  never ship a non-permissive prebuilt.
