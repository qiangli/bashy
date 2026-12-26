---
name: toolbox
description: Lifecycle of the toolbox shapeware app (source, build, test, install, run). Use when asked to fetch, build, test, install or run toolbox.
type: dag
default: run
---

# toolbox: lifecycle

Every step is exact and non-interactive. Run one from this folder with
`bashy dag -f dag.md <step>`. Without bashy, read the step's code block.
`$BASHY` is set by `bashy dag`. The builder supplies `toolbox.bsh` (the
launcher, a Bash# skill-script with a Go fence where Go is needed) and
`register.sh`; this file does not change.

## Tasks

### source
Where the source is. This folder is the complete source; nothing to fetch.
Effects: read
Band: none

```bash
echo "source: this folder (toolbox); nothing to fetch"
```

### build
Parse-check the launcher and build its Go fence, if it has one.
Effects: read, write, exec
Band: unmeasured

```bash
"$BASHY" --bashsharp --check ./toolbox.bsh
```

### test
Run the contract with a fresh home (PASS/FAIL per assertion; exit 1 on any FAIL).
Effects: read, write, exec
Band: none

```bash
"$BASHY" conform run CONTRACT.md --dir . --fresh-home --path ./bin
```

### install
Register toolbox as a bashy command.
Effects: read, write, exec
Band: unmeasured

```bash
"$BASHY" ./register.sh
```

### run
Run toolbox with `ARGS`, split with shell quoting and never evaluated. Default: `list`.
Effects: read, write, exec, net
Band: unmeasured

```bash
mapfile -d '' -t argv < <(printf '%s' "${ARGS:-list}" | xargs printf '%s\0')
"$BASHY" --bashsharp ./toolbox.bsh "${argv[@]}"
```
