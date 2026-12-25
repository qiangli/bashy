---
name: today-chat
description: Lifecycle and gate targets for the today-chat surface. Use to resolve, build, test, install, run, check or certify the today-chat surface.
type: dag
default: test
---

# today-chat: lifecycle

Every step is exact and non-interactive. Run one from this folder with `bashy dag -f dag.md <step>`; without bashy, read the step's code block. `$BASHY` is set by `bashy dag`. Browser assertions run with `-tags verifydom` via `GOFLAGS` inside `judge.sh`.

## Tasks

### source
Resolve the implementation: the containing repository when this folder sits in it, else a clone of the repository. Records the path in `.shapeware/impl`; later steps read `${IMPL:-$(cat .shapeware/impl)}`.
Effects: read, write, net
Band: none

```bash
set -eu
mkdir -p .shapeware
top=$(git rev-parse --show-toplevel 2>/dev/null || true)
if [ -n "$top" ] && [ "$top" != "$(pwd -P)" ] && [ -f "$top/shapeware/index.bsh" ]; then
    impl=$top
else
    impl=$(pwd -P)/.shapeware/src
    [ -d "$impl/.git" ] || git clone -q https://github.com/qiangli/bashy.git "$impl"
fi
printf '%s\n' "$impl" > .shapeware/impl
echo "implementation: $impl"
```

### build
Reuse the implementation's agent-identity launcher for identical attended, detached and pinned Go test semantics. Keep all output inside this surface.
Effects: read, write, exec, net, priv
Band: unmeasured

```bash
set -eu
export IMPL=${IMPL:-$(cat .shapeware/impl)}
mkdir -p .shapeware
cp "$IMPL/shapeware/agent-identity/dag.md" .shapeware/launcher.md
(cd .shapeware && "${BASHY:-bashy}" dag -f launcher.md build)
mkdir -p .shapeware/bin
mv .shapeware/.shapeware/bin/* .shapeware/bin/
```

### test
Run the contract once against the built session launcher with a fresh HOME on the gate host.
Effects: read, write, exec
Band: none

```bash
sh ./judge.sh test "$(pwd -P)/.shapeware/bin"
```

### install
Stage the checked contract beside the local test launcher.
Effects: read, write
Band: none

```bash
set -eu
test -x .shapeware/bin/session
cp CONTRACT.md .shapeware/bin/CONTRACT.md
```

### run
Run one session command with `ARGS`, split with shell quoting and never evaluated. Example: `ARGS='gotest ./examples/today TestRecordCarriesNoChat'`.
Effects: read, write, exec, net
Band: unmeasured

```bash
set -eu
: "${ARGS:?set ARGS, for example ARGS='gotest ./examples/today TestRecordCarriesNoChat'}"
export GOFLAGS="${GOFLAGS:--tags=verifydom}"
printf '%s' "$ARGS" | xargs "$(pwd -P)/.shapeware/bin/session"
```

### check
Lint this folder and, in the implementation repository, run the shapeware index check. Runs anywhere.
Effects: read
Band: none

```bash
set -eu
runner=${BASHY:-bashy}
"$runner" conform spec check .
top=$(git rev-parse --show-toplevel 2>/dev/null || true)
if [ -n "$top" ] && [ -f "$top/shapeware/index.bsh" ]; then
    "$runner" --bashsharp "$top/shapeware/index.bsh" check
fi
```

### cert
Certify the built reference on the gate host in three runs with a fresh HOME per run.
Effects: read, write, exec
Band: none

```bash
sh ./judge.sh cert "$(pwd -P)/.shapeware/bin" "${CANDIDATE:-}"
```

### mutate
Mutation-test the built launcher on the gate host.
Effects: read, write, exec
Band: none

```bash
sh ./judge.sh mutate "$(pwd -P)/.shapeware/bin"
```
