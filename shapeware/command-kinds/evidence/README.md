# Evidence (Sprint 749 M0a: core-module-boundary)

These gates ran on the Windows test host's Linux lane on 2026-11-28, through
the standard dag targets: `bashy dag -f dag.md source|build|test|cert|mutate|alone`,
plus `bashy conform spec check .`. The reference bashy was built from the
candidate (`reference-commit` in SKILL.md, 26e715ba) with yoke 9a8cf9c7, on the
branch tip 4715e28d (the spec change). The contract has 23 assertions:
C-01..C-10 lift the invariant class, K-01..K-12 cover the util/tool kind, and
B-01 pins the core module boundary.

| Target | Result | Wall |
|---|---|---|
| `source`, `build` | ok | 19 s |
| `conform spec check .` | clean | <1 s |
| `test` | 23/23 PASS (`test-gate.log`) | 34 s |
| `cert` | PASS, 3 runs, none noisy (`command-kinds-cert.json`, contract sha256 `c1820a7b…` = this CONTRACT.md) | 133 s |
| `mutate` | strength 96/96 (`command-kinds-mutate.log`) | 3309 s |
| `alone` | lone copy: source → build → test PASS (`alone-gate.log`) | 52 s |

## The boundary itself (B-01)

- **Negative**: a forbidden import (`github.com/google/uuid`) added to a clone
  of `yoke/pkg/core` makes `TestCoreModuleWithinBashSharpGraph` fail and name
  the module (`core-boundary-negative.log`).
- **Cache**: with bashy building against a yoke clone, two non-essential changes
  recompiled nothing in the core:
  - touching an optional package (`pkg/fleet/types.go`): core 0 compiles,
    control `pkg/src` 1;
  - bumping a module the core does not link (`github.com/ProtonMail/go-crypto`
    v1.4.1 → v1.5.2, linked by `pkg/fleet`): core 0 compiles, control
    `pkg/fleet` 54.

  A first try at the second probe downgraded `google/uuid` below yoke's own
  requirement, and its control showed 0 compiles. That probe proved nothing; the
  upgrade above replaced it.
- **Builds**: `go vet` and `go build` on yoke `pkg/core` and `pkg/src`; bashy
  `cmd/bashy` for linux, darwin and windows (CGO off); the nested `yoke`,
  `custom`, `optional` and `toolchain` modules build at the new pins.

## Regression

- bashy `internal/agentos`: 2114 tests pass, none fail. `cmd/bashy`: ok.
- yoke `pkg/src`, `pkg/fleet`: ok.
- yoke `pkg/atlas` fails `TestCensusCoversEveryPackage` on `pkg/offer` and
  `pkg/sharedfiles`. The same failure occurs at yoke 04f13f6d, before this
  change, so it is pre-existing (umbrella todo `5f0279c455c0`). `pkg/core` has
  its census entry.

## Undo

The spec change and its candidate are approved and undone as one unit:
revert the bashy commits (spec change, then candidate, then the `tbd` entry),
then revert yoke 9a8cf9c7, which restores the definitions inside `pkg/src`.
No data or record format changed.

`dag: effect cap` lines in the logs are warnings only. Paths in the logs are
replaced by `<implementation>`, `<scratch>` and `<home>`.
