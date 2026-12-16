---
name: agent-identity
description: Lifecycle and gate targets for the agent-identity surface. Use to resolve, build, test, install, run or certify the agent-identity surface.
type: dag
default: test
---

# agent-identity: lifecycle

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
    git -C "$impl" checkout -q --detach 5a3db95e99e4f086d4c2869642b8399e869c150e
fi
printf '%s\n' "$impl" > .shapeware/impl
echo "implementation: $impl"
```

### build
Build bashy from the resolved implementation on the gate host and write the `session` launcher beside it: `session KIND VERB ARGS` runs the built `bashy VERB ARGS` as the caller `KIND` names (the table in `CONTRACT.md`), and `session gotest PKG NAME` runs one pinned go test of the implementation through the reusable lifted-surface launcher.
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
# session KIND VERB ARGS: run the built bashy as the caller KIND names.
set -eu
[ $# -ge 2 ] || { echo "usage: session KIND VERB [ARGS]" >&2; exit 2; }
kind=$1; shift
bashy=$(dirname "$0")/bashy
case $kind in
    gotest)           exec env LAUNCHER_IMPL="$(cat "$(dirname "$0")/impl")" sh "$(dirname "$0")/launcher.sh" gotest "$@" ;;
    human)            exec "$bashy" "$@" ;;
    unnamed)          exec env GEMINI_CLI=1 "$bashy" "$@" ;;
    unnamed+exec)     exec env GEMINI_CLI=1 BASHY_ADAPTER_EXEC=1 "$bashy" "$@" ;;
    unnamed+inproc)   exec env GEMINI_CLI=1 BASHY_ADAPTER_INPROC=1 "$bashy" "$@" ;;
    attended|background|attended+name)
        # Keep the harness alive as the foreground process group leader.
        dir=$(mktemp -d)
        ln -s /bin/bash "$dir/gemini"
        export SHELL="$dir/gemini" GEMINI_CLI=1
        if [ "$kind" = attended+name ]; then
            export BASHY_AGENT=robin
        fi
        # Pass argv literally. Redirect outside the tty to preserve line endings.
        printf '%s\0' "$bashy" "$@" > "$dir/args"
        export probe="$dir" kind
        script -qec '
            mapfile -d "" -t argv < "$probe/args"
            if [[ $kind == background ]]; then
                "${argv[@]}" >"$probe/result" 2>&1 &
                wait $!
            else
                "${argv[@]}" >"$probe/result" 2>&1
                exit $?
            fi
        ' /dev/null </dev/null || { rc=$?; cat "$dir/result"; exit "$rc"; }
        if [ "$1" = team ] && [ "$#" -ge 3 ]; then
            case "$2" in
                add|set|assign|vacate|rm)
                    jq -e --arg person "$(id -un)" --arg verb "$2" --arg role "$3" '
                        .last_change == {author: $person, channel: "gemini", verb: $verb, role: $role}
                    ' "$HOME/.bashy/team/roles.json" >/dev/null ;;
            esac
        fi
        if [ "$kind" = attended+name ]; then
            jq -ers --arg person "$(id -un)" '
              if length == 1 and .[0].from == $person then "PERSON: " + .[0].body
              else error("unexpected board author or post count") end
            ' "$HOME/.bashy/mb/posts.jsonl"
        else
            cat "$dir/result"
        fi ;;
    service)
        dir=$(mktemp -d)
        printf 'name: probe\nkind: service\nexec: [%s, %s, %s]\nrestart: {policy: no}\n' "$bashy" "$1" "$2" > "$dir/probe.yaml"
        "$bashy" service add -f "$dir/probe.yaml" >/dev/null
        timeout 30 "$bashy" service run probe 2>"$dir/monitor" || { cat "$dir/monitor" >&2; exit 1; } ;;
    unnamed+off)      exec env GEMINI_CLI=1 BASHY_ADHOC_IDENTITY=off "$bashy" "$@" ;;
    *)                echo "session: unknown kind: $kind" >&2; exit 2 ;;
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
echo "installed: agent-identity skill from $(pwd -P)"
```

### run
Run one bashy verb as a named kind of caller with `ARGS`, split with shell quoting and never evaluated. Example: `ARGS='attended claim list'`.
Effects: read, write, exec, net
Band: unmeasured

```bash
set -eu
: "${ARGS:?set ARGS, for example ARGS='attended claim list'}"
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
scratch=$(mktemp -d /tmp/shapeware-agent-identity-alone.XXXXXXXX)
trap 'rm -rf "$scratch"' EXIT
mkdir "$scratch/agent-identity"
cp -R SKILL.md CONTRACT.md features.yaml dag.md judge.sh examples "$scratch/agent-identity/"
cd "$scratch/agent-identity"
unset IMPL
bashy dag -f dag.md source
bashy dag -f dag.md build
bashy dag -f dag.md test
```
