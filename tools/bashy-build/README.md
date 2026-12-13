# The official build image

Every build and test of bashy, yoke, outpost and cloudbox runs in one image,
whether it runs on the dev box, the gate host or GitHub. When everything runs
in the same image, a failure is either in the code (the same everywhere) or in
the setup or platform (only one place differs). Builds never depend on what a
host shell happens to have installed.

- `Containerfile.base` packages the bashy shell and applets in a scratch image.
  The previous build image compiles that Bashy binary.
- `Containerfile` adds checksum-locked Go and Zig toolchains from the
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
`bashy`, `coreutils`, `sh` and `readline`. Provide the Go and Zig
archives through `BASHY_IMAGE_GO_TARBALL` and
`BASHY_ZIG_TARBALL` or the corresponding `file://` download mirrors.

Run the preflight independently with
`bin/bashy-build-preflight -mode roll -source /path/to/prepared/sources`.
It inventories command arguments with source locations (the Bash# bodies of
the dag.md targets above: the driving checkout's for the host, the
candidate's for the image) and collects
prerequisite, applet and smoke failures before returning a single status.
The smoke uses the locked local image with networking disabled and
read-only source and module mounts. The command atlas checks presence, and
the applet parsers validate the recorded options. Small fixtures exercise
tar, install, mktemp, Git and C linking. Zig writes to disposable scratch
space. Dist checks its release tools and the nested Bash command module. Its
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
