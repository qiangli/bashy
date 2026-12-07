---
id: a4b9d464ac09
kind: bug
title: 'community 2: starter sentences in an empty home: measure time and download, find the cause, set a budget'
seq: 3422
status: done
priority: p1
created: 2026-12-07T12:46:36.656986Z
weave: 59
assignee: claude-fable5.2
sprint: 808
sprint_id: 9aa3e2b0-dc9c-5f8b-9af0-b7aa785e6f86
sprint_title: 'Community foundations: measured reputation, cheap entry, lasting identity, and the first outside contribution'
closed: 2026-12-07T23:33:59.404972Z
closed_by: claude-fable5.2
---

Requirement 7 (cheap entry). Covers bashy todo 7100d31b: in Sprint 807 a first command in an empty home fetched the release source (120 MB) and Go modules and build cache (over 3 GB) with a dev build. Root cause first: which command triggers the fetch and the compile, and whether a release build does the same; classify product, test or environment. Then state a budget for the ten starter sentences (seconds and bytes) in an empty home with a release build, and a test or gate lane that fails when it is exceeded. Fix where the cause lives. Venue: a test host, not the dev box, for the release-build measurement.

## Relation to Sprints 801, 803 and 804 (review of 2026-12-07)

Boundary: this story is bashy's own starter commands in an empty home. A person's assistant being set up (install-agent --all in a fresh home) is Sprint 801 stories M3 (77268b53b1d9) and G3 (85bfbf8fd13d); both now carry the caution to keep the Go cache settings in an isolated home, and both will show the same download if they do not. A finding here should be posted on those two stories.

## Source trace for the Sprint 807 report

With only the executable, no registrations, slots, checkout or adapter cache, the first A3 (`kb search`), A4 (`inbox`), T2 (`mb send`) or L1 (`kb retro`) can initiate the source clone. In the published order A3 is first. One shared home needs only one successful clone. Search and retro also share the same kb executable. The report gives cumulative sizes, so it cannot assign each byte to an invocation.

* **Product, source resolution.** In `internal/agentos/agentos.go` those four invocations call `runCommandAdapter` for yoke/kb, yoke/inbox or yoke/mb. In `adapter_dispatch.go` an active shape slot wins. Otherwise `resolveAdapterScript` checks an explicit adapter root, the home source pin, then discoverable checkout roots. With none, `embeddedAdapterBuildsGo` recognizes the Go-module assignment in the embedded wrapper and calls `adapterSourceFetch` before the wrapper can inspect its binary cache.
* **Product, compilation.** The corresponding `yoke/<entry>/<entry>.bsh` and its `internal/agentos/adapterembed` copy execute a cached adapter when fresh, or build the Go package beside the wrapper with `GOWORK=off`. An available checkout therefore avoids the clone but can still require compilation. The embed contains wrappers and selected Go-fence metadata, not the standalone Go packages or their compiled executables. A prebuilt active slot skips both operations. A prebuilt executable in the wrapper cache alone skips a fresh build but does not short-circuit source resolution.
* **Product, help.** F2 inherits the implementation of COMMAND. Classic root help for kb, inbox, mb or meet reaches the same adapter before it parses help. Skill/script root help captures a classic-help subprocess (`internal/agentos/skillhelp.go`). Native commands have native help. The reported `meet consult --help` is nested help and goes directly to yoke/meet, which also builds on a cold cache.
* **Other starters.** A1 inspect, D3 claim and P1 approve use linked handlers. W1 todo uses `store_dispatch.go` and a wrapper marked `bashy-inproc-fallback`. On a binary-only install it can materialize that script and re-enter the linked todo command without cloning or compiling. In a discoverable checkout the same wrapper can build todo. B1 uses the embedded shell script in `examples/self-heal`. Its check reports a missing source tree and its fix fetches it. Check also invokes self update, install-agent discovery and, when outpost is installed, outpost check.
* **Release versus dev.** The wrapper test has no release-version branch. In yoke's `pkg/src/{commit,fetch}.go`, the VCS revision (overridable with BASHY_SRC_COMMIT) selects the checkout. An unstamped dev executable without an override refuses the clone. A VCS-stamped dev executable can fetch just like a release. For an existing stale pin, `src_refresh.go` additionally checks whether updating a clean checkout is permitted. Independently, `self_update.go` skips automatic release checks on dev builds. An eligible release with default fetch mode can start a detached latest-release check and download an update. B1 can query release metadata directly on a cold update state. Neither is the adapter source clone.
* **Environment and test.** Go's default module and build-cache paths followed the temporary HOME, accounting for the observed 1.8 GB and 1.6 GB. An unseeded newcomer really pays that cost. The Sprint 807 test also discarded reusable host caches and ran several sentences in one home. The sentence exam supplies BASHY_ADAPTERS_ROOT and BASHY_ADAPTER_CACHE for functional testing. Its sandboxEnv returns an explicit environment list without GOMODCACHE or GOCACHE, so a stale or absent adapter still needs those two variables explicitly pinned in a disk-limited experiment.

## Cold-entry acceptance budgets

These are release targets for one invocation per empty home, from a local scratch project outside any bashy checkout, with a short task, title, question or message. Count peak logical bytes of regular files under HOME including hidden caches and child processes. Include startup and any detached work. Each command should answer within five seconds on the test host. The caps allow small local records or script extraction. They are acceptance thresholds, not measurements.

| Sentence | Maximum bytes | Network permitted | Local work covered |
|---|---:|---|---|
| A1 inspect context | 65,536 | No | Discover local capabilities and identity |
| A3 kb search | 65,536 | No | Search an empty local store |
| A4 inbox | 262,144 | No | Read local sources and record reader bookkeeping |
| F2 COMMAND --help | 65,536 | No | Render help locally, including for a Go-backed command |
| W1 todo add --no-sprint | 262,144 | No | Extract the wrapper and persist one task |
| T2 mb send | 262,144 | No for a local agent | Append one message and its identity metadata |
| D3 claim | 65,536 | No | Record a local project hold |
| P1 approve request | 65,536 | No | Record a pending question and two choices |
| B1 self heal check | 262,144 | No | Extract diagnostic scripts and report local state |
| L1 kb retro | 65,536 | No | Review local knowledge and its bookkeeping |

T2 with an explicitly remote address can use the requested transport. The cold-entry case uses a local recipient. For each writer verify its record, and for readers verify the expected reply, including useful empty-state or missing-identity diagnostics. A fast failure to resolve an adapter is a failure. A release-host run should observe network attempts as well as disk growth with default update settings. A warmed adapter cache, BASHY_OFFLINE dispatch shortcut or disabled update reminder can hide a default-path violation.

## Product options and stopping point

Deferring the clone until a wrapper needs to build helps a host with a cached binary. Every cold adapter in A3, A4, T2 and L1 still needs an implementation on a genuinely empty host. Running the embedded launcher first merely moves the error to Go's missing package. Treating all help as atlas text would also drop command-owned flags and nested help.

1. Preserve standalone dispatch and provide verified, release-matched executables for the starter adapters at installation. Resolve these before attempting a source fetch, preserving explicit roots and shaped slots. This needs packaging and version selection on each supported platform.
2. Provide linked cold-install fallbacks for the starter operations, following todo's precedent. Establish parity with yoke/kb's extended command tree and exit codes, inbox's identity and reader state, and mb's audience resolution, claim errors and remote-mail wiring before changing dispatch. Checking for a Go tool or returning an empty success would mask missing functionality.
3. For F2, generate help from each owning command at release build time, or use an equivalent linked command when available. Cover both classic help and the skill text composed from it. A release test should also account for the default update policy and B1's optional outpost release probes.

No single resolver edit supplies the missing executable on a cold installation. Choosing between shipping platform binaries and maintaining linked command parity changes the release contract. Stop here pending that choice. The ten-row network-denied regression and timings on a clean release host remain outstanding.

## Owner decision, 2026-12-07

Option 2: build the starter operations into bashy, as linked fallbacks, following the todo precedent. The owner's limit: a rod, not a fish. Only the minimum the starter sentences need is linked (kb search and retro, inbox read, mb send to a local agent, and their help); every other subcommand keeps today's path. No prebuilt executables are shipped per release.

## Worker brief (manager, 2026-12-07)

Build option 2, minimum only.

1. Read first: `internal/agentos/store_dispatch.go` and its test (the todo precedent, marker `# bashy-inproc-fallback`), `adapter_dispatch.go` (`resolveAdapterScript`, `embeddedAdapterBuildsGo`, `adapterSourceFetch`), and the yoke packages behind kb, inbox and mb that bashy's go.mod already requires.
2. With no shape slot, explicit adapter root, source pin, checkout or adapter cache, these must answer in process with no clone, no compile and no network: `kb search QUERY`, `kb retro`, `inbox` (read), `mb send` to a local agent, and `--help` of kb, inbox and mb. Call the same yoke package code the standalone commands call; do not write a second implementation and do not return an empty success. A subcommand outside this list keeps today's path unchanged, and so does every case where a slot, root, pin, checkout or cache exists.
3. Run 57 found: unified inbox lives in this repository as package main (`yoke/inbox`); kb search and retro already have importable handlers; mb has an importable core, with fleet identity, audience resolution and claim diagnostics wired by its standalone executable. These are all inside the bashy repository, so do the work here: move the inbox command and its wiring into an importable package with an exported entry point that keeps its output and exit codes, have the standalone executable call it, and do the same for the mb wiring the local send needs. Stop only if a change is needed in the separate pinned yoke module (github.com/qiangli/yoke); then report the smallest change there. Do not copy code.
4. Add one regression test with ten rows, one per starter sentence in the budget table above: each runs in its own empty temp HOME, from a scratch directory outside any checkout, with the network denied (a proxy variable pointing at a closed local port, `GOFLAGS=-mod=mod` not set, `GOPROXY=off`), and fails when the regular files under HOME exceed the row's byte cap or when the reply is not the expected one. Rows that today's code already satisfies still get a row.
5. Rules: Go only; temp homes only, never the real home; pin `GOMODCACHE` and `GOCACHE` to the host's existing caches in tests so nothing is downloaded; run only the tests you add or touch plus `go build -o /dev/null ./cmd/bashy` and `go vet ./internal/agentos`; no full suites; never pass `--allow-metered`; no model calls; no host names, logins, addresses or home paths in any file; every new error names the cause and the next command. If embedded copies change, run `go generate ./internal/agentos/adapterembed`.
6. Report: what each of the ten rows measured (bytes, seconds), what is still not covered, and anything in the story's source trace that turned out wrong.
