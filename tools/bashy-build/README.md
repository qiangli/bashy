# The official build image

Every build and test of bashy, yoke, outpost and cloudbox runs in one image,
whether it runs on the dev box, the gate host or GitHub. When everything runs
in the same image, a failure is either in the code (the same everywhere) or in
the setup or platform (only one place differs). Builds never depend on what a
host shell happens to have installed.

- `Containerfile.base` packages the bashy shell and applets in a scratch image.
  The previous build image compiles that Bashy binary.
- `Containerfile` builds the Go toolchain from the
  prepared build context. There is no Python: the release glue is Go
  (`tools/release`, run through `scripts/go-tool.sh`).
- `image.lock` records the toolchain pins, source commits, Bashy payload
  checksum and the digests of the image, its base and its previous builder.
- `bashy dag image-run RUN_SRC=DIR RUN_CMD='COMMAND'`: the single entry point.
  It runs the command through `bashy oci` in the locked image, with Go caches
  in a named volume on the runner, so nothing is downloaded twice.
- `bashy dag roll VERSION=… SOURCES=…` (and `roll-seed`): builds the chain (on
  a gate runner, never the dev box).

## The drivers are dag.md targets

The self-build path is Bash# (` ```bsh `) targets in the repo's `dag.md`, run
by `bashy dag` from the checkout root. There is no script chain and no
`/bin/sh` in it:

| Target | What it does |
|---|---|
| `image-run` | run `RUN_CMD` in the locked image with `RUN_SRC` at /work |
| `roll` | the previous release builds `VERSION` from `SOURCES`; prints the lock values |
| `roll-seed` | package a released `BINARY` as the start of the chain |
| `dist` / `dist-image` | host side / in-image side of the release candidate build (`tools/release dist`) |
| `dist-plan` | print the dist plan; builds nothing |
| `receipt` | the local security receipt (`tools/release evidence collect`), in the image |
| `contained-gate` / `contained-gate-image` | host side / in-image side of the per-merge gate (see "Merge gate") |
| `merge-gate` | the poller that runs `contained-gate` on every merge to main |

`roll` is a chain of steps, each its own target: `roll-args`,
`roll-preflight`, `roll-payload`, `roll-rootfs`, `roll-toolchains`,
`roll-images`, `roll-smoke`, `roll-lock`. `receipt` is `receipt-frozen`,
`receipt-siblings`, `receipt-license`, `receipt-govulncheck`, then the
collector. A dry run prints the planned steps and starts nothing:

```sh
bashy dag --list                                        # every target
bashy dag --dry-run roll VERSION=v1.2.3 SOURCES=/src    # the 9 steps, in order
bashy dag --quiet roll VERSION=v1.2.3 SOURCES=/src > lock-values
```

The steps of one roll share a build context directory (`BASHY_BUILD_CTX`,
default `$TMPDIR/bashy-build-roll-VERSION`); `roll-args` recreates it and the
last step removes it, so a failed roll leaves it behind for diagnosis.

`run.sh SRC_DIR -- COMMAND` and `build.sh seed|roll …` remain as thin callers
of `image-run` and `roll-seed`/`roll` for the scripts that take a runner path
(`go.sh`, `fixedpoint-offline.sh`, the conformance lanes). `bashy dag` reports
every failure as status 1, so `image-run` writes the container's exit status
to `BASHY_BUILD_STATUS_FILE` and `run.sh` returns it. `scripts/dist.sh` and
`scripts/local-release-gate.sh` are gone: use `bashy dag dist` and
`bashy dag receipt`.

## Preflight

Build the repository's preflight tool while preparing the runner:

```sh
go build -o bin/bashy-build-preflight ./tools/bashy-build/preflight
```

`bashy dag roll` (its `roll-preflight` step) and the host side of
`bashy dag dist` run preflight before starting the release operation, in mode
`roll` and `dist` respectively, and fail closed if the preflight executable is missing or reports
any failure. Set `BASHY_BUILD_PREFLIGHT` when the executable is staged
elsewhere. Other contained lanes can opt in by setting
`BASHY_BUILD_PREFLIGHT_MODE` (for example, `gate` for
`fixedpoint-offline.sh --container`).

For an emergency only, `BASHY_BUILD_PREFLIGHT=off` bypasses the mandatory
check. The driver prints a warning naming the skipped lane so the exception is
visible in the release log; an empty value does not disable preflight.

Use the runner's scrubbed PATH with only Bashy and its pinned OCI engine.
Prepare the locked image and `BASHY_BUILD_CACHE_VOLUME` before running. The
cache needs the Go modules for the selected lane, including nested tools and
adapters. Dist also needs the pinned nFPM in the volume's `dist-tools` directory.
For a roll, provide `commits.txt` with full `<role>_commit` values for
`bashy`, `coreutils`, `sh` and `readline`. Provide the pinned Go source through
`BASHY_GO_SOURCE_TARBALL` or a `file://` mirror. Seed builds and SDK version transitions may also need
`BASHY_IMAGE_GO_TARBALL`. A normal roll bootstraps Go from the previous
locked image in a network-disabled stage, then repeats from clean source
and an empty cache with the first result as bootstrap. It compares the Go
executables and all installed host tools. The second tree carries
`GO-FIXED-POINT.sha256`, checked again by the image smoke. Only after a
successful roll should `go_built_from_source` be recorded in the lock with
the new image digest. Update `go_source_sha256` from the published source
archive checksum when changing the Go version.

Run the preflight independently with
`bin/bashy-build-preflight -mode roll -source /path/to/prepared/sources`.
It inventories command arguments with source locations (the Bash# bodies of
the dag.md targets above: the driving checkout's for the host, the
candidate's for the image) and collects
prerequisite, applet and smoke failures before returning a single status.
The smoke uses the locked local image with networking disabled and
read-only source and module mounts. The command atlas checks presence, and
the applet parsers validate the recorded options. Small fixtures exercise
tar, install, mktemp and Git. The previous image still has Zig and its
inventory reports it. The next image starts from the scratch base and
copies only the rebuilt Go toolchain. Record `image_c_compiler=none`
and remove the Zig pins only with that image's verified digest. Dist checks its release tools and the nested Bash command module. Its
in-image Go verifier uses `golang.org/x/mod/sumdb/dirhash.Hash1` and allows
only the two generated yoke runner files removed by `isolated_modcache` to
differ from the Go cache checksum.

The default free-space floor is 7 GiB per checked filesystem for a warm dist
runner and 10 GiB for roll and gate. Set `BASHY_BUILD_MIN_KIB` or pass
`-min-kib` to enforce the runner's measured requirement. A fresh dist has
used about 15 GiB of workspace, so size cold runners accordingly. For an
inventory-only report, add `-inventory`.

The local tests use fake engines and run with
`go test ./tools/bashy-build ./tools/bashy-build/preflight/...`.

## Merge gate

The bashy-only environment is exercised on every merge to main, on the gate
host, so a gap in it shows the day it lands and not at the next release
candidate. Two parts:

**`bashy dag contained-gate`** is the gate, run from the checkout under test.
Its exit status is the verdict. Steps, each announced as
`contained-gate: step NAME`:

| Step | Where | What |
|---|---|---|
| `warm` | image, network | `go mod download` for the candidate, its tool modules and the sibling sources; the pinned nFPM. `GATE_WARM=0` skips it |
| `preflight-build` | image, sealed | the candidate's own `tools/bashy-build/preflight`, for the host |
| `preflight` | host + image | the preflight in mode `dist`; a failure stops the gate here |
| `build`, `vet`, `test` | image, sealed | the static linux/amd64 bashy (`build-bashy-scratch`), `go vet` and the cheap tests |
| `image`, `airgap` | host | `bashy self image` on that binary, then every row of `docs/airgap-image.md` through `bashy podman` |

The engine is the podman bashy pins, with no PATH scrub for it: on Linux
`bashy podman` runs the pinned engine even when the host has its own, and the
preflight refuses `BASHY_OCI`, `BASHY_PODMAN_SYSTEM` or `CONTAINER_HOST`
naming another. The gate needs the dist source root: clean checkouts `bashy`,
`bash`, `outpost` and `yoke` side by side and `dist-inputs.json`.

**`bashy dag merge-gate`** is the poller (`tools/mergegate`). Every five
minutes it fetches `origin main` with bashy's native git. For each new
first-parent commit it lays out a fresh source root under its work root (the
commit, and the three siblings at the commits its `go.mod` pins), runs
`bashy dag contained-gate` there, and records the result. Gates never
overlap: one at a time in the process, and a lock file stops a second process
on the same work root. A new work root starts at the tip of main; after an
outage at most `-backlog` (10) commits are gated, newest kept.

Run it as a service (`tools/mergegate/merge-gate.service.yaml`), from a driver
checkout on the gate host:

```sh
bashy service add -f tools/mergegate/merge-gate.service.yaml
bashy service set merge-gate --set workdir=/srv/bashy-gate/driver
bashy service enable merge-gate
bashy dag merge-gate MERGE_GATE_ARGS=once             # one poll now
bashy dag merge-gate MERGE_GATE_ARGS='run -sha SHA'   # gate one commit again
```

The poller is the driver checkout's version: update that checkout to update
it. `BASHY_MERGE_GATE_STATUS_TOKEN_FILE` names a file holding a GitHub token
with commit-status write access; with it the verdict is posted on the commit
as the status `bashy/contained-gate` (`success`, `failure` with the step, or
`error`). Without it the poller logs that statuses are off and only the
ledger records the verdict.

### Reading the ledger

The work root (`BASHY_MERGE_GATE_ROOT`, default `~/.bashy/merge-gate`) holds:

| Path | Content |
|---|---|
| `ledger/<sha>.json` | one entry per gated commit, never removed |
| `logs/<sha>.log` | the gate's full output; the last `BASHY_MERGE_GATE_KEEP` (50) are kept |
| `runs/<sha>/src` | the source root of the last gate, kept only when it did not pass |
| `repos/` | the poller's clones of bashy and its siblings |

```sh
bashy dag --quiet merge-gate MERGE_GATE_ARGS=ledger   # one line per commit, oldest first
```

```json
{
  "sha": "8138480a…",
  "subject": "build: receipt reads the tree status through bashy git",
  "started": "2026-12-13T10:03:00Z",
  "finished": "2026-12-13T10:11:42Z",
  "verdict": "fail",
  "failing_step": "preflight",
  "detail": "exit status 1",
  "log": "/srv/bashy-gate/work/logs/8138480a….log",
  "status": "failure"
}
```

- `verdict` is `pass`, `fail` (the gate ran and said no), `error` (it could
  not run: a fetch, a pin that is not pushed, disk) or `running`. An entry
  left at `running` is an interrupted gate; the next poll gates that commit
  again. A commit with any other verdict is not gated again by itself: use
  `run -sha SHA` after fixing the host.
- `failing_step` is the last step the log announced: one of the gate's steps
  above, or the poller's own `checkout` (source root) and `gate` (the gate
  ended before its first step). Open `log` and search for
  `contained-gate: step <failing_step>`; the cause follows it. A preflight
  failure lists every `FAIL` line before `preflight: N failure(s)`.
- `status` is the commit status that was posted, `off`, or `not posted: …`
  with the reason. A post that fails never changes the verdict.

The tests use fake remotes, a fake engine and an HTTP test server:
`GOWORK=off go -C tools/mergegate test ./...` and
`go test ./tools/bashy-build/...`.

## Rolling chain

The previous release builds the next one. `bashy dag roll VERSION=vN SOURCES=DIR`
compiles vN's bashy inside the locked vN-1 image (one static file, the release
shape), packages it as `bashy-base:vN`, builds `bashy-build:vN` on top, smoke
tests it and prints the lock values to commit. It refuses to roll unless the
lock names an image digest, so no version is skipped and nothing is built with
an unrelated toolchain.

If vN-1 cannot build vN, only the bugs that block that build are fixed, in
vN's sources, never in the old release; other bugs follow the normal process.
Then vN is rolled again inside its own image. That self-built vN is the real
result and is what the lock names for vN's gates.

## Self-hosting is a hard release gate

A release that cannot build itself is not released: a user who downloads vN
must be able to rebuild vN with it.

1. vN-1 builds vN (`roll vN`, lock at vN-1).
2. vN builds vN (`roll vN` again, lock at the vN from step 1). This is the gate.
3. If step 2 fails, even when vN does not produce a working bashy at all,
   vN-1 stays the builder: fix the build-blocking bug in vN's sources, let
   vN-1 build the patched vN, then let the patched vN try to build vN.
   Repeat until vN builds itself. vN-1 is never modified; only vN changes.
   Use a candidate lock (`BASHY_BUILD_LOCK=...`) for these iterations and
   commit the lock only for the final self-built vN.
4. Fixed point: the vN built by vN builds vN once more, and the two
   vN-built binaries must be byte-identical (`bashy_sha256` equal). A
   difference is a reproducibility bug and blocks the release.

The chain starts at the released v1.0.0-rc.35 binary, packaged as it shipped
with `bashy dag roll-seed VERSION=v1.0.0-rc.35 BINARY=FILE` (its SHA-256 is in the lock). Earlier
releases are not rebuilt.

## Rules

- If bashy itself fails inside this image, that is a P0: fix bashy first.
- A failure off-image (a bare host shell, a different runner setup) is a venue
  issue: fix the venue, not the code (docs in the umbrella's
  `docs/release-failure-ledger.md`).
- Gate scripts refuse to run without `BASHY_BUILD_IMAGE` (set by the image),
  except with an explicit, logged override for diagnosis.

### Native Linux self-build (opt-in)

This experiment only builds the static Linux amd64 Bashy artifact. The
existing contained gate, distribution, and image smoke remain mandatory.
Run it on a dedicated rootless Linux amd64 gate account with user namespaces,
PID-only procfs, seccomp and close_range. Stage the trusted helper during
preload using the pinned Go toolchain in the existing build environment.

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOWORK=off go build -trimpath -o /out/native-build ./tools/bashy-build/native
/out/native-build -measure-sdk /usr/local/go
```

Retain that digest with the trusted preload record. Supply the exact SDK
tree and immutable expanded module cache, including releaseeligibility.
Use a standalone, clean candidate checkout with its own Git metadata and
a new output path on an executable filesystem outside the inputs. The
staged runner and driver checkout must be trusted. Do not expose mutable
shared checkouts, secrets or unrelated data as inputs. Use the gate's CPU,
memory, process and disk quotas. The helper additionally polls a 10 GiB
free-space floor and limits execution to 30 minutes.

```sh
bashy dag native-build NATIVE_RUNNER="$runner" NATIVE_SOURCE="$checkout" \
  NATIVE_BASHY="$locked_bashy" NATIVE_GO="$sdk" NATIVE_GO_SHA256="$sdk_digest" \
  NATIVE_MODULES="$modules" NATIVE_OUT="$output" COMMIT="$commit"
```

The runner creates fresh user, PID, network, mount, IPC, cgroup and UTS
namespaces. It pivots into a new root with read-only input mounts, private
scratch, PID-only procfs, null and urandom. It blocks privilege gain, sockets,
nested namespaces and mount changes before executing Bashy. The only output
published after success is the executable and its reported digest. A missing
kernel capability fails the run. There is no fallback to a host build.

Before adopting this lane, compare its artifact digest with the contained
gate for the same commit, bootstrap, SDK and build ID. Also exercise denied
network and input writes, missing modules, an interrupted build and child
cleanup on that host. No substitution for the engine gate is automatic.
