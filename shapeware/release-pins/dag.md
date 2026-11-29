---
name: release-pins
description: Lifecycle and gate targets for the release-pins surface. Use to resolve, build, test, install, run or certify the release-pins surface.
type: dag
default: test
---

# release-pins: lifecycle

Every step is exact and non-interactive. Run one from this folder with `bashy dag -f dag.md <step>`; without bashy, read the step's code block. `$BASHY` is set by `bashy dag`. Builds and behavioural tests run only on a gate host with sandbox fakes, never on a shared development machine.

## Tasks

### source
Resolve the implementation: the containing repository when this folder sits in it, else a clone at the certified commit. Records the path in `.shapeware/impl`; later steps read `${IMPL:-$(cat .shapeware/impl)}`.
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
    [ -d "$impl/.git" ] || git clone -q --no-tags https://github.com/qiangli/bashy.git "$impl"
    git -C "$impl" checkout -q --detach 705fadb1a14128676cd91fd6184ea3a268a887db
fi
printf '%s\n' "$impl" > .shapeware/impl
echo "implementation: $impl"
```

### build
Build bashy from the resolved implementation on the gate host and write the `session` launcher beside it: `session VERB ARGS` runs the built `bashy VERB ARGS` with hints off, and `session gotest PKG NAME` runs one pinned go test of the implementation through the reusable lifted-surface launcher.
Effects: read, write, exec, net, priv
Band: unmeasured

```bash
set -eu
unset GOFLAGS
export GOWORK=off
here=$(pwd -P)
impl=${IMPL:-$(cat .shapeware/impl)}
mkdir -p .shapeware/bin
(cd "$impl" && CGO_ENABLED=0 go build -o "$here/.shapeware/bin/bashy" ./cmd/bashy)
# Populate the pinned Go test caches before the offline assertions.
(cd "$impl" && go mod download github.com/qiangli/ycode && go test -run '^$' . ./internal/agentos)
cat > .shapeware/bin/session <<'LAUNCHER'
#!/bin/sh
# session VERB ARGS: run the built bashy VERB ARGS with hints off.
# session gotest PKG NAME: run one pinned go test of the implementation.
set -eu
[ $# -ge 1 ] || { echo "usage: session VERB [ARGS]" >&2; exit 2; }
if [ "$1" = gotest ]; then
    shift
    exec env LAUNCHER_IMPL="$(cat "$(dirname "$0")/impl")" sh "$(dirname "$0")/launcher.sh" gotest "$@"
fi
exec env BASHY_HINTS=off "$(dirname "$0")/bashy" "$@"
LAUNCHER
chmod +x .shapeware/bin/session
cp "$impl/examples/shapeware/lifted-surface/scripts/launcher.sh" .shapeware/bin/launcher.sh
printf '%s\n' "$impl" > .shapeware/bin/impl
.shapeware/bin/bashy --version
```

### test
Run the contract once against the built session launcher with a fresh HOME on the gate host.
Effects: read, write, exec
Band: none

```bash
sh ./judge.sh test "$(pwd -P)/.shapeware/bin"
```

### install
Install this spec folder as a bashy skill for the current user.
Effects: read, write, exec
Band: unmeasured

```bash
set -eu
impl=${IMPL:-$(cat .shapeware/impl)}
"$(pwd -P)/.shapeware/bin/bashy" skill add .
echo "installed: release-pins skill from $(pwd -P)"
```

### run
Run one bashy verb with `ARGS`, split with shell quoting and never evaluated. Example: `ARGS='src show agent'`.
Effects: read, write, exec, net
Band: unmeasured

```bash
set -eu
: "${ARGS:?set ARGS, for example ARGS='src show agent'}"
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
Certify the built reference on the gate host in three runs with a fresh HOME per run. Set CANDIDATE to a command that implements the `session` launcher to grade it against this reference.
Effects: read, write, exec
Band: none

```bash
sh ./judge.sh cert "$(pwd -P)/.shapeware/bin" "${CANDIDATE:-}"
```

### mutate
Mutation-test the built launcher on the gate host. Budget the default CLI mutants times one five-assertion contract run (seconds per run with warm caches).
Effects: read, write, exec
Band: none

```bash
sh ./judge.sh mutate "$(pwd -P)/.shapeware/bin"
```

### alone
Copy the standalone spec outside the checkout and run its source, build and test steps on the gate host. Fresh-agent review is a separate review step.
Effects: read, write, exec, net, priv
Band: none

```bash
set -eu
scratch=$(mktemp -d /tmp/shapeware-release-pins-alone.XXXXXXXX)
trap 'rm -rf "$scratch"' EXIT
mkdir "$scratch/release-pins"
cp -R SKILL.md CONTRACT.md features.yaml dag.md judge.sh "$scratch/release-pins/"
cd "$scratch/release-pins"
unset IMPL
bashy dag -f dag.md source
bashy dag -f dag.md build
bashy dag -f dag.md test
```
