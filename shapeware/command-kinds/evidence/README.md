# Evidence (Sprint 749 M1)

Linux amd64 lane 1, Go 1.27.4, 2026-11-29. Go builds and tests ran with
`GOWORK=off` and an unset `GOFLAGS`. The candidate pins resolve to published
modules. The five core verbs are `agent`, `model`, `tool`, `commands` and
`help`. The binary reported `skill` for each of the ten reclassified verbs
and printed its version through `--version`.

The `command-kinds` 0.4.0 gates ran from spec commit
`1f40cc7e97939e324215b29a14fb666b0db72304`. Standalone source resolved the
implementation commit `24581dc265dd4c369386b85e1ebff35322b3386b`, which links
yoke `186e006ad90c70fb008a24e5a985e1074ded1994`. All 23 assertions
(`C-01`–`C-10`, `K-01`–`K-12`, `B-01`) retain their original definitions.

| Target | Result | Wall |
|---|---|---:|
| `source` | PASS | 31 s |
| `build` | PASS | 27 s |
| `conform spec check .` | PASS | <1 s |
| `test` | 23/23 PASS | 38 s |
| `cert` | PASS, 3 reference runs, zero noisy assertions | 155 s |
| `mutate` | 96/96 mutants killed | 3750 s |
| `alone` | Source, build, and 23/23 assertions PASS | 55 s |

The cert report records the contract SHA-256
`35f30626c5d128a4153e3baabc870efd9ac9beb5be8d3030958b13f4ba4f3aff`.
The first contract run timed out at its two Go-backed assertions during
concurrent builds. A retry passed 23/23 but certification found one
intermittent K-12 timeout during concurrent regressions. The recorded test,
certification, mutation and standalone runs used the same builds and
assertions after the full suites had finished.

## Regression

- Bashy `internal/agentos` passed 2115 tests and subtests, and `cmd/bashy`
  passed 250. Both had zero regressions by test name against
  `41d2d05c685b3bde7529a8f861bf16336685c5d8` on the same lane. The
  comparison normalized random temp directories and loopback ports in
  subtest names. `TestServiceMonitorReapsOrphansAsSubreaper` failed once on
  baseline and passed five isolated repeats at each revision and the final
  candidate full run.
- B-01, `TestCommandKind*`, `TestAtlasView*`,
  `TestSrcPinsMatchLinkedModules` and the corrected
  `TestFeaturedSectionsJSONAndCommandClass` passed (10/10). The nested `yoke`,
  `custom`, `optional` and `toolchain` modules built. The
  `CGO_ENABLED=0` amd64 cross-build passed on Linux, macOS and Windows.
- Yoke `pkg/core/...` passed 25 tests, `pkg/src` passed 86, and
  `pkg/fleet` passed 1039. The test-only tip
  `f2b81755997dd292293bc932d87e897db3180920` updates two `dag` source-report
  fixtures to expect `skill`. The runtime pins use its parent. The only
  atlas failure on both baseline and candidate was
  `TestCensusCoversEveryPackage` for `pkg/offer` and `pkg/sharedfiles`
  (umbrella todo `5f0279c455c0`).
- `core-boundary-negative.log` records M0a's historical negative control.
  M1 reran B-01 against its published pins.

## Undo

Revert the Bashy evidence, spec and implementation commits in that order,
then revert the yoke M1 changes. Revert the umbrella gitlink bump when
restoring the previous candidate pair.

The gate logs use `<implementation>`, `<scratch>` and `<home>` in place of
local paths.
