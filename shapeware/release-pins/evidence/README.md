# Release pins evidence

Sprint 749 M4, November 29, 2026. Linux amd64 lane 2, Go 1.27.4.
Go builds and tests used `GOWORK=off` with `GOFLAGS` unset.

| Release order | Commit |
|---|---|
| Bashy with the new yoke pins | `39fa0a34b0c4c964ef989b8c48a4a6760701f297` |
| ycode with those Bashy and shared sibling pins | `c9f1007bb0397fe6b97bc1233ca9573d21224262` |
| Bashy with the ycode and genie pins and their tests | `705fadb1a14128676cd91fd6184ea3a268a887db` |
| Release-pins 0.1.0 spec | `a660dbb8ee65877ea310c68d913c4f24a39fea86` |

| Gate | Result | Wall |
|---|---|---:|
| `source` | PASS | 14 s |
| `build` | PASS | 43 s |
| `check` | PASS, all five indexed surfaces | 2 s |
| `test` | 5/5 assertions | 22 s |
| `cert` | PASS, 3 runs, `noisy == []` | 85 s |
| `mutate` | 10/10 mutants killed | 230 s |
| `alone` | PASS, fresh GitHub checkout and 5/5 assertions | 48 s |

The standalone run resolved the implementation commit in the table.
The [offline probe](sibling-offline.log) ran
`session gotest . TestSiblingPinsAgree` in a network namespace with no
external interfaces and printed `PASS TestSiblingPinsAgree` in 0.49 s.
The [negative control](step3-sibling-tests.log) passed by rejecting a
synthetic ycode module with an older Bash# pin.

## Regression and module locks

- ycode `go build ./...` passed. The [short suite comparison](ycode-regression.log)
  found zero new test or package failures against `38cece780eab`. The candidate's
  only failure was the existing `TestHarnessStreamWaitsForAppendNotifications`.
- Bashy's root and `cmd/bashy` suites passed. The root contains the two new
  pin tests. At `43dbbd1d` the root had no Go files and the CLI suite passed.
- The [Bashy regression comparison](bashy-regression.log) found zero new
  failures against `43dbbd1d`. Both full `internal/agentos` runs recorded
  2,119 passes and 12 skips by test and subtest action.
- Bashy root `go mod tidy` completed, and `go mod tidy -diff` passed in
  `custom`, `optional`, `toolchain` and `yoke`.
- [Module drift](mod-drift.log) passed for the seven requested modules. Its
  only cycle edge is ycode pinning the preliminary Bashy commit as required
  by the release order. The read-only drift command used a scratch
  `go.work` manifest.
- The umbrella and the delivery files passed `scrub-gate.sh --all`.
  The whole-submodule scrub reports matched their baselines. Paths in the
  release evidence use `<implementation>`, `<scratch>` and `<home>`.

The workspace-only `TestPilotCatalogDispatchE2E` ran in the first candidate
suite because the scratch drift manifest was visible. The final comparison
ran with the same standalone setup for both revisions. Focused probes on both
revisions confirmed that the test skips under that setup.
