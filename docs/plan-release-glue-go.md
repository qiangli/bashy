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
| `scripts/dist.py` | `scripts/go-tool.sh release dist` (called by `scripts/dist.sh`) |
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
   preflight and publish jobs gain `actions/setup-go`.

Out of scope (separate scripts, not glue snippets): `release-signing-status.py`,
`verify-release-remote-assets.py`, `generate-install-channels.py`.
