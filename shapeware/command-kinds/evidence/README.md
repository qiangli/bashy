# Evidence (Sprint 746 U2)

These gates ran on the Windows test host's Linux lane on 2026-11-28, through
the standard dag targets: `bashy dag -f dag.md source|build|test|cert|mutate|alone`,
plus `bashy conform spec check .`. The reference bashy was built from the
certified commit (`reference-commit` in SKILL.md). The run was on the
integrated branch tip 2a2209ba. The contract has 22 assertions: C-01..C-10 lift
the invariant class, and K-01..K-12 cover the util/tool kind.

| Target | Result | Wall |
|---|---|---|
| `source`, `build` | ok | 5 s |
| `conform spec check .` | clean | <1 s |
| `test` | 22/22 PASS (`test-gate.log`) | 19 s |
| `cert` | PASS, 3 runs, none noisy (`command-kinds-cert.json`, contract sha256 `5e0d6453…` = this CONTRACT.md) | 71 s |
| `mutate` | strength 94/94 (`command-kinds-mutate.log`) | 1710 s |
| `alone` | lone copy: source → build → test PASS (`alone-gate.log`) | 36 s |

The lift round ran at bashy 5e983886, before the feature was built: test 10/10,
cert PASS, mutate 56/56, alone PASS.

Two results are pre-existing and were not caused by this surface:
- `bashy --bashsharp shapeware/index.bsh check` fails on every surface because
  a bare `conform` has no `spec` subcommand (bashy todo `7dd90046`). The surface's
  own lint above is clean.
- `mutate` took 28 min. Every mutant reruns the whole contract, and that
  includes the cited go test (K-12). The generic fix is conform todo `1fe89580`.

`dag: effect cap` lines in the logs are warnings only. Paths in the logs are
replaced by `<implementation>`, `<scratch>` and `<home>`.
