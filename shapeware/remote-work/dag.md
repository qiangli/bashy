---
name: remote-work
description: Check remote offers, sprint tools and work sessions with fakes on the gate host.
type: dag
default: test
---

## Tasks

### source
Resolve the candidate checkout.
Effects: read, write
Band: none

```bash
set -eu
mkdir -p .shapeware
(cd ../.. && test -f go.mod && pwd -P) > .shapeware/impl
```

### build
Build bashy from the resolved implementation on the gate host and write the `session` launcher beside it: `session gotest PKG NAME` runs one pinned go test of the implementation through the reusable lifted-surface launcher.
Effects: read, write, exec, net, priv
Band: unmeasured

```bash
set -eu
here=$(pwd -P)
impl=${IMPL:-$(cat .shapeware/impl)}
mkdir -p .shapeware/bin
(cd "$impl" && GOWORK=off CGO_ENABLED=0 go build -o "$here/.shapeware/bin/bashy" ./cmd/bashy)
cat > .shapeware/bin/session <<'LAUNCHER'
#!/bin/sh
# session gotest PKG NAME: run one pinned go test of the implementation.
set -eu
[ $# -ge 2 ] || { echo "usage: session gotest PKG NAME" >&2; exit 2; }
kind=$1; shift
case $kind in
    gotest) exec env LAUNCHER_IMPL="$(cat "$(dirname "$0")/impl")" sh "$(dirname "$0")/launcher.sh" gotest "$@" ;;
    *)      echo "session: unknown kind: $kind" >&2; exit 2 ;;
esac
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
sh ../paid-work/judge.sh test "$(pwd -P)/.shapeware/bin"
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
Run a named assertion on the gate host.
Effects: read, write, exec
Band: unmeasured

```bash
set -eu
.shapeware/bin/session gotest "${PKG:?set PKG from CONTRACT.md}" "${TEST:?set TEST from CONTRACT.md}"
```
