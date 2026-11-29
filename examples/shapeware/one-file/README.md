# One-file shapeware

A shapeware app can start as one Bash# file. Its spec parts are fences named
by alias, and the code after them is the script face:

| Fence | Standard file |
|---|---|
| `~~~skill as guide` | `SKILL.md` |
| `~~~dag as life` | `dag.md` |
| `~~~TYPE as features !RUNNER` | `features.yaml` |
| `~~~TYPE as contract !RUNNER` | `CONTRACT.md` |
| `~~~gomod as mod` | `go.mod` (only when the app has a dependency) |

`hello.bsh` is the spec's hello example (shapeware spec, Appendix A) in this
form. `shapeware-expand.bsh FILE DIR` writes the standard folder layout from
the file: the fences above, the file itself as `scripts/<name>.bsh`, and a
generic `checks/acceptance.bsh`. The output depends only on the file's bytes,
so the folder is the same spec at a larger size, and the judge (`conform`)
and the lifecycle (`bashy dag -f dag.md <step>`) run on it unchanged.

```sh
bashy --bashsharp hello.bsh greet Ada
bashy --bashsharp shapeware-expand.bsh hello.bsh /tmp/hello
./selftest.sh
```

Growth is one-way: once an app is kept as a folder, the folder is canonical
and the fenced copy is not kept beside it.

Measured 2026-11-29 (Sprint 754 V1): two expansions identical, `conform spec
check` clean, contract 4/4, cert with 3 runs and no noise, mutation 8/8, with
no change to `conform` or the engine.
