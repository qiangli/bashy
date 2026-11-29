---
name: release-pins
description: Inspect the source pins linked into Bashy and verify that Bashy and its pinned ycode agree on the shared sibling modules.
compatibility: Linux gate host with Git, Go 1.27.4, Python 3 and bashy. Source and build may fetch pinned dependencies. The assertions run offline with warmed Go caches.
metadata:
  type: shapeware
  shapeware: "0.1"
  version: "0.1.0"
  implementation: "https://github.com/qiangli/bashy.git"
  reference-commit: "705fadb1a14128676cd91fd6184ea3a268a887db"
  requires: "has=bashy"
---
# release-pins

Type: shapeware (v0.1)

[CONTRACT.md](CONTRACT.md) defines the source pin reports and the sibling pin
check. [features.yaml](features.yaml) maps those behaviors to acceptance lines.

Run the targets in [dag.md](dag.md) with `bashy dag -f dag.md TARGET` from this
folder. `source` uses the enclosing Bashy checkout or clones the reference
commit when this folder stands alone. On the Linux gate host, run `source`,
`build`, and `check`, then `test`, `cert`, `mutate`, and `alone` with
`$PWD/.shapeware/bin` on PATH. For an interactive pin report, use
`bashy dag -f dag.md run ARGS='src show agent'`.

The reference uses the in-process `bashy src` front door and the
lifted-surface `session gotest` launcher. The sibling check reads the Go
module graph with `GOWORK=off` and resolves ycode's `go.mod` from the Go module
cache. The [release rule](../../docs/release-roadmap-and-versioning.md#lockstep-core--sibling-release-rule)
explains the pin update order.

## Known issues

None.
