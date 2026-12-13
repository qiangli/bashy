# Plan: the release path's Python glue becomes one Go tool

Sprint 850 (The Independence Day), story ID.3. The languages rule says new code
is Go; the release path still ran Python for the local dist builder/packager,
the local security receipt, and several heredocs. This ports them to
`tools/release`, a separate Go module (stdlib plus `golang.org/x/sys` for
`lutimes`) run through `scripts/go-tool.sh`, which caches the build under
`bin/.tools/`.

## What moved

| Was | Now |
|---|---|
| `scripts/dist.py` | `scripts/go-tool.sh release dist` (called by the dag.md target `dist-image`; was `scripts/dist.sh`) |
| `scripts/dist_package.py` | `tools/release/distpkg.go` (the `Package` step of `dist`) |
| `scripts/local-release-evidence.py collect\|verify` | `scripts/go-tool.sh release evidence collect\|verify` |
| `verify-release-asset-set.sh` `PY_ARCHIVES` heredoc | `scripts/go-tool.sh release verify-archives DIR` |
| `sign-darwin-release.sh` `PY_NOTARY` heredoc | `scripts/go-tool.sh release notary-status FILE` |
| `build-host-release.sh` manifest heredoc | `scripts/go-tool.sh release host-manifest PATH SHA ARCH DIGEST` |
| `release.yml` draft heredoc | `scripts/go-tool.sh release draft-check DRAFT.json COMMIT` |
| `register-product-release.sh` `python3 -c` | `jq -r '.sha // ""'` (the script already uses jq) |
| `scripts/test-dist.py` | `tools/release/dist_test.go` |
| `scripts/test-release-packages.py` (Linux package contract) | `tools/release/packages_test.go` |
| `scripts/test-local-release-evidence.py` | `tools/release/evidence_test.go`, `preflight_test.go` |

## Byte compatibility

Outputs that are checked or hashed are byte-for-byte what Python wrote:
`release-assets.json`, `build-state.json`, `failure.json`, the nFPM configs,
`--plan`, `checksums.txt`, the `.sha256` sidecars, `otel-blob-NOTICE.txt`, the
host asset manifest, and the receipt (including the canonical
`module_graphs_sha256` input). `tools/release/pyjson.go` reproduces
`json.dumps`: insertion-ordered objects, `ensure_ascii`, float `repr`, the
`indent=2` and `(',', ':')` layouts, and int/float preserved from input.

Verified during the port, against the Python originals on the same inputs:

- 300 random JSON documents x 3 layouts: identical.
- `package()` vs `Package()` on the test fixture: identical asset names,
  layouts, nFPM configs, sidecars, NOTICE, checksum order and file modes; tar
  members carry the same PAX `mtime` header and owner, gzip the same FNAME.
- Receipt collect on one fixture (nested modules, replace, pruned module,
  dist manifest with a float and non-ASCII): identical apart from
  `generated_at`; each implementation verifies the other's receipt.
- `--plan`: identical.

Archive bytes themselves differ (zlib vs Go deflate, timestamps); they did
between any two Python runs too, and only their names and digests are bound.

## Sequencing

1. Add `tools/release` and the Go tests; the Python stays and is unchanged
   (rc.52 runs it).
2. Switch the callers, delete the Python and its tests, and point the
   remaining text-contract tests at the Go sources. The release workflow's
   preflight and publish jobs gain `actions/setup-go`; push CI (`test.yml`,
   Linux leg) now runs `GOWORK=off go -C tools/release test ./...` — the
   Python dist/receipt tests were never in CI.

Follow-ups owned elsewhere: the release runbook, and the `dist-*`
work-directory leak (todo fd1384e7e94e), now in `tools/release/dist.go`.

## Redo on main 1330cf6f (2026-12-12)

The first port was cut before main changed the Python it replaced. The redo
carries the current behaviour:

- **VCS stamp.** `VCSStamped` (bashy, bash, outpost): a target's build copy is
  a tree copy of the pinned checkout, `.git` included for those three (yoke's
  stays behind), every file's mtime pinned to the commit time. `Members`
  requires `vcs.revision == expected` and `vcs.modified == false`
  (`TestRequiresGoVCSStamp`); `buildSettings` reads the tab-separated
  `go version -m` listing.
- **Git shim.** `InstallGitShim` puts a bashy-served `git` first on the build
  PATH (`BASHY_GIT_SHIM_PATH` holds the PATH the shim itself runs with) and
  answers Go's two VCS queries (`TestGitShimAnswersGoVCSQueries`).
- **SPA.** No `-spa-fresh` step; on Linux the SPA smoke runs the scratch
  build (`BASHY_SPA_SMOKE_BINARY`). Darwin signing runs under bashy.
- **Receipt.** `collect` uses `bashy git`; the preflight tests pin the release
  runner's host bash and git (`TestPreflightUsesHostToolsDespiteAgentShellShims`).

## The build image has no Python

`tools/bashy-build` no longer pins, fetches, unpacks or probes a standalone
Python (`Containerfile`, `build.sh`, `image.lock`, the preflight's toolchain
check). The contained preflight inventories the Go driver instead of
`scripts/dist*.py`: `inventory.goSource` resolves the argv of `d.Run`,
`opt.Run`, `output` and `exec.Command` in `tools/release/dist*.go` and parses
the git shim as shell; the nFPM pin is read from `NfpmVersion`; dist mode
also checks that `tools/release` resolves and verifies from the preloaded
module cache. The `image`/`image_digest` lines still name the image built
before this change (it contains Python; nothing uses it); the next
`bashy dag roll` produces the first image without it.

Out of scope (separate scripts, not glue snippets): `release-signing-status.py`,
`verify-release-remote-assets.py`, `generate-install-channels.py`.
