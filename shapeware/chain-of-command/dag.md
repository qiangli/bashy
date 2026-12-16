---
name: chain-of-command
description: Lifecycle and gate targets for the chain-of-command surface. Use to resolve, build, test, install, run or certify the chain-of-command surface.
type: dag
default: test
---

# chain-of-command: lifecycle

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
    [ -d "$impl/.git" ] || git clone -q https://github.com/qiangli/bashy.git "$impl"
    git -C "$impl" checkout -q --detach e226b293b0e653eeef894a359d97be8695f76bae
fi
printf '%s\n' "$impl" > .shapeware/impl
echo "implementation: $impl"
```

### build
Reuse the implementation's agent-identity launcher for identical attended,
detached and pinned Go test semantics. Keep all output inside this surface.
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
Install this spec folder as a bashy skill for the current user.
Effects: read, write, exec
Band: unmeasured

```bash
set -eu
impl=${IMPL:-$(cat .shapeware/impl)}
"$(pwd -P)/.shapeware/bin/bashy" skill add .
echo "installed: chain-of-command skill from $(pwd -P)"
```

### run
Run one bashy verb as a named kind of caller with `ARGS`, split with shell quoting and never evaluated. Example: `ARGS='human team show'`.
Effects: read, write, exec, net
Band: unmeasured

```bash
set -eu
: "${ARGS:?set ARGS, for example ARGS='human team show'}"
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
Mutation-test the built launcher on the gate host. Budget the default CLI mutants times one contract run, including pinned Go tests.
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
scratch=$(mktemp -d /tmp/shapeware-chain-of-command-alone.XXXXXXXX)
trap 'rm -rf "$scratch"' EXIT
mkdir "$scratch/chain-of-command"
cp -R SKILL.md CONTRACT.md features.yaml dag.md judge.sh examples "$scratch/chain-of-command/"
cd "$scratch/chain-of-command"
unset IMPL
bashy dag -f dag.md source
bashy dag -f dag.md build
bashy dag -f dag.md test
```
