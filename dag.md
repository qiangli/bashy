---
name: bashy
description: Build/test/lint targets for bashy, as a bashy dag pipeline (dogfood of the Makefile)
type: dag
---

# bashy — DAG task file

This file is the ONLY build and test source for this repo, runnable with the
`bashy dag` task runner this repo's AgentOS shell ships. The `Makefile` is a
GENERATED, forward-only projection of these targets (`bashy dag --makefile`,
checked by `fmtcheck`) kept so that an agent or a human who reaches for `make`
is taught the native form — never edit it, and never add logic to it:

```bash
./bashy dag --list           # fresh checkout bootstrap: builds bin/bashy if needed
./bashy dag build            # build both binaries through bashy go
./bashy dag install          # install into $DHNT_BIN_DIR (default ~/.local/bin)
bashy dag test               # once installed/on PATH: bashy go test ./...
bashy dag --json test        # machine-readable envelope for an agent
bashy dag --makefile         # regenerate the forwarding Makefile from this file
```

Chicken/egg note: `bashy dag ...` requires the operating system to find a
`bashy` executable first. From a fresh source checkout, use the repo-local
`./bashy` launcher; it builds `bin/bashy` if missing and then re-execs it. If an
older bashy is already installed, the launcher uses that binary's `bashy go`
front end to build the checkout-local binary. Otherwise it falls back to a host
Go toolchain, which is the only external dependency needed for a first build
from already-present source.
Inside target bodies, call `"$BASHY" ...` when you need bashy itself. Mirroring
GNU Bash's `BASH`/`BASH_ARGV0` split, the DAG runner sets `BASHY`/`BASHY_EXE`
to the resolved executable path for the `argv[0]` that launched the run, and
`BASHY_ARGV0` to the raw argv0 string. Recursive calls should use `"$BASHY"`
so they stay on the same binary version instead of a stale `bashy` elsewhere on
`PATH`.

Outpost note: once a released bashy is installed, a patch build can stay inside
bashy's own surface: `bashy git` for source checkout, `./bashy dag build` for
the native build through `bashy go`, and `bashy podman run -v "$PWD:/work" -w
/work ...` for containerized build/test lanes when the host should only provide
the already-installed bashy.

Targets carry `Requires:` (dependency edges), `Sources:`/`Generates:`
(content-fingerprint up-to-date skip — `bashy dag build` no-ops when nothing
changed; `--force`/`-B` re-runs) and `Effects:` (advisory effect cap, recorded in
the attestation; `Ensure:` postconditions are enforced too). Targets run in
topological order through the in-process shell — add `-j N` for parallel.

## Tasks

### build
Build both independent binaries into bin/ (bash = pure drop-in from cmd/bash;
bashy = AgentOS shell from cmd/bashy). Separate compilations — bash's import
graph never includes coreutils.
Requires: build-bash, build-bashy
Effects: cred, exec, net, read, write

```bash
:
```

### build-host
Build the full **unix host** bashy: the container/LLM engines (`bashy
podman`/`ollama`, `-tags bashy_engines`, cgo + btrfs/MLX) and the observability
stack (`bashy otel`, `-tags bashy_obs`, ~193 MB). Not cross-platform — use only
on a host node; the default `build` is the lean cross-platform worker.
Generates: bin/bashy
Effects: cred, exec, net, read, write

```bash
set -e
mkdir -p bin
VERSION="${VERSION:-dev}"
BASHY_EXE="${BASHY:-bashy}"
goos="${GOOS:-$("$BASHY_EXE" go env GOOS)}"
ext=""
[ "$goos" = windows ] && ext=.exe
BUILD_ID=""
if [ -e .git ] && "$BASHY_EXE" git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  BUILD_ID=$("$BASHY_EXE" git --external=true describe --tags --exact-match HEAD 2>/dev/null || "$BASHY_EXE" git rev-parse --short=7 HEAD 2>/dev/null || true)
  if [ -n "$BUILD_ID" ]; then
    if ! "$BASHY_EXE" git --external=true diff --quiet --ignore-submodules -- 2>/dev/null || ! "$BASHY_EXE" git --external=true diff --cached --quiet --ignore-submodules -- 2>/dev/null; then
      BUILD_ID="${BUILD_ID}-dirty"
    fi
  fi
fi
SHELL_RUNTIME_COMMIT=$(sed -n -E 's|^[[:space:]]*(require[[:space:]]+)?github[.]com/qiangli/bash[[:space:]]+([^[:space:]]+).*|\2|p' go.mod)
SHELL_RUNTIME_COMMIT_TIME=
LDFLAGS="-s -w -X 'github.com/bashsharp/bashsharp/cli.bashVersion=5.3.0(1)-bashy-${VERSION}' -X 'github.com/bashsharp/bashsharp/cli.buildID=${BUILD_ID}' -X 'github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommit=${SHELL_RUNTIME_COMMIT}' -X 'github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommitTime=${SHELL_RUNTIME_COMMIT_TIME}'"
case "${GOOS:-$(uname -s)}" in
  linux|Linux) BASHY_LDFLAGS=${LDFLAGS#-s } ;;
  *) BASHY_LDFLAGS=$LDFLAGS ;;
esac
BASHY_EXE="$BASHY_EXE" "$BASHY_EXE" scripts/build-bashy-artifact.sh "bin/bashy${ext}" "$BASHY_LDFLAGS" "bashy_engines bashy_obs"
```

### install
Install the built pair into the shared dhnt user bin (`$DHNT_BIN_DIR`, default
`~/.local/bin`). The installer refuses a binary without the required AgentOS
command surface, preventing a lean/stale binary from replacing bashy.
Requires: build
Effects: exec, net, write

```bash
BASHY_EXE="${BASHY:-bashy}"
go_cmd="${GO:-$BASHY_EXE go}"
bin_dir="${BIN_DIR:-bin}"
goos="${GOOS:-$($go_cmd env GOOS)}"
ext=""
[ "$goos" = windows ] && ext=.exe
$go_cmd run ./tools/installbashy \
  -bash "$bin_dir/bash${ext}" -bashy "$bin_dir/bashy${ext}"
```

### test
Run all test prerequisites matching the Makefile test contract, then all Go tests.
Requires: test-meet-spa-fresh-regression, test-meet-spa-fresh, test-build-fail-closed, test-isolated-lanes, test-release-qa-lane, test-git-safety, test-build-tag-matrix, test-bash-container-mode, verify-bashy-scratch, test-startup-linux
Effects: cred, exec, net, read, write

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
go_cmd="${GO:-$BASHY_EXE go}"
# -timeout 30m: internal/agentos alone carries ~1500 tests and exceeded the
# default 10m package timeout under the official image's 8-CPU cap with no
# individual failure (story 389edc3a9dc8). Test-infra budget only; no test
# is skipped or split away.
$go_cmd test -timeout 30m ./...
```

### test-examples
Release gate (docs/release-runbook.md). Run the tests of every example module.
Each one is its own Go module, so `go test ./...` at the root never enters it.
A red module is named at the end. Set `EXAMPLES=desk/form` (or a list) to run
some of them, `EXAMPLES_JOBS` for how many run at once (default 4).

Run it on a pushed commit: the shaping tests build adapters from the source of
this very commit, fetched from the remote. The tests get a temporary home below
`EXAMPLES_HOME` (default: your home, because the indexer refuses folders named
tmp) and the bashy built from this tree. A full run stops when a tool is missing.
Effects: cred, destroy, exec, net, read, write

```bash
set -eu
BASHY_EXE="${BASHY:-bashy}"
go_cmd="${GO:-$BASHY_EXE go}"
missing=""
for tool in git python3 node curl ffmpeg ffprobe; do
  command -v "$tool" >/dev/null 2>&1 || missing="$missing $tool"
done
if [ -n "$missing" ]; then
  echo "test-examples: missing on this host:$missing" >&2
  if [ -z "${EXAMPLES:-}" ]; then
    echo "fix: install them, or run the examples that do without: EXAMPLES=\"NAME ...\" bashy dag test-examples" >&2
    exit 1
  fi
fi
# Short paths: a control socket may have 103 bytes on macOS.
work=$(mktemp -d /tmp/bx.XXXXXX)
home=$(mktemp -d "${EXAMPLES_HOME:-$HOME}/bashy-ex.XXXXXX")
export work
trap 'rm -rf "$work" "$home"' EXIT
mkdir "$work/bin" "$work/tmp"
export BASHY_HINTS=off GOWORK=off GOROOT="$($go_cmd env GOROOT)" GOMODCACHE="$($go_cmd env GOMODCACHE)" GOCACHE="$($go_cmd env GOCACHE)"
export PATH="$work/bin:$GOROOT/bin:$PATH"
go build -o "$work/bin/bashy" ./cmd/bashy
export HOME="$home" BASHY_HOME="$home/.bashy" XDG_CONFIG_HOME="$home/.config" XDG_CACHE_HOME="$home/.cache" TMPDIR="$work/tmp"
# The desk apps require the kit and chart versions of this tree, which have no
# tag: publish them to a module proxy in the temporary home, as register.sh does.
BASHY_BIN="$work/bin/bashy" . examples/desk/register-modules.sh
for m in ${EXAMPLES:-$(find examples -name '*_test.go' -not -path '*/node_modules/*' -not -path '*/testdata/*' | while IFS= read -r f; do
  d=${f%/*}
  while [ "$d" != examples ] && [ ! -f "$d/go.mod" ]; do d=${d%/*}; done
  [ "$d" = examples ] || printf '%s\n' "${d#examples/}"
done | sort -u)}; do
  if [ "$m" = tray ] && [ "$(uname)" = Linux ] && ! pkg-config --exists gtk+-3.0 webkit2gtk-4.1 2>/dev/null; then
    echo "NOT BUILT tray: gtk+-3.0 and webkit2gtk-4.1 development packages are missing; macOS proves it"
    continue
  fi
  printf '%s\n' "$m"
done > "$work/list"
grep '^NOT BUILT ' "$work/list" > "$work/notbuilt" || true
grep -v '^NOT BUILT ' "$work/list" > "$work/modules" || true
xargs -n 1 -P "${EXAMPLES_JOBS:-4}" sh -c '
  log="$work/$(printf %s "$1" | tr / _).log"
  limit=15m
  [ "$1" != desk ] || limit=30m
  if (cd "examples/$1" && go test -count=1 -timeout "$limit" ./...) > "$log" 2>&1; then
    echo "ok   $1"
    echo "$1" >> "$work/green"
  else
    echo "FAIL $1"
    echo "$1" >> "$work/red"
  fi' test-examples < "$work/modules"
touch "$work/red" "$work/green"
ps -axo pid=,command= | grep -F -e "$work/" -e "$home/" | grep -v -e 'grep -F' > "$work/left" || true
if [ -s "$work/left" ]; then
  echo "servers that tests left running, stopped now:"
  cat "$work/left"
  while read -r pid _; do kill "$pid" 2>/dev/null || true; done < "$work/left"
fi
sort "$work/red" | while IFS= read -r m; do
  echo "=== $m"
  tail -n 60 "$work/$(printf %s "$m" | tr / _).log"
done
cat "$work/notbuilt"
echo "example modules: $(grep -c . "$work/green") green, $(grep -c . "$work/red") red, $(grep -c . "$work/notbuilt") not built"
[ -s "$work/red" ] || exit 0
echo "red example modules: $(sort "$work/red" | tr '\n' ' ')" >&2
echo "fix: rerun one with EXAMPLES=NAME bashy dag test-examples" >&2
exit 1
```

### test-meet-spa-fresh-regression
Hermetic regression for the freshness gate — proves fresh accepted, stale
rejected and left unchanged, and missing toolchain fails closed. No network,
no real SPA build.
Effects: exec, read, write

```bash
set -e
scripts/test-meet-spa-fresh.sh
```

### test-meet-spa-fresh
REQUIRED non-mutating gate — build a fresh meet SPA and compare it against the
tracked artifact WITHOUT promoting. Fails when the committed bundle is stale,
or fails closed when the locked source archives or toolchain are unavailable.
Effects: exec, net, read, write

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
go_cmd="${GO:-$BASHY_EXE go}"
bin_dir="${BIN_DIR:-bin}"
mkdir -p "$bin_dir"
GOWORK=off $go_cmd build -o "$bin_dir/bashy-spa-check" ./cmd/bashy
BASHY_BIN="$(pwd -P)/$bin_dir/bashy-spa-check" scripts/build-meet-spa.sh check
```

### test-build-fail-closed
Prove a failed Go build cannot fall through to the native launcher compiler or
the installer and reuse stale binaries.
Effects: exec, read, write

```bash
set -e
scripts/test-build-fail-closed.sh
```

### test-isolated-lanes
Verify concurrent test-lane naming and ownership wiring.
Effects: exec, read, write

```bash
set -e
scripts/test-isolated-lanes.sh
```

### test-release-qa-lane
Focused test for the release QA lane (xfail-card rule + known-failing/skipped
summary counts). Hermetic fixtures only.
Effects: exec, read, write

```bash
set -e
scripts/test-release-qa-lane.sh
```

### test-git-safety
Hermetic release gate for `bashy git` commands that can delete or misplace work
(Sprint 980, Story 5513fabd9e25 and yoke addfc0d25f93).
Requires: build
Effects: exec, read, write

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
go_cmd="${GO:-$BASHY_EXE go}"
ext=""
[ "$($go_cmd env GOOS)" = windows ] && ext=.exe
scripts/test-git-safety.sh "bin/bashy${ext}"
```

### test-git-conformance
Run Git 2.56.1's unmodified conformance scripts against `bashy git` on the
isolated Linux test lane (Sprint 980, Stories 119e62b48fac and 5513fabd9e25).
Set `GIT_CONFORMANCE_ARCHIVE` to the verified `git-2.56.1.tar.gz` archive and
`GIT_CONFORMANCE_OUT` to an empty output directory; `GIT_CONFORMANCE_PHASE`
defaults to `safety` and fails closed if any test records `SILENT` or
`REFUSED-CHANGED`.
Requires: build
Effects: exec, read, write

```bash
set -euo pipefail
: "${GIT_CONFORMANCE_ARCHIVE:?set GIT_CONFORMANCE_ARCHIVE to git-2.56.1.tar.gz}"
: "${GIT_CONFORMANCE_OUT:?set GIT_CONFORMANCE_OUT to a new output directory}"
phase="${GIT_CONFORMANCE_PHASE:-safety}"
BASHY_EXE="${BASHY:-bashy}"
go_cmd="${GO:-$BASHY_EXE go}"
report_bin="$(mktemp "${TMPDIR:-/tmp}/gitconformance.XXXXXXXX")"
trap 'rm -f "$report_bin"' EXIT
$go_cmd build -o "$report_bin" ./tools/gitconformance
tools/gitconformance/run.sh \
  --suite-archive "$GIT_CONFORMANCE_ARCHIVE" \
  --bashy-bin "$PWD/bin/bashy" \
  --report-bin "$report_bin" \
  --out "$GIT_CONFORMANCE_OUT" \
  --phase "$phase"
awk '($1 == "SILENT" || $1 == "REFUSED-CHANGED") && $2 != "0" { bad=1 } END { exit bad+0 }' \
  "$GIT_CONFORMANCE_OUT/summary.txt" || {
  echo "test-git-conformance: silent wrong results or dirty refusals detected in $GIT_CONFORMANCE_OUT/results.txt" >&2
  exit 1
}
```

### test-build-tag-matrix
Type-check every combination of the two host build layers.
Effects: exec, net, read, write

```bash
set -e
scripts/test-build-tag-matrix.sh
```

### test-bash-container-mode
Prove requested container modes survive a helper shell that consumes
BASHY_BASHPP (fake OCI/build commands; no container).
Effects: exec, read, write

```bash
set -e
/bin/sh scripts/test-bash-container-mode.sh
```

### verify-bashy-scratch
Rebuild and fail closed unless the Cloudbox artifact is static Linux amd64,
purego-free, command-smoked, and scratch-runnable when an OCI runtime is available.
Effects: cred, exec, net, read, write

```bash
set -e
BASHY_SCRATCH_ARTIFACT="${BASHY_SCRATCH_ARTIFACT:-}" scripts/verify-bashy-scratch.sh
```

### test-startup-linux
Gate certified bsh package initialization and 100 background jobs on Linux.
Effects: exec, net, read, write

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
go_cmd="${GO:-$BASHY_EXE go}"
bin_dir="${BIN_DIR:-bin}"
if [ "$($go_cmd env GOOS)" = linux ]; then
  mkdir -p "$bin_dir"
  # cmd/bsh is a nested module, excluded from the parent module zip.
  # Resolve it at our pinned bashsharp revision and build with its own graph.
  bsh_version=$(GOWORK=off $go_cmd list -m -f '{{.Version}}' github.com/bashsharp/bashsharp)
  bsh_module="github.com/bashsharp/bashsharp/cmd/bsh@$bsh_version"
  GOWORK=off $go_cmd mod download "$bsh_module"
  bsh_dir=$(GOWORK=off $go_cmd list -m -f '{{.Dir}}' "$bsh_module")
  out="$(cd "$bin_dir" && pwd)/bsh-startup-check"
  GOWORK=off CGO_ENABLED=1 $go_cmd -C "$bsh_dir" build -mod=readonly -trimpath -tags osusergo -ldflags=-w -o "$out" .
  scripts/test-startup-linux.sh "$out"
else
  echo "test-startup-linux: skipped (Linux only)"
fi
```

### test-shaping-smoke
Release gate: Hello World shaping lifecycle on the BUILT binary, model-free.
Registers examples/shaping/hello-world in a disposable HOME/BASHY_HOME, then
asserts wish --from, show, diff, verify (the app's real checks/smoke.bsh),
preview, approve, a second principal unaffected, the browser checkpoint
(TestDOMExternalShapeCheckpoint, -tags verifydom) against the console this run
started, undo and submit. Set `BASHY_SMOKE_BIN` to the candidate binary
(default `bin/bashy`; build it first). Needs Chrome unless
`SHAPING_SMOKE_SKIP_DOM=1`. See docs/release-runbook.md.
Effects: exec, net, read, write

```bash
set -e
bin_dir="${BIN_DIR:-bin}"
GOWORK=off scripts/test-shaping-hello-world.sh "${BASHY_SMOKE_BIN:-$bin_dir/bashy}"
```

### test-shaping-smoke-regression
Proves test-shaping-smoke can fail: the app's smoke check is deliberately made to
expect the old greeting, so verification must fail and the smoke must exit
non-zero. Passes only when the smoke fails.
Effects: exec, net, read, write

```bash
set -e
bin_dir="${BIN_DIR:-bin}"
if SHAPING_SMOKE_BREAK=greeting SHAPING_SMOKE_SKIP_DOM=1 \
  scripts/test-shaping-hello-world.sh "${BASHY_SMOKE_BIN:-$bin_dir/bashy}" >/dev/null 2>&1; then
  echo "test-shaping-smoke-regression: FAIL: the smoke passed with a broken step" >&2
  exit 1
fi
echo "test-shaping-smoke-regression: ok (broken smoke check was refused)"
```

### test-shaping-promotion
Two disposable hosts exercise real org/upstream Git transport and gated shaping
pull, local verification, approval and undo. Run only on a claimed OCI test host.
Set `BASHY_SMOKE_BIN` to the built Linux candidate, `SHAPING_PROMOTION_IMAGE` to
an already cached image with bash/git/python3, and `SHAPING_PROMOTION_EVIDENCE`
to a new evidence JSON path. No images or binaries are downloaded or built.
The runner uses `bashy oci` by default; `SHAPING_PROMOTION_OCI` selects the
established venue's OCI command. Source and binary mounts are read-only;
disposable homes, catalogs, repositories and network are removed on exit.
Effects: exec, net, read, write

```bash
set -eu
python3 tests/shaping-promotion/run.py \
  --binary "${BASHY_SMOKE_BIN:-bin/bashy}" \
  --evidence "${SHAPING_PROMOTION_EVIDENCE:?set a new evidence JSON path}"
```

### test-group-shaping-e2e
Exercise the owner and member site MCP paths inside the locked Ubuntu base.
Run on a claimed Linux gate host with the inputs in tests/group-shaping-e2e/README.md.
Effects: exec, net, read, write

```bash
set -eu
python3 tests/group-shaping-e2e/run.py --evidence "${GROUP_SHAPING_EVIDENCE:?set a fresh raw log path}"
```

### test-faces-e2e
Exercise the generated faces, view shaping, hub push and MCP on a built Bashy binary.
Set BASHY_BIN to the binary to test using a disposable home and a loopback hub.
Effects: exec, net, read, write

```bash
go test -tags e2e -count=1 ./tests/faces-e2e/
```

### test-field-loop-e2e
Exercise the field loop (incident heal, owner feed, scheduled feed with the
off switch) with fakes inside a throwaway HOME. Run on a claimed gate lane
with the inputs in tests/field-loop-e2e/README.md.
Effects: exec, read, write

```bash
set -eu
python3 tests/field-loop-e2e/run.py --evidence "${FIELD_LOOP_EVIDENCE:?set a fresh raw log path}"
```

### test-contained-genie-e2e
Exercise `bashy contain --net deny --dir` driving real `bashy genie` through
`bashy llm session forward` against a fake cligw unix-socket door in the locked
official base image. Run on a claimed Linux gate host with the inputs in
tests/contained-genie-e2e/README.md.
Effects: exec, net, read, write

```bash
set -eu
python3 tests/contained-genie-e2e/run.py --evidence "${CONTAINED_GENIE_EVIDENCE:?set a fresh raw log path}"
```

### test-team-chain-e2e
Run the team-chain acceptance test with a fake owner in a fresh Bashy sandbox.
Use a claimed OCI host with the Bashy base image from tools/bashy-build/image.lock
loaded. BASHY_TEAM_CHAIN_IMAGE can select another locally built Bashy base.
Effects: cred, destroy, exec, net, persist, priv, read, write

```bash
set -eu
image=${BASHY_TEAM_CHAIN_IMAGE:-$(sed -n 's/^base_image=//p' tools/bashy-build/image.lock)}
"$BASHY" sandbox image exists "$image" || {
  printf 'Bashy base image missing: %s\n' "$image" >&2
  exit 1
}
arch=$("$BASHY" sandbox image inspect --format '{{.Architecture}}' "$image")
artifacts=$(mktemp -d "$PWD/.team-chain-e2e.XXXXXX")
trap 'rm -rf "$artifacts"' EXIT
chmod 755 "$artifacts"
env GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -tags bashy_ask_fake -o "$artifacts/bashy" ./cmd/bashy
env GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go test -c -tags e2e -o "$artifacts/agentos.test" ./internal/agentos
"$BASHY" sandbox run --rm --pull=never --network=none \
  --volume "$artifacts:/team-chain:ro" --entrypoint /team-chain/agentos.test \
  --env BASHY_E2E_SANDBOX=1 --env BASHY_E2E_BIN=/team-chain/bashy \
  "$image" -test.v -test.run '^TestTeamChainE2E$' -test.timeout 110s
```

### test-shaping-real-agent
Opt-in pre-release Hello World lifecycle through the real shaping delegate.
Requires `BASHY_REAL_AGENT_E2E=1`, `SHAPING_SMOKE_AGENT=TOOL:MODEL`, and
`SHAPING_SMOKE_BUDGET_NOTE`; one generation, bounded by
`SHAPING_SMOKE_AGENT_SECONDS` (default 600). Browser checks are mandatory.
Use a claimed test host with private provider-login references. See
examples/shaping/hello-world/e2e-matrix.md for setup and evidence.
Effects: exec, net, read, write, spend

```bash
set -eu
: "${SHAPING_SMOKE_AGENT:?select one probed working agent}"
BASHY_BIN="${BASHY_SMOKE_BIN:-${BIN_DIR:-bin}/bashy}" \
  bash examples/shaping/hello-world/e2e-agent.sh --release-gate "$SHAPING_SMOKE_AGENT"
```

### fmtcheck
The formatting gate. **Reports; never rewrites** — and that is the whole
design, not caution. gofmt changes doc-comment TEXT as well as whitespace:
godoc's legacy typographic substitution turns a pair of ASCII single-quotes
into a curly closing quote. That has already silently corrupted the comment on
`sortTrapListings` in `tools/bash53suite/main.go`, which quotes the empty-string
argument of a trap listing — leaving a signal-fidelity harness documenting shell
syntax that does not exist. An auto-fixing gate lands that class of change
unreviewed, wearing the disguise reviewers skim past.

So the gate fails and a human decides. When a file legitimately cannot take
gofmt's output, restructure it — move the literal into an indented doc-comment
code block, where the characters survive verbatim. That file is the worked
example.

The body delegates to `scripts/fmtcheck.sh`, which is also what the CI ubuntu
leg runs. One script, two callers. Tracked `.go` files only.

It also checks that the generated `Makefile` still matches this file — the
Makefile is a forward-only projection of these targets, so regenerate it with
`bashy dag --makefile` instead of editing it.

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
scripts/fmtcheck.sh
"$BASHY_EXE" dag --makefile --check
```

### test-podman
Build a platform-appropriate bashy Podman engine binary and smoke-test the
container path. This target is intentionally runnable on every platform:
Linux/macOS run the engine build directly; Windows builds the WSL-backed remote
engine (`bashy_engines remote containers_image_openpgp`). If the host substrate
is not ready yet (for example Windows has just enabled WSL/VMP and needs a
reboot, or Hyper-V is selected but not enabled), the target reports a SKIP with
the reason instead of failing unrelated DAG runs. Set
`CONTAINERS_MACHINE_PROVIDER=hyperv` to exercise Hyper-V on Windows instead of
the default WSL provider.
Effects: cred, exec, net, read, write

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
goos="$("$BASHY_EXE" go env GOOS)"
ext=""
[ "$goos" = windows ] && ext=.exe
tags="bashy_engines"
[ "$goos" = windows ] && tags="bashy_engines remote containers_image_openpgp"

if [ -d ../yoke/.git ]; then
  "$BASHY_EXE" git -C ../yoke submodule update --init external/ollama/src external/podman/src || true
fi

mkdir -p bin
engine="bin/bashy-podman-test${ext}"
BASHY_EXE="$BASHY_EXE" "$BASHY_EXE" scripts/build-bashy-artifact.sh "$engine" "-w" "$tags"

machine_list="bin/bashy-podman-machine-list.txt"
info_log="bin/bashy-podman-info.txt"
"$engine" podman machine list >"$machine_list"
if "$engine" podman info >"$info_log" 2>&1; then
  "$engine" podman run --rm docker.io/library/alpine:3.20 sh -c 'echo bashy-podman-ok'
else
  if grep -Eiq 'wsl2 setup|reboot windows|automatic setup failed|cannot connect to podman|no podman found|not ready|hyper-?v|elevat|administrator' "$info_log"; then
    echo "SKIP: bashy podman substrate is not ready on this host"
    sed -n '1,80p' "$info_log"
    exit 0
  fi
  cat "$info_log"
  exit 1
fi
```

### dist
Build independent source-owned release products in the locked previous-release
image, with warm caches, bounded target parallelism and measured stages. Package
34 assets under `dist/assets`; keep `dist/release-assets.json` outside that set.
The source root and exact commit/tag inputs are explicit. No tags or publication.
`DIST_SOURCE_ROOT` contains clean `bashy`, `bash`, `outpost`, and `yoke` Git
checkouts plus `dist-inputs.json`: `{"tag":"vX.Y.Z-rc.N-dev","sources":{...}}`,
where each source name maps to `{"path":"relative-checkout","commit":"full-sha"}`.
The default is two build target jobs and four independent packaging target
workers sharing the same eight-CPU container and 300-second wall budget.
RPM file lists are read by bashy's own `tools/pkglist`; nothing is staged on
the host and no package manager runs (Sprint 227).
Windows ARM64 retains the existing no-runner profile; other targets embed their
own verified signed runner. Optional signing keeps the existing explicit unsigned
status when credentials are absent. For native signing with credentials, run
`DIST_STAGE=build bashy dag dist-image`, sign the staged Darwin files using
`scripts/sign-darwin-release.sh`, then `DIST_STAGE=package bashy dag dist-image`
inside the locked image; the original wall clock continues across this handoff.
The signer writes `dist/metadata/signature-status/darwin-arm64.json`. Stage times
and failure logs are retained. A five-minute result is established only by an
actual candidate run and the separately measured upload handoff.
This is the host side: it runs the mandatory preflight (mode `dist`, through
`image-run`) and then `dist-image` in the locked image. Inside the image it
hands over to `dist-image`. Dry run: `bashy dag --dry-run dist`.
Effects: exec, net, read, write

```bsh
echo 'dist: preflight (dist), then dist-image in the locked image; inside the image, dist-image directly' >&2
set -eu
source_root=${DIST_SOURCE_ROOT:?set DIST_SOURCE_ROOT to the prepared immutable source root}
if [[ ${BASHY_BUILD_RUN:-} == 1 ]]; then
  "$BASHY" dag dist-image
  exit
fi
[[ ${DIST_STAGE:-all} == all ]] || { echo "staged signing handoff must run inside the locked image" >&2; exit 2; }
[[ -z ${DIST_ARGS:-} ]] || { echo "run staged build/package options inside the locked image" >&2; exit 2; }
here=${BASHY_BUILD_HOME:-$PWD/tools/bashy-build}
export BASHY_BUILD_CPUS=8
export BASHY_BUILD_PREFLIGHT_MODE=dist
BASHY_BUILD_HOME="$here" "$BASHY" dag --quiet --no-journal -f "$here/../../dag.md" image-run RUN_SRC="$source_root" RUN_CMD='cd /work/bashy && DIST_SOURCE_ROOT=/work /bashy dag dist-image'
```

### dist-image
The in-image half of `dist`: the Go release driver (`tools/release`, built once
and cached by `scripts/go-tool.sh`) builds and packages the candidate from
`DIST_SOURCE_ROOT/dist-inputs.json`. `DIST_STAGE=build|package` selects one side
of the signing handoff; `DIST_ARGS` passes extra driver options. Refuses to run
outside the official build-image runner.
Effects: exec, net, read, write

```bsh
# in image: tools/release dist builds and packages DIST_SOURCE_ROOT/dist-inputs.json
set -eu
source_root=${DIST_SOURCE_ROOT:?set DIST_SOURCE_ROOT to the prepared immutable source root}
[[ ${BASHY_BUILD_RUN:-} == 1 ]] || { echo "dist-image runs inside the locked image; on the host run: bashy dag dist" >&2; exit 2; }
[[ -f $source_root/dist-inputs.json ]] || { echo 'dist-inputs.json missing' >&2; exit 2; }
stage_args=()
case ${DIST_STAGE:-all} in
  all) ;;
  build) stage_args=(--build-only) ;;
  package) stage_args=(--package-only) ;;
  *) echo "DIST_STAGE must be all, build, or package" >&2; exit 2 ;;
esac
extra_args=()
[[ -z ${DIST_ARGS:-} ]] || read -r -a extra_args <<< "$DIST_ARGS"
"$BASHY" scripts/go-tool.sh release dist --repo "$PWD" --inputs "$source_root/dist-inputs.json" "${stage_args[@]}" "${extra_args[@]}"
```

### dist-plan
Inspect the immutable-source/platform/budget inputs without building or publishing.
(Builds and caches the Go release tool in bin/.tools on first use.)
Effects: exec, read, write

```bsh
echo 'dist-plan: print the dist plan from DIST_SOURCE_ROOT/dist-inputs.json; builds nothing' >&2
set -eu
"$BASHY" scripts/go-tool.sh release dist --plan --inputs "${DIST_SOURCE_ROOT:?set DIST_SOURCE_ROOT to the prepared immutable source root}/dist-inputs.json"
```

### contained-gate
The per-merge contained gate, gate-host side: the bashy-only build environment
exercised on every merge to main, so a gap shows the day it lands. Run from
the root of the checkout under test; the exit status is the verdict.

1. `warm` — in the locked image, with network: download the Go modules the
   candidate pins into the cache volume (and the pinned nFPM), so a pin bump
   does not fail the sealed steps. `GATE_WARM=0` skips it on a preloaded runner.
2. `preflight-build` — sealed: build the candidate's own preflight tool for
   this host. `BASHY_BUILD_PREFLIGHT=FILE` uses a staged one instead.
3. `preflight` — mode `dist`, mandatory, then sealed (`--network=none`) in the
   locked image: `build` the static linux bashy from the checkout, `vet`, `test`.
4. `image` and `airgap` — on the host: wrap that binary `FROM scratch` and
   prove every row of `docs/airgap-image.md` through `bashy podman`.

The sealed inventory step writes `gate-out/independence.json` and mirrors it
to the retained log as `independence-json:`. For a regression comparison set
`GATE_IMAGE_ARGS=INDEPENDENCE_BASELINE=/work/previous.json` after staging the
previous accepted contained report in the prepared root as `previous.json`.

The engine is the podman bashy pins. PATH is not scrubbed: on Linux
`bashy podman` runs its pinned engine whatever else is installed, and the
preflight refuses `BASHY_OCI`, `BASHY_PODMAN_SYSTEM` or `CONTAINER_HOST`
pointing elsewhere. No usable engine is a failure here, never a skip.

The source root (`GATE_SOURCE_ROOT`, else `DIST_SOURCE_ROOT`, else the parent
directory) is the layout the dist preflight reads: clean checkouts `bashy`
(this one), `bash`, `outpost` and `yoke` beside it, and `dist-inputs.json`.
`bashy dag merge-gate` prepares it for each commit. `GATE_ARCH` (default
amd64) names the image architecture; `GATE_IMAGE_ARGS` passes extra
`VAR=value` operands to `contained-gate-image`. Each step announces itself as
`contained-gate: step NAME`, which is how the ledger names a failing step.
Dry run: `bashy dag --dry-run contained-gate`.
Effects: cred, exec, net, persist, read, write

```bsh
echo 'contained-gate: warm, preflight-build, preflight (dist) + sealed build/vet/test in the locked image, then image + airgap through bashy podman' >&2
set -eu
fail() { echo "contained-gate: $*" >&2; exit 1; }
step() { echo "contained-gate: step $1" >&2; }
[[ ${BASHY_BUILD_RUN:-} != 1 ]] || fail "this is the gate-host side; inside the image run: bashy dag contained-gate-image GATE_STAGE=check"
repo=$(pwd -P)
[[ -f $repo/dag.md && -f $repo/tools/bashy-build/image.lock ]] ||
  fail "run from the root of the bashy checkout under test ($repo has no dag.md and tools/bashy-build/image.lock)"
source_root=${GATE_SOURCE_ROOT:-${DIST_SOURCE_ROOT:-$repo/..}}
source_root=$(CDPATH= cd -P "$source_root" && pwd) || fail "no source root $source_root: set GATE_SOURCE_ROOT to the prepared source root"
[[ -f $source_root/dist-inputs.json ]] ||
  fail "no dist-inputs.json in $source_root: the dist preflight needs the bashy, bash, outpost and yoke checkouts and their commits; prepare one with: bashy dag merge-gate MERGE_GATE_ARGS='run -sha COMMIT'"
[[ $repo == "$source_root"/* ]] || fail "the checkout $repo is not inside the source root $source_root"
rel=${repo#"$source_root"/}
arch=${GATE_ARCH:-amd64}
case $("$BASHY" uname -s) in
  Linux) host_os=linux ;;
  Darwin) host_os=darwin ;;
  *) fail "unsupported gate host $("$BASHY" uname -s): the contained gate runs on Linux" ;;
esac
case $("$BASHY" uname -m) in
  x86_64|amd64) host_arch=amd64 ;;
  aarch64|arm64) host_arch=arm64 ;;
  *) fail "unsupported gate host architecture $("$BASHY" uname -m)" ;;
esac
out=$source_root/gate-out
"$BASHY" mkdir -p "$out"
export BASHY_BUILD_HOME=$repo/tools/bashy-build
image_run() {
  "$BASHY" dag --quiet --no-journal -f "$repo/dag.md" image-run RUN_SRC="$source_root" RUN_CMD="cd /work/$rel && /bashy dag --quiet --no-journal contained-gate-image GATE_STAGE=$1 GATE_ARCH=$arch GATE_HOST_OS=$host_os GATE_HOST_ARCH=$host_arch ${GATE_IMAGE_ARGS:-}"
}

if [[ ${GATE_WARM:-1} != 0 ]]; then
  step warm
  ( export BASHY_BUILD_PREFLIGHT_MODE= BASHY_BUILD_OFFLINE=0 BASHY_OFFLINE=0; image_run warm ) ||
    fail "the cache warm-up failed: the runner needs network for it, or run with GATE_WARM=0 on a runner whose cache volume is preloaded"
fi

preflight=${BASHY_BUILD_PREFLIGHT:-}
if [[ -z $preflight ]]; then
  step preflight-build
  ( export BASHY_BUILD_PREFLIGHT_MODE= BASHY_BUILD_OFFLINE=1; image_run preflight-build ) ||
    fail "the candidate's preflight tool did not build in the sealed image"
  preflight=$out/bashy-build-preflight
  [[ -x $preflight ]] || fail "the sealed build left no $preflight"
fi

step preflight
( export BASHY_BUILD_PREFLIGHT_MODE=dist BASHY_BUILD_PREFLIGHT="$preflight" BASHY_BUILD_OFFLINE=1 BASHY_BUILD_CPUS="${GATE_CPUS:-8}"; image_run check ) ||
  fail "the preflight or a sealed step failed; the last 'contained-gate: step' line above names it"

bin=$out/bashy-linux-$arch
[[ -x $bin ]] || fail "the sealed build left no $bin"
step image
head=$("$BASHY" git -C "$repo" rev-parse HEAD)
tag=localhost/bashy:gate-${head:0:12}-linux-$arch
if [[ -n ${BASHY_OCI:-} ]]; then read -r -a oci <<< "$BASHY_OCI"; else oci=("$BASHY" podman); fi
"${oci[@]}" --version >&2 || fail "the engine does not start: ${oci[*]} --version"
BASHY_SCRATCH_BIN="$bin" BASHY_OCI="${oci[*]}" "$BASHY" self image --arch "$arch" --version "gate-${head:0:12}" --tag "$tag" >&2 ||
  fail "bashy self image could not wrap $bin"

step airgap
log=$out/airgap.log
status=0
AIRGAP_IMAGE="$tag" BASHY="$BASHY" BASHY_OCI="${oci[*]}" LC_ALL=C "$BASHY" "$repo/scripts/airgap-container-smoke.sh" > "$log" 2>&1 || status=$?
"$BASHY" cat "$log" >&2
"${oci[@]}" rmi "$tag" >/dev/null 2>&1 || :
[[ $status == 0 ]] || fail "the airgap smoke failed (status $status): its FAIL rows are above and in $log"
passed=0
while IFS= read -r line; do
  if [[ $line == 'airgap: PASS' ]]; then passed=1; fi
done < "$log"
[[ $passed == 1 ]] || fail "the airgap smoke did not run its rows (a SKIP for want of an engine is a failure of this gate); see $log"
echo "contained-gate: PASS ${head:0:12}" >&2
```

### contained-gate-image
The in-image half of `contained-gate`, one stage per run, from the candidate
checkout at `/work/<checkout>`; artifacts go to `gate-out` beside it.
`GATE_STAGE=warm` downloads the modules of the candidate, its nested tool
modules and the sibling sources, and installs the nFPM the dist driver pins
(the only stage with network). `GATE_STAGE=preflight-build` compiles
`tools/bashy-build/preflight` for the gate host. `GATE_STAGE=check` builds the
static linux bashy (`build-bashy-scratch`), then runs `go vet` on
`GATE_VET_PKGS` and `go test` on `GATE_TEST_PKGS` — defaults chosen to stay
cheap: the two shell entry points and the build tooling, plus the merge-gate
poller's own module. Refuses to run outside the build-image runner.
Effects: cred, exec, net, read, write

```bsh
# in image: GATE_STAGE=warm | preflight-build | check, from the candidate checkout
set -eu
fail() { echo "contained-gate-image: $*" >&2; exit 1; }
step() { echo "contained-gate: step $1" >&2; }
[[ ${BASHY_BUILD_RUN:-} == 1 ]] || { echo "contained-gate-image runs inside the locked image; on the gate host run: bashy dag contained-gate" >&2; exit 2; }
[[ -f go.mod && -f dag.md ]] || fail "run from the candidate checkout (no go.mod and dag.md in $PWD)"
arch=${GATE_ARCH:-amd64}
out=$(CDPATH= cd -P .. && pwd)/gate-out
"$BASHY" mkdir -p "$out"
export GOWORK=off CGO_ENABLED=0
case ${GATE_STAGE:-} in
  warm)
    step warm
    [[ ${BASHY_OFFLINE:-0} != 1 ]] || fail "the warm stage downloads modules and cannot run sealed"
    for dir in . tools/release tools/releaseeligibility tools/mergegate yoke ../bash ../bash/cmd ../outpost ../yoke/external/otel; do
      [[ -f $dir/go.mod ]] || continue
      echo "contained-gate: go mod download in $dir" >&2
      go -C "$dir" mod download
    done
    pin=
    pin_line='NfpmVersion[[:space:]]*=[[:space:]]*"(v[0-9]+\.[0-9]+\.[0-9]+)"'
    while IFS= read -r line; do
      if [[ $line =~ $pin_line ]]; then pin=${BASH_REMATCH[1]}; fi
    done < tools/release/dist.go
    [[ -n $pin ]] || fail "tools/release/dist.go pins no NfpmVersion"
    tools=${GOCACHE%/*}/dist-tools
    have=
    if [[ -x $tools/nfpm ]]; then have=$(go version -m "$tools/nfpm"); fi
    if [[ $have != *"github.com/goreleaser/nfpm/v2"*"$pin"* ]]; then
      "$BASHY" mkdir -p "$tools"
      GOBIN="$tools" go install "github.com/goreleaser/nfpm/v2/cmd/nfpm@$pin"
    fi
    ;;
  preflight-build)
    step preflight-build
    GOOS="${GATE_HOST_OS:-linux}" GOARCH="${GATE_HOST_ARCH:-amd64}" go build -trimpath -o "$out/bashy-build-preflight" ./tools/bashy-build/preflight
    ;;
  check)
    step build
    head=$("$BASHY" git rev-parse HEAD)
    "$BASHY" dag --quiet --no-journal build-bashy-scratch BASHY_SCRATCH_GOARCH="$arch" BASHY_SCRATCH_ARTIFACT="$out/bashy-linux-$arch" BUILD_ID="${head:0:7}"
    step inventory
    go run ./tools/bashy-build/inputs -out "$out/independence.json" -baseline "${INDEPENDENCE_BASELINE:-}"
    step vet
    read -r -a vet_pkgs <<< "${GATE_VET_PKGS:-./cmd/bashy ./cmd/sh ./tools/bashy-build/...}"
    go vet "${vet_pkgs[@]}"
    go -C tools/mergegate vet ./...
    step test
    read -r -a test_pkgs <<< "${GATE_TEST_PKGS:-./tools/bashy-build/preflight/...}"
    BASHY="$BASHY" go test -count=1 "${test_pkgs[@]}"
    # The poller's tests drive bashy git. Run them with the candidate just
    # built when the image can execute it: the image's own bashy is the
    # previous release and lacks what the candidate's poller relies on.
    poller_bashy=$BASHY
    [[ $(go env GOHOSTARCH) != "$arch" ]] || poller_bashy=$out/bashy-linux-$arch
    BASHY="$poller_bashy" go -C tools/mergegate test -count=1 ./...
    ;;
  *) fail "GATE_STAGE must be warm, preflight-build or check, got '${GATE_STAGE:-}'" ;;
esac
```

### merge-gate-setup
Install or verify the Windows gate host's five-minute WSL poller. Use private
configuration for BASHY_RELEASE_GATE_HOST, GATE_WSL_DISTRO, GATE_WORK_ROOT,
GATE_POLLER (stage the Linux build of tools/mergegate), GATE_RUNNER_SOURCE
(staged Linux Bashy) and GATE_RUNNER_SHA256. Use absolute WSL paths without
spaces. Run as the gate account with its WSL distribution registered and an
interactive logon for the scheduled task. GATE_SETUP_MODE=install registers
the task. The default check mode leaves it alone. Both require a completed
green verdict in the last day. Check again after the first poll on a new host.
Failures appear in the DAG output with the commit, failing step and log path.
GitHub status posting stays disabled.
Effects: exec, net, read, write

```bsh
echo 'merge-gate-setup: check or install the scheduled WSL poller' >&2
set -euo pipefail
: "${BASHY_RELEASE_GATE_HOST:?private Windows gate SSH target required}"
. scripts/release-ssh.sh
export GATE_WSL_DISTRO GATE_WORK_ROOT GATE_POLLER GATE_RUNNER_SOURCE GATE_RUNNER_SHA256 GATE_SETUP_MODE
command_line=$("$BASHY" scripts/go-tool.sh mergegate schedule)
release_ssh merge-gate-setup "$BASHY_RELEASE_GATE_HOST" "$command_line"
```

### merge-gate
The merge-gate poller (`tools/mergegate`): every five minutes it fetches
origin main through bashy's native git and runs `bashy dag contained-gate` on
each new first-parent commit, in a fresh checkout under its work root, one
gate at a time. One JSON ledger entry and one log per commit; with
`BASHY_MERGE_GATE_STATUS_TOKEN_FILE` set it posts the commit status
`bashy/contained-gate`. `MERGE_GATE_ARGS` is the poller's command line
(default `serve`): `once`, `run -sha COMMIT`, `ledger`, `-h`. The service
unit is `tools/mergegate/merge-gate.service.yaml`; how to read the ledger is
in `tools/bashy-build/README.md`.
(Builds and caches the poller in bin/.tools on first use.)
Effects: exec, net, read, write

```bsh
echo 'merge-gate: run the merge-gate poller (tools/mergegate) with MERGE_GATE_ARGS, default serve' >&2
set -eu
read -r -a gate_args <<< "${MERGE_GATE_ARGS:-serve}"
"$BASHY" scripts/go-tool.sh mergegate "${gate_args[@]}"
```

### image-run
The one entry point for builds and tests: run `RUN_CMD` in the official build
image named by `tools/bashy-build/image.lock`, through `bashy oci`, with
`RUN_SRC` mounted at /work (chowned to the image's unprivileged user).

    bashy dag image-run RUN_SRC=DIR RUN_CMD='go test ./...'

Go module and build caches live in a named volume on this runner and are reused
by every run, so nothing is downloaded twice; the volume hides the image's cache
directories, so each run creates them inside it first. The image is run by the
lock's unique tag after its digest is verified: a mismatch never falls back to a
pull. `BASHY_BUILD_PREFLIGHT_MODE=roll|dist|gate` makes the preflight mandatory
(`BASHY_BUILD_PREFLIGHT` names the executable; `=off` is the logged emergency
bypass). `BASHY_BUILD_OFFLINE=1` (or `BASHY_OFFLINE=1`) seals the run: no
network, and Go resolves modules only from the preloaded cache.
`BASHY_BUILD_CPUS=N` caps CPUs and parallel go packages. `bashy dag` reports any
failure as status 1, so the container's own exit status is written to
`BASHY_BUILD_STATUS_FILE` when that is set (`tools/bashy-build/run.sh` returns it).
Effects: exec, net, read, write

```bsh
# verify the locked image digest, then: oci run … RUN_SRC:/work … RUN_CMD
set -eu
fail() { echo "bashy-build run: $*" >&2; exit 1; }
here=${BASHY_BUILD_HOME:-$PWD/tools/bashy-build}
lock=${BASHY_BUILD_LOCK:-$here/image.lock}
[[ -f $lock ]] || fail "no image lock: $lock (run from the bashy checkout or set BASHY_BUILD_HOME)"
lock_get() {
  local key value
  while IFS='=' read -r key value; do
    if [[ $key == "$1" ]]; then printf '%s\n' "$value"; return 0; fi
  done < "$lock"
  return 0
}
[[ -n ${RUN_SRC:-} && -n ${RUN_CMD:-} ]] || fail "usage: bashy dag image-run RUN_SRC=DIR RUN_CMD='COMMAND...'"
src=$(CDPATH= cd -P "$RUN_SRC" && pwd) || fail "no source directory: $RUN_SRC"

preflight_mode=${BASHY_BUILD_PREFLIGHT_MODE:-}
if [[ -n $preflight_mode ]]; then
  if [[ ${BASHY_BUILD_PREFLIGHT:-} == off ]]; then
    echo "bashy-build run: WARNING: preflight disabled for $preflight_mode by BASHY_BUILD_PREFLIGHT=off" >&2
    preflight_mode=
  else
    preflight=${BASHY_BUILD_PREFLIGHT:-$here/../../bin/bashy-build-preflight}
    [[ -x $preflight ]] || fail "missing preflight executable: $preflight (see tools/bashy-build/README.md)"
    "$preflight" -mode "$preflight_mode" -repo "$here/../.." -lock "$lock" -source "$src" >&2
  fi
fi

image=$(lock_get image)
digest=$(lock_get image_digest)
[[ -n $image ]] || fail "image.lock names no image"
[[ -n $digest ]] || fail "image.lock names no image_digest"
if [[ -n ${BASHY_OCI:-} ]]; then read -r -a oci <<< "$BASHY_OCI"; else oci=("$BASHY" oci); fi
# Run by the lock's unique tag and verify its digest: a local image is not
# reliably found by name@digest, and a mismatch must never fall back to a pull.
ref=$image
have=$("${oci[@]}" image inspect --format '{{.Digest}}' "$image" 2>/dev/null) ||
  fail "the locked image $image is not on this runner; build it with: bashy dag roll"
[[ $have == "$digest" ]] || fail "$image is $have, but the lock says $digest"
volume=${BASHY_BUILD_CACHE_VOLUME:-bashy-build-cache}
if ! "${oci[@]}" volume exists "$volume" 2>/dev/null; then
  [[ -z $preflight_mode && ${BASHY_BUILD_CACHE_REQUIRED:-0} != 1 ]] ||
    fail "preloaded cache volume disappeared: $volume"
  "${oci[@]}" volume create "$volume" >/dev/null
fi

# --init: PID 1 is a real init that reaps orphans. Without it PID 1 is
# bashy, killed grandchildren linger as zombies and look alive, and every
# process-group kill test fails in the image (yoke agentpty, chat, cligw,
# dag signal; passes with --init).
#
# podman-init starts its child with SIGTSTP, SIGTTIN and SIGTTOU blocked, and
# a blocked mask is inherited across exec: bashy, like bash, keeps it and
# every test process got it (a background terminal read then fails with EIO
# instead of stopping; bashy internal/cli job-control tests failed). The
# entrypoint shell (/bin/sh: bashy itself in the bashy-based image) forks
# bashy rather than exec-ing it, because an exec keeps the blocked mask. Its
# exit status is bashy's. Both go away when bashy reaps as PID 1 (Sprint 653 R9).
run_args=(--rm --init --pull=never -v "$volume:/var/cache/bashy-build:U" -v "$src:/work:U" -w /work -e BASHY_BUILD_RUN=1)
if [[ -n $preflight_mode ]]; then
  run_args+=(-e "BASHY_BUILD_PREFLIGHT_MODE=$preflight_mode")
fi
if [[ ${BASHY_BUILD_OFFLINE:-0} == 1 || ${BASHY_OFFLINE:-0} == 1 ]]; then
  # Sealed: no network, and Go must find every module in the preloaded cache
  # (GOPROXY=off names a missing one instead of trying the network).
  run_args+=(--network=none -e BASHY_OFFLINE=1 -e GOTOOLCHAIN=local -e GOPROXY=off)
fi
if [[ -n ${BASHY_ARTIFACTS_MOUNT:-} ]]; then
  artifacts_abs=$(CDPATH= cd -P "$BASHY_ARTIFACTS_MOUNT" && pwd) || fail "no artifacts directory: $BASHY_ARTIFACTS_MOUNT"
  run_args+=(-v "$artifacts_abs:/var/lib/bashy/artifacts:ro" -e BASHY_ARTIFACTS_DIR=/var/lib/bashy/artifacts)
fi
if [[ -n ${BASHY_GO_TARBALL:-} && -f ${BASHY_GO_TARBALL:-} ]]; then
  tar_dir=$(CDPATH= cd -P "$(dirname "$BASHY_GO_TARBALL")" && pwd) || fail "no tarball directory: $BASHY_GO_TARBALL"
  tar_abs="$tar_dir/$(basename "$BASHY_GO_TARBALL")"
  run_args+=(-v "$tar_abs:/var/cache/bashy-go-tarball.tgz:ro" -e BASHY_GO_TARBALL=/var/cache/bashy-go-tarball.tgz)
fi
if [[ -n ${BASHY_BUILD_OUT:-} ]]; then
  run_args+=(-v "$BASHY_BUILD_OUT:/out:U")
fi
if [[ -n ${BASHY_BUILD_CPUS:-} ]]; then
  # One run is capped at N CPUs and N parallel go packages, so several runs
  # can share a runner without starving each other.
  run_args+=(--cpus "$BASHY_BUILD_CPUS" -e "GOFLAGS=-p=$BASHY_BUILD_CPUS")
fi
status=0
"${oci[@]}" run "${run_args[@]}" --entrypoint /bin/sh "$ref" -c '/bashy -c "$1"' dash \
  'mkdir -p "$GOMODCACHE" "$GOCACHE" "$GOTMPDIR" ${BASHY_ADAPTER_CACHE:+"$BASHY_ADAPTER_CACHE"} && '"$RUN_CMD" || status=$?
[[ -z ${BASHY_BUILD_STATUS_FILE:-} ]] || printf '%s\n' "$status" > "$BASHY_BUILD_STATUS_FILE"
exit "$status"
```

### roll-args
First step of the rolling chain (`roll`, `roll-seed`): validate `VERSION` and
`SOURCES` (a roll) or `BINARY` (a seed), read the pins from
`tools/bashy-build/image.lock`, and stage them in a fresh build context
(`BASHY_BUILD_CTX`, default `$TMPDIR/bashy-build-roll-VERSION`) that the later
steps read. Starts no engine and downloads nothing.
Effects: read, write

```bsh
echo 'roll-args: validate VERSION and SOURCES|BINARY, read image.lock, stage the build context' >&2
set -eu
fail() { echo "bashy-build build: $*" >&2; exit 1; }
usage="usage: bashy dag roll VERSION=NEW_VERSION SOURCES=DIR | bashy dag roll-seed VERSION=VERSION BINARY=FILE"
version=${VERSION:-}
[[ -n $version ]] || fail "$usage"
here=${BASHY_BUILD_HOME:-$PWD/tools/bashy-build}
lock=${BASHY_BUILD_LOCK:-$here/image.lock}
sources=
binary=
if [[ -n ${SOURCES:-} && -z ${BINARY:-} ]]; then
  mode=roll
  sources=$(CDPATH= cd -P "$SOURCES" && pwd) || fail "no sources: $SOURCES"
elif [[ -n ${BINARY:-} && -z ${SOURCES:-} ]]; then
  mode=seed
  [[ -x $BINARY ]] || fail "no executable: $BINARY"
  binary=$(CDPATH= cd -P "$(dirname "$BINARY")" && pwd)/$(basename "$BINARY")
else
  fail "$usage"
fi
[[ -f $lock ]] || fail "no image lock: $lock (run from the bashy checkout or set BASHY_BUILD_HOME)"
lock_get() {
  local key value
  while IFS='=' read -r key value; do
    if [[ $key == "$1" ]]; then printf '%s\n' "$value"; return 0; fi
  done < "$lock"
  return 0
}
# Sealed build: no network in any container (BASHY_BUILD_OFFLINE=1; the older
# BASHY_OFFLINE=1 spelling still selects it). The host's own bashy is not
# sealed by this switch: it stages the pre-seeded inputs.
sealed=0
if [[ ${BASHY_BUILD_OFFLINE:-0} == 1 || ${BASHY_OFFLINE:-0} == 1 ]]; then sealed=1; fi
go_version=$(lock_get go_version)
go_source_sha256=$(lock_get go_source_sha256)
go_sha256_amd64=$(lock_get go_sha256_amd64)
go_sha256_arm64=$(lock_get go_sha256_arm64)
base_image=localhost/bashy-base:$version
image=localhost/bashy-build:$version-go$go_version
previous=
previous_image=
previous_digest=
if [[ $mode == roll ]]; then
  previous=$(lock_get bashy_version)
  previous_image=$(lock_get image)
  previous_digest=$(lock_get image_digest)
fi
tmp=${TMPDIR:-/tmp}
ctx=${BASHY_BUILD_CTX:-${tmp%/}/bashy-build-roll-$version}
rm -rf "$ctx"
mkdir -p "$ctx"
for name in mode version sources binary here lock sealed go_version go_source_sha256 go_sha256_amd64 go_sha256_arm64 \
  base_image image previous previous_image previous_digest; do
  printf '%s=%q\n' "$name" "${!name}"
done > "$ctx/env"
echo "bashy-build build: $mode $version (context $ctx)" >&2
```

### roll-preflight
A roll runs the release preflight (`bin/bashy-build-preflight -mode roll`) before
any engine starts, and fails closed when the executable is missing or reports a
failure. `BASHY_BUILD_PREFLIGHT` names an executable staged elsewhere;
`BASHY_BUILD_PREFLIGHT=off` is the emergency bypass and prints a warning naming
the skipped lane. A seed packages an already released binary: nothing to check.
Requires: roll-args
Effects: exec, read

```bsh
echo 'roll-preflight: roll: bin/bashy-build-preflight -mode roll (mandatory; BASHY_BUILD_PREFLIGHT=off warns and skips)' >&2
set -eu
fail() { echo "bashy-build build: $*" >&2; exit 1; }
tmp=${TMPDIR:-/tmp}
ctx=${BASHY_BUILD_CTX:-${tmp%/}/bashy-build-roll-${VERSION:?}}
. "$ctx/env"
if [[ $mode != roll ]]; then exit 0; fi
if [[ ${BASHY_BUILD_PREFLIGHT:-} == off ]]; then
  echo "bashy-build build: WARNING: preflight disabled for roll by BASHY_BUILD_PREFLIGHT=off" >&2
else
  preflight=${BASHY_BUILD_PREFLIGHT:-$here/../../bin/bashy-build-preflight}
  [[ -x $preflight ]] || fail "missing preflight executable: $preflight (see tools/bashy-build/README.md)"
  BASHY_BUILD_PREFLIGHT_MODE=roll "$preflight" -mode roll -repo "$here/../.." -lock "$lock" -source "$sources" >&2
fi
```

### roll-payload
The image's bashy. A seed copies the released `BINARY` as it shipped. A roll
compiles the new version strictly upon the previous one: the previous release
(the locked image's shell, through `image-run`) builds it with bashy's own
`build-bashy-scratch` target (no make: `make` is shadowed by a stub that fails),
the static scratch profile stamped with version and commit. Across a
`go_version` bump the checksum-locked Go SDK is staged into the builder's tree
cache first (`BASHY_GO_TARBALL`, a `file://` `BASHY_GO_DL_BASE`, or a download
that a sealed build refuses).
Requires: roll-preflight
Effects: exec, net, read, write

```bsh
echo 'roll-payload: roll: the previous image runs `bashy dag build-bashy-scratch` on SOURCES/bashy; seed: copy BINARY' >&2
set -eu
fail() { echo "bashy-build build: $*" >&2; exit 1; }
tmp=${TMPDIR:-/tmp}
ctx=${BASHY_BUILD_CTX:-${tmp%/}/bashy-build-roll-${VERSION:?}}
. "$ctx/env"
sha256_file() { local out; out=$("$BASHY" sha256sum "$1"); printf '%s\n' "${out%% *}"; }
mkdir -p "$ctx/rootfs"
if [[ $mode == seed ]]; then
  # The start of the chain: a released binary, packaged as it shipped.
  cp "$binary" "$ctx/rootfs/bashy"
  printf 'built_with=%q\n' "released-binary:sha256:$(sha256_file "$binary")" >> "$ctx/env"
  exit 0
fi
[[ -n $previous_digest ]] || fail "the lock has no image_digest for $previous; seed or roll it first"
build_id=
if [[ -f $sources/commits.txt ]]; then
  while IFS='=' read -r key value; do
    if [[ $key == bashy_commit ]]; then build_id=${value:0:7}; break; fi
  done < "$sources/commits.txt"
fi
if [[ -z ${BASHY_GO_TARBALL:-} ]]; then
  case ${BASHY_GO_DL_BASE:-} in
    file://*)
      BASHY_GO_TARBALL=${BASHY_IMAGE_GO_TARBALL:-}
      mirrored=${BASHY_GO_DL_BASE#file://}/go$go_version.linux-amd64.tar.gz
      if [[ -z $BASHY_GO_TARBALL && -f $mirrored ]]; then BASHY_GO_TARBALL=$mirrored; fi ;;
    *) BASHY_GO_TARBALL=${BASHY_IMAGE_GO_TARBALL:-} ;;
  esac
  export BASHY_GO_TARBALL
fi
if [[ -n ${BASHY_GO_TARBALL:-} ]]; then
  [[ -f $BASHY_GO_TARBALL ]] || fail "missing BASHY_GO_TARBALL: $BASHY_GO_TARBALL"
  case "${BASHY_GO_ARCH:-$(uname -m)}" in
    x86_64|amd64) want_go_sum=$go_sha256_amd64 ;;
    aarch64|arm64) want_go_sum=$go_sha256_arm64 ;;
    *) fail "unsupported arch ${BASHY_GO_ARCH:-$(uname -m)}" ;;
  esac
  got_go_sum=$(sha256_file "$BASHY_GO_TARBALL")
  [[ $got_go_sum == "$want_go_sum" ]] || fail "BASHY_GO_TARBALL sha256 $got_go_sum != locked $want_go_sum"
fi
if [[ $sealed == 1 ]]; then export BASHY_BUILD_OFFLINE=1; fi
# Released bashy never assumes GNU make to build itself: make is shadowed
# by a stub that fails, so any make call in the self-build breaks loudly.
# When rolling across a go_version bump, the previous release's image carries
# the older Go SDK; stage the checksum-locked go_version SDK into binmgr's
# tree cache so `bashy go` inside the builder uses the locked target SDK.
go_dl_base=${BASHY_GO_DL_BASE:-https://go.dev/dl}
BASHY_BUILD_HOME="$here" BASHY_BUILD_PREFLIGHT_MODE= BASHY_BUILD_CACHE_REQUIRED=1 "$BASHY" dag --quiet --no-journal -f "$here/../../dag.md" image-run RUN_SRC="$sources" RUN_CMD="set -eu
no_make=\$(mktemp -d)
trap 'rm -rf \"\$no_make\"' EXIT
printf '#!/bin/sh\necho bashy self-build must not call make >&2\nexit 127\n' > \"\$no_make/make\"
chmod +x \"\$no_make/make\"
cp \"\$no_make/make\" \"\$no_make/gmake\"
# The image's own bin cache is root-owned; stage the target SDK in the
# writable cache volume and point bashy's managed Go at it.
bin_cache=\${BASHY_BIN_CACHE:-/var/cache/bashy/bin}
if ! mkdir -p \"\$bin_cache/go\" 2>/dev/null || [ ! -w \"\$bin_cache/go\" ]; then
  bin_cache=/var/cache/bashy-build/bin
fi
export BASHY_BIN_CACHE=\$bin_cache
go_cache=\$BASHY_BIN_CACHE/go/$go_version
if [ ! -x \"\$go_cache/go/bin/go\" ] || [ ! -f \"\$go_cache/.binmgr-tree-complete\" ]; then
  case \"\$(uname -m)\" in
    x86_64|amd64) arch=amd64; sum='$go_sha256_amd64' ;;
    aarch64|arm64) arch=arm64; sum='$go_sha256_arm64' ;;
    *) echo \"unsupported arch \$(uname -m)\" >&2; exit 1 ;;
  esac
  if [ -n \"\${BASHY_GO_TARBALL:-}\" ]; then
    [ -f \"\$BASHY_GO_TARBALL\" ] || { echo \"missing BASHY_GO_TARBALL: \$BASHY_GO_TARBALL\" >&2; exit 1; }
    echo \"\$sum  \$BASHY_GO_TARBALL\" | sha256sum -c - >/dev/null
    rm -rf \"\$go_cache\"
    mkdir -p \"\$go_cache\"
    tar -C \"\$go_cache\" -xzf \"\$BASHY_GO_TARBALL\"
    printf 'ok\n' > \"\$go_cache/.binmgr-tree-complete\"
  elif [ \"\${BASHY_OFFLINE:-0}\" = \"1\" ]; then
    echo \"bashy-build build: BASHY_OFFLINE=1 refuses network download from '$go_dl_base'; pre-seed \$go_cache or set BASHY_GO_TARBALL\" >&2
    exit 1
  else
    bashy fetch -f -o /tmp/go-roll.tgz '$go_dl_base/go$go_version.linux-'\"\$arch\"'.tar.gz'
    echo \"\$sum  /tmp/go-roll.tgz\" | sha256sum -c - >/dev/null
    rm -rf \"\$go_cache\"
    mkdir -p \"\$go_cache\"
    tar -C \"\$go_cache\" -xzf /tmp/go-roll.tgz
    rm -f /tmp/go-roll.tgz
    printf 'ok\n' > \"\$go_cache/.binmgr-tree-complete\"
  fi
fi
export BASHY_GO_VERSION='$go_version'
export PATH=\"\$go_cache/go/bin:\$no_make:\$PATH\"
cd bashy
GOWORK=off CGO_ENABLED=0 VERSION='$version' BUILD_ID='$build_id' BASHY_SCRATCH_ARTIFACT=bin/scratch/bashy-linux-image bashy dag build-bashy-scratch
test -x bin/scratch/bashy-linux-image"
cp "$sources/bashy/bin/scratch/bashy-linux-image" "$ctx/rootfs/bashy"
printf 'built_with=%q\n' "$previous_image@$previous_digest" >> "$ctx/env"
```

### roll-rootfs
Stage the `FROM scratch` root tree of `bashy-base`: bashy, `/bin/sh` linked to
it, the builder user, and every command bashy ships for Linux linked as a
program (bashy invoked as sh is the strict POSIX shell, which runs a regular
built-in only when the name is also found on PATH). The list is bashy's own
command atlas, read here on the host. No distribution image, no package manager
(Sprint 227).
Requires: roll-payload
Effects: exec, read, write

```bsh
echo 'roll-rootfs: stage the FROM-scratch root tree: /bashy, /bin/sh, applet links, passwd, group' >&2
set -eu
fail() { echo "bashy-build build: $*" >&2; exit 1; }
tmp=${TMPDIR:-/tmp}
ctx=${BASHY_BUILD_CTX:-${tmp%/}/bashy-build-roll-${VERSION:?}}
. "$ctx/env"
mkdir -p "$ctx/rootfs/bin" "$ctx/rootfs/etc" "$ctx/rootfs/tmp" "$ctx/rootfs/opt/bashy/bin" "$ctx/rootfs/usr/bin" "$ctx/rootfs/usr/local/bin"
ln -s /bashy "$ctx/rootfs/bin/sh"
ln -s /bashy "$ctx/rootfs/opt/bashy/bin/sh"
ln -s /bashy "$ctx/rootfs/usr/local/bin/bashy"
ln -s /bashy "$ctx/rootfs/usr/bin/env"
"$BASHY" commands --view shipped --os linux --json </dev/null \
  | "$BASHY" jq -r '.commands[] | select(.dispatch_class == "coreutils" or .dispatch_class == "builtin") | .name' \
  | while read -r applet; do
      [[ -e $ctx/rootfs/opt/bashy/bin/$applet ]] || ln -s /bashy "$ctx/rootfs/opt/bashy/bin/$applet"
    done
[[ -L $ctx/rootfs/opt/bashy/bin/chmod && -L $ctx/rootfs/opt/bashy/bin/pwd ]] || fail "applet links were not staged (bashy commands --view shipped --os linux)"
printf 'root:x:0:0:root:/root:/bin/sh\nbuilder:x:10001:10001:builder:/home/builder:/bin/sh\n' > "$ctx/rootfs/etc/passwd"
printf 'root:x:0:\nbuilder:x:10001:\n' > "$ctx/rootfs/etc/group"
cp "$here/Containerfile.base" "$ctx/Containerfile"
```

### roll-toolchains
Stage Go source pinned by `image.lock` and verify its checksum. Supply
`BASHY_GO_SOURCE_TARBALL` or a `file://` mirror via `BASHY_GO_DL_BASE`
for a sealed run. A seed or SDK transition also needs the Go binary archive.
Requires: roll-rootfs
Effects: exec, net, read, write

```bsh
echo 'roll-toolchains: fetch or copy the pinned Go archives and verify their SHA-256' >&2
set -eu
fail() { echo "bashy-build build: $*" >&2; exit 1; }
tmp=${TMPDIR:-/tmp}
ctx=${BASHY_BUILD_CTX:-${tmp%/}/bashy-build-roll-${VERSION:?}}
. "$ctx/env"
sha256_file() { local out; out=$("$BASHY" sha256sum "$1"); printf '%s\n' "${out%% *}"; }
tctx=$ctx/toolchains
mkdir -p "$tctx"
cp "$here/Containerfile" "$tctx/Containerfile"
cp "$here/bootstrap-go.sh" "$tctx/bootstrap-go.sh"
fetch_pinned() { # URL SHA256 OUT [PRESEEDED]
  local got
  if [[ -n ${4:-} ]]; then
    [[ -f $4 ]] || fail "missing pre-seeded tarball: $4"
    cp "$4" "$3"
  else
    case $1 in
      file://*) cp "${1#file://}" "$3" || fail "missing mirrored file: $1" ;;
      *)
        [[ $sealed != 1 ]] || fail "a sealed build refuses to download $1; pre-seed it (BASHY_GO_SOURCE_TARBALL / BASHY_IMAGE_GO_TARBALL) or point BASHY_GO_DL_BASE at a file:// mirror"
        "$BASHY" fetch --fail --timeout 15m --output "$3" "$1" || fail "download failed: $1 (check network access, or pre-seed the tarball)" ;;
    esac
  fi
  got=$(sha256_file "$3")
  [[ $got == "$2" ]] || fail "$1: sha256 $got, but image.lock pins $2"
}
case "${BASHY_GO_ARCH:-$(uname -m)}" in
  x86_64|amd64) target_arch=amd64; go_sum=$go_sha256_amd64 ;;
  *) fail "the official build image is amd64: unsupported target $(uname -m)" ;;
esac
image_go_base=${BASHY_GO_DL_BASE:-https://go.dev/dl}
fetch_pinned "$image_go_base/go$go_version.src.tar.gz" "$go_source_sha256" "$tctx/go.src.tar.gz" "${BASHY_GO_SOURCE_TARBALL:-}"
if [[ $mode == seed ]]; then
  fetch_pinned "$image_go_base/go$go_version.linux-$target_arch.tar.gz" "$go_sum" "$tctx/go.tar.gz" "${BASHY_IMAGE_GO_TARBALL:-}"
else
  : > "$tctx/go.tar.gz"
fi
printf 'target_arch=%q\n' "$target_arch" >> "$ctx/env"
```

### roll-images
Build `bashy-base:VERSION` from the staged root tree, then `bashy-build` on top
of it by digest with the verified toolchains, and give the result a unique tag
(a later build reuses the plain tag, and an untagged image cannot be found
locally by name@digest, so the lock names the unique one). A sealed build passes
`--pull=never --network=none`.
Requires: roll-toolchains
Effects: exec, read, write

```bsh
echo 'roll-images: oci build bashy-base:VERSION, then bashy-build on its digest; tag it uniquely' >&2
set -eu
fail() { echo "bashy-build build: $*" >&2; exit 1; }
tmp=${TMPDIR:-/tmp}
ctx=${BASHY_BUILD_CTX:-${tmp%/}/bashy-build-roll-${VERSION:?}}
. "$ctx/env"
if [[ -n ${BASHY_OCI:-} ]]; then read -r -a oci <<< "$BASHY_OCI"; else oci=("$BASHY" oci); fi
build_flags=()
if [[ $sealed == 1 ]]; then build_flags=(--pull=never --network=none); fi
"${oci[@]}" build "${build_flags[@]}" -t "$base_image" \
  --build-arg VERSION="$version" \
  --build-arg BUILT_WITH="$built_with" \
  "$ctx"
base_digest=$("${oci[@]}" image inspect --format '{{.Digest}}' "$base_image")
bootstrap_image="$base_image@$base_digest"
if [[ $mode == roll ]]; then bootstrap_image="$previous_image@$previous_digest"; fi
"${oci[@]}" build --pull=never --network=none -t "$image" -f "$ctx/toolchains/Containerfile" \
  --build-arg BASE_IMAGE="$base_image@$base_digest" \
  --build-arg GO_BOOTSTRAP_IMAGE="$bootstrap_image" \
  --build-arg GO_BOOTSTRAP_MODE="$mode" \
  --build-arg GO_SOURCE_SHA256="$go_source_sha256" \
  --build-arg GO_VERSION="$go_version" \
  --build-arg GO_SHA256_AMD64="$go_sha256_amd64" \
  --build-arg GO_SHA256_ARM64="$go_sha256_arm64" \
  --build-arg TARGETARCH="$target_arch" \
  --build-arg IMAGE_ID="$image" \
  "$ctx/toolchains"
image_digest=$("${oci[@]}" image inspect --format '{{.Digest}}' "$image")
short=${image_digest#sha256:}
unique=$image-${short:0:12}
"${oci[@]}" tag "$image" "$unique"
printf '%s=%q\n' base_digest "$base_digest" image_digest "$image_digest" unique "$unique" >> "$ctx/env"
```

### roll-smoke
Smoke the new build image by digest: it runs bashy as its shell and has the
source-built Go toolchain and the image identity.
Requires: roll-images
Effects: exec, read

```bsh
echo 'roll-smoke: oci run the new image by digest: bashy --version, go version, Go fixed point, no C toolchain' >&2
set -eu
tmp=${TMPDIR:-/tmp}
ctx=${BASHY_BUILD_CTX:-${tmp%/}/bashy-build-roll-${VERSION:?}}
. "$ctx/env"
if [[ -n ${BASHY_OCI:-} ]]; then read -r -a oci <<< "$BASHY_OCI"; else oci=("$BASHY" oci); fi
run_flags=()
if [[ $sealed == 1 ]]; then run_flags=(--network=none); fi
"${oci[@]}" run --rm "${run_flags[@]}" "$image@$image_digest" -c 'set -e; bashy --version | head -1; go version; test ! -e /opt/zig; test ! -e /usr/local/bin/cc; test ! -e /usr/local/bin/c++; test -n "$BASHY_BUILD_IMAGE"; cd /usr/local/go; sha256sum -c GO-FIXED-POINT.sha256'
```

### roll-lock
Print the `image.lock` values of the image just built, on stdout, to commit. The
lock file itself is never edited here. A roll also prints the source commits
from `SOURCES/commits.txt`.
Requires: roll-smoke
Effects: exec, read

```bsh
echo 'roll-lock: print the image.lock values to commit (stdout)' >&2
set -eu
tmp=${TMPDIR:-/tmp}
ctx=${BASHY_BUILD_CTX:-${tmp%/}/bashy-build-roll-${VERSION:?}}
. "$ctx/env"
sha256_file() { local out; out=$("$BASHY" sha256sum "$1"); printf '%s\n' "${out%% *}"; }
printf '%s\n' \
  "# image.lock values for $version (commit these):" \
  "bashy_version=$version" \
  "bashy_sha256=$(sha256_file "$ctx/rootfs/bashy")" \
  "previous_version=$previous" \
  "image_c_compiler=none" \
  "go_built_from_source=$go_source_sha256" \
  "built_with_digest=$built_with" \
  "base_image=$base_image" \
  "base_digest=$base_digest" \
  "image=$unique" \
  "image_digest=$image_digest"
if [[ $mode == roll && -f $sources/commits.txt ]]; then
  while IFS= read -r line || [[ -n $line ]]; do printf 'source_%s\n' "$line"; done < "$sources/commits.txt"
fi
```

### roll
Build the official build image for `VERSION` as the next link of the rolling
chain: the previous release (the image `tools/bashy-build/image.lock` names)
builds the new one from `SOURCES`, flat sibling trees (bashy, coreutils, sh,
readline), optionally with `commits.txt` (name=commit lines) naming them.

    bashy dag roll VERSION=v1.0.0-rc.53 SOURCES=/path/to/prepared/sources
    bashy dag --dry-run roll VERSION=… SOURCES=…     # the planned steps, running nothing

The rule: if the previous release cannot build the next, fix the bug in the new
version's sources (never patch the old release), then roll the new version again
inside itself to prove it self-hosts. Run it on a gate runner, never on the dev
box. It prints the lock values to commit (stdout; add `--quiet` to print nothing
else); it never edits the lock itself. Steps: `roll-args`, `roll-preflight`
(mandatory), `roll-payload`, `roll-rootfs`, `roll-toolchains`, `roll-images`,
`roll-smoke`, `roll-lock`. `BASHY_BUILD_OFFLINE=1` seals every container.
Requires: roll-lock
Effects: exec, net, read, write

```bsh
echo 'roll: check this was a roll and remove the build context' >&2
set -eu
tmp=${TMPDIR:-/tmp}
ctx=${BASHY_BUILD_CTX:-${tmp%/}/bashy-build-roll-${VERSION:?}}
. "$ctx/env"
[[ $mode == roll ]] || { echo "bashy-build build: roll needs SOURCES=DIR (a released BINARY is packaged with: bashy dag roll-seed)" >&2; exit 1; }
rm -rf "$ctx"
```

### roll-seed
The start of the rolling chain: package a released bashy `BINARY` as it shipped
into `bashy-base:VERSION` and build `bashy-build` on it. Same steps as `roll`,
without the preflight and the in-image compile; prints the lock values to commit.

    bashy dag roll-seed VERSION=v1.0.0-rc.35 BINARY=/path/to/released/bashy

Requires: roll-lock
Effects: exec, net, read, write

```bsh
echo 'roll-seed: check this was a seed and remove the build context' >&2
set -eu
tmp=${TMPDIR:-/tmp}
ctx=${BASHY_BUILD_CTX:-${tmp%/}/bashy-build-roll-${VERSION:?}}
. "$ctx/env"
[[ $mode == seed ]] || { echo "bashy-build build: roll-seed needs BINARY=FILE (sources are rolled with: bashy dag roll)" >&2; exit 1; }
rm -rf "$ctx"
```

### receipt-frozen
First step of the local release receipt: it is collected once, on the frozen
source, inside the official build-image runner (never on Actions). The status
is read through `bashy git` (native): the build image carries no host git.
Effects: cred, exec, net, read, write

```bsh
echo 'receipt-frozen: require the build-image runner and a clean, committed tree' >&2
set -euo pipefail
[[ ${BASHY_BUILD_RUN:-} == 1 && -n ${BASHY_BUILD_IMAGE:-} ]] || { echo 'local release gate requires the official build-image runner' >&2; exit 1; }
dirty=$("$BASHY" git status --porcelain --untracked-files=all) || { echo 'local release gate: cannot read the git status of this checkout' >&2; exit 1; }
[[ -z $dirty ]] || { echo 'freeze and commit the source before collecting release evidence' >&2; exit 1; }
mkdir -p "${LOCAL_RELEASE_GATE_OUT:-bin/local-release-gate}"
```

### receipt-siblings
Resolve the sibling checkouts at the versions go.mod pins, as a release build does.
Requires: receipt-frozen
Effects: exec, net, read, write

```bsh
echo 'receipt-siblings: scripts/resolve-pinned-siblings.sh' >&2
set -euo pipefail
GOWORK=off "$BASHY" scripts/resolve-pinned-siblings.sh
```

### receipt-license
The blocking license gate, with its report under the receipt directory.
Requires: receipt-siblings
Effects: exec, net, read, write

```bsh
echo 'receipt-license: scripts/verify-license-gate.sh (blocking), report under the receipt directory' >&2
set -euo pipefail
out=${LOCAL_RELEASE_GATE_OUT:-bin/local-release-gate}
GOWORK=off LICENSE_GATE_REPORT_ONLY=0 LICENSE_GATE_OUT="$out/license" "$BASHY" scripts/verify-license-gate.sh
```

### receipt-govulncheck
Pinned govulncheck over bashy, ../outpost and ../yoke, with its reports under
the receipt directory.
Requires: receipt-license
Effects: exec, net, read, write

```bsh
echo 'receipt-govulncheck: scripts/govulncheck-release.sh . ../outpost ../yoke' >&2
set -euo pipefail
out=${LOCAL_RELEASE_GATE_OUT:-bin/local-release-gate}
GOWORK=off GOVULNCHECK_OUT="$out/govulncheck" "$BASHY" scripts/govulncheck-release.sh . ../outpost ../yoke
```

### receipt
With a distribution manifest the receipt also writes `independence.json`.
Use `INDEPENDENCE_BASELINE=/work/previous.json` for an in-image comparison
with a previous release inventory. Both scopes count unique external pins
by name and version. L1 depends on host tools, L2 on preloaded inputs, L3
has source rebuild evidence. A module zip alone earns L2. Counts through
each level may only stay flat or fall. The image digest and source commit
identify the candidate context and don't add to the counts.

The local security receipt (`LOCAL_RELEASE_GATE_OUT`, default
`bin/local-release-gate`, `evidence.json`): the Go release tool collects the
license and vulnerability reports of this frozen commit, and the dist manifest
(`LOCAL_DIST_MANIFEST`, default `dist/release-assets.json`) when one exists.
Run it inside the locked image: `bashy dag image-run RUN_SRC=… RUN_CMD='cd bashy && bashy dag receipt'`.
No notes/branch/tag mutation here. The manager reviews and commits this receipt
to refs/notes/bashy-local-gates, then approves that notes commit in repository
dispatch input evidence_commit before publication.
Requires: receipt-govulncheck
Effects: exec, net, read, write

```bsh
echo 'receipt: tools/release evidence collect → evidence.json' >&2
set -euo pipefail
out=${LOCAL_RELEASE_GATE_OUT:-bin/local-release-gate}
manifest=${LOCAL_DIST_MANIFEST:-dist/release-assets.json}
dist_args=()
[[ ! -f $manifest ]] || dist_args=(--dist-manifest "$manifest")
if [[ -f $manifest ]]; then
  GOWORK=off go run ./tools/bashy-build/inputs -release -out "$out/independence.json" -baseline "${INDEPENDENCE_BASELINE:-}"
fi
GOWORK=off "$BASHY" scripts/go-tool.sh release evidence collect "$out/evidence.json" --reports "$out" --scope . --scope ../outpost --scope ../yoke "${dist_args[@]}"
```

### test-bash-data
Ensure the optional GNU Bash 5.3 fixture data is present. This is external GPL
test data, not bashy source and not a build/runtime dependency. bashy does not
vendor it and does not hard-code a default download URL. Set
`BASH53_TESTDATA_REPO` to a public GPL-compatible testdata repo when a runner
needs to hydrate the suite; set `BASH53_TESTDATA_REF` to the immutable Bash 5.3
tag or commit. The target clones it into the gitignored
`external/bash-5.3` directory on first use and pulls with `--ff-only` when it is
already a git checkout. Existing non-git fixture trees are accepted for local
development, but missing fixtures fail loudly.
Effects: cred, destroy, net, read, write

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
dir=external/bash-5.3
repo="${BASH53_TESTDATA_REPO:-}"
ref="${BASH53_TESTDATA_REF:-}"
if [ -d "$dir/.git" ]; then
  "$BASHY_EXE" git -C "$dir" config core.autocrlf false
  "$BASHY_EXE" git -C "$dir" reset --hard HEAD
  if [ -n "$ref" ]; then
    "$BASHY_EXE" git -C "$dir" checkout "$ref"
  else
    "$BASHY_EXE" git -C "$dir" -c core.autocrlf=false pull --ff-only
  fi
  "$BASHY_EXE" git -C "$dir" -c core.autocrlf=false checkout -f HEAD
elif [ -d "$dir/tests" ]; then
  :
elif [ -n "$repo" ]; then
  if [ -e "$dir" ] && [ ! -d "$dir/tests" ]; then
    echo "test-bash-data: $dir exists but does not contain tests" >&2
    exit 2
  fi
  if [ -e "$dir" ] && [ ! -d "$dir/.git" ]; then
    echo "test-bash-data: $dir exists but is not a git checkout; remove it or leave BASH53_TESTDATA_REPO unset" >&2
    exit 2
  fi
  "$BASHY_EXE" mkdir -p external
  if [ -n "$ref" ]; then
    if ! "$BASHY_EXE" git -c core.autocrlf=false clone --depth 1 --branch "$ref" "$repo" "$dir"; then
      "$BASHY_EXE" rm -rf "$dir"
      "$BASHY_EXE" git -c core.autocrlf=false clone "$repo" "$dir"
    fi
  else
    "$BASHY_EXE" git -c core.autocrlf=false clone "$repo" "$dir"
  fi
  "$BASHY_EXE" git -C "$dir" config core.autocrlf false
  if [ -n "$ref" ]; then
    "$BASHY_EXE" git -C "$dir" checkout "$ref"
  fi
  "$BASHY_EXE" git -C "$dir" -c core.autocrlf=false checkout -f HEAD
else
  echo "test-bash-data: missing $dir/tests; set BASH53_TESTDATA_REPO to a git testdata repo" >&2
  exit 2
fi
```

### test-bash
**GNU Bash 5.3 baremetal compatibility test** — the canonical native host
conformance gate. Runs
the externally supplied GNU Bash 5.3 GPL test suite against the freshly built
`bin/bash` (the pure drop-in); the headline is the PASS-count three-tuple
(currently **86/86**, 0 fail, 0 skip). The harness is bashy-native, not
make-based: it uses `"$BASHY" go run ./tools/bash53suite`, so it works on hosts
where bashy provides the Go toolchain and no system make is installed. Use
`TESTS="comsub varenv"` for a subset, or `CHUNK=1/8` to run one manifest-pinned
distributed shard. Use this lane when host OS behavior is part of the coverage;
use `test-bash-container` / `test-bash-chunks-container` for heterogeneous fleet
throughput. The run itself is the `test-bash-run` leaf below, which carries
the old Makefile wrapper's guards (root refusal, terminal, timeout and memory
defaults) so this gate measures exactly what `make test-bash` measured. The
leaf is invoked from this target's body rather than listed in Requires: the
leaf stays build-free for chunk fanout, and a Requires sibling could start
concurrently with `build` under `-j N` and run the fixtures against a stale
or missing bin/bash. The body runs only after build and test-bash-data
complete, with this run's environment (TESTS, timeouts, skips) passed through.
Requires: build, test-bash-data
Effects: exec, net, write

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
"$BASHY_EXE" dag test-bash-run
```

### test-bash-prepare
Prepare the native Bash 5.3 baremetal lane once per host for chunked fanout.
Requires: build, test-bash-data
Effects: write

```bash
:
```

### test-bash-run
Run the native Bash 5.3 harness against an already prepared checkout. This is
the chunk worker leaf used by `test-bash-chunks`; it deliberately has no build
dependency so fanout does not rebuild the same checkout concurrently. Sprint
660 R3 absorbed the old Makefile test-bash-run wrapper here so the dag gate
measures exactly what make measured: the root refusal (several fixtures fail
by design under root; BASH53_ALLOW_ROOT=1 overrides), the per-fixture and jobs
timeout plus memory-cap defaults (BASH_TEST_TIMEOUT=60, BASH_TEST_TIMEOUT_JOBS=180,
BASH_TEST_MEM_KB=4194304, each still overridable, with the equivalent
BASH53_* settings winning), TESTS/BASH_TEST_SKIP selection, BASH_TESTS_DIR,
and — off Windows, where the fixtures open /dev/tty — a script(1) terminal
for headless runs, as CI does (Linux script takes -qefc; BSD/macOS takes the
command).
Effects: exec, net, write

```bash
set -e
if [ "$(id -u 2>/dev/null)" = 0 ] && [ -z "${BASH53_ALLOW_ROOT:-}" ]; then
  echo "test-bash: refusing to run as root: several Bash 5.3 fixtures (redir, test, ...) fail by design" >&2
  echo "  under root, so the result would not be the conformance gate. Run the gate as a" >&2
  echo "  non-root user, or use the sealed one: bashy dag test-bash-container (86/86 expected;" >&2
  echo "  dialect-on: bashy dag test-bash-container-bashpp). BASH53_ALLOW_ROOT=1 overrides." >&2
  exit 2
fi
export BASHY_EXE="${BASHY:-bashy}"
goos="$("$BASHY_EXE" go env GOOS)"
ext=""
[ "$goos" = windows ] && ext=.exe
export BASH53_TIMEOUT="${BASH53_TIMEOUT:-${BASH_TEST_TIMEOUT:-60}s}"
export BASH53_JOBS_TIMEOUT="${BASH53_JOBS_TIMEOUT:-${BASH_TEST_TIMEOUT_JOBS:-180}s}"
export BASH53_MEM_KB="${BASH53_MEM_KB:-${BASH_TEST_MEM_KB:-4194304}}"
export SUITE_TESTS_DIR="${BASH_TESTS_DIR:-external/bash-5.3/tests}"
export SUITE_BASH="bin/bash${ext}"
export TESTS="${TESTS:-}" BASH_TEST_SKIP="${BASH_TEST_SKIP:-}"
suite_cmd='"$BASHY_EXE" go run ./tools/bash53suite -tests-dir "$SUITE_TESTS_DIR" -bash "$SUITE_BASH" -tests "$TESTS" -skip "$BASH_TEST_SKIP"'
if [ -t 0 ] || [ "$goos" = windows ]; then
  "$BASHY_EXE" go run ./tools/bash53suite -tests-dir "$SUITE_TESTS_DIR" -bash "$SUITE_BASH" -tests "$TESTS" -skip "$BASH_TEST_SKIP"
elif script -qefc true /dev/null >/dev/null 2>&1; then
  script -qefc "$suite_cmd" /dev/null
else
  script -q /dev/null sh -c "$suite_cmd"
fi
```

### test-bash-list
List the GNU Bash 5.3 fixtures known to the bashy-native harness.
Requires: test-bash-data
Effects: exec, net, write

```bash
BASHY_EXE="${BASHY:-bashy}"
"$BASHY_EXE" go run ./tools/bash53suite -tests-dir external/bash-5.3/tests -list
```

### test-bash-chunk
Run one GNU Bash 5.3 distributed chunk. Set `CHUNK=I/N`, for example
`CHUNK=2/8 bashy dag test-bash-chunk`. `N` must match the pinned
`chunk_count` in `chunks.json`; fleet capacity never changes fixture membership.
Requires: build, test-bash-data
Effects: exec, net, write

```bash
set -e
: "${CHUNK:?set CHUNK=I/N, for example CHUNK=1/8}"
BASHY_EXE="${BASHY:-bashy}"
goos="$("$BASHY_EXE" go env GOOS)"
ext=""
[ "$goos" = windows ] && ext=.exe
"$BASHY_EXE" go run ./tools/bash53suite -tests-dir external/bash-5.3/tests -bash "bin/bash${ext}"
```

### dag-fanout
Run any DAG target as deterministic chunks and aggregate result lines. There
are two modes:

- Chunk-aware mode: target honors `CHUNK=I/N`.
- Item-aware mode: set `ITEM_LIST_TARGET=<target-that-lists-items>` and
  `ITEM_ENV=<env-var-for-space-separated-items>`. Fanout assigns item groups to
  chunks, using `DURATIONS_FILE` when present for greedy duration-balanced
  packing. Set `PLAN_FILE` to reuse a saved chunk assignment; set `REPLAN=1`
  to ignore the saved plan and write a fresh one from current durations.

Set `TARGET=<dag-target>`, `CHUNKS=N`, and optionally
`HOSTS="local linux-host=/path/to/bashy windows-host=C:/path/to/bashy"` to
spread chunks round-robin across hosts. A host named `local` runs in this
checkout; any other host is invoked through ssh. `host=/path` entries set the
remote checkout path, otherwise the local checkout path is reused. Remote hosts
must already have the source checkout, bashy binary, and any target-specific
substrate ready. Set `PREP_TARGET=<dag-target>` to run a setup target once per
participating host before chunk workers start; use this for builds, container
engine checks, and test-data hydration that must not race per chunk.

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
target="${TARGET:?set TARGET to a chunk-aware DAG target, for example TARGET=test-bash-chunk}"
chunks="${CHUNKS:-12}"
hosts="${HOSTS:-local}"
item_list_target="${ITEM_LIST_TARGET:-}"
item_env="${ITEM_ENV:-ITEMS}"
durations_file="${DURATIONS_FILE:-}"
plan_file="${PLAN_FILE:-}"
replan="${REPLAN:-}"
prep_target="${PREP_TARGET:-}"
case "$chunks" in ''|*[!0-9]*) echo "CHUNKS must be a positive integer" >&2; exit 2;; esac
[ "$chunks" -gt 0 ] || { echo "CHUNKS must be > 0" >&2; exit 2; }
repo="$("$BASHY_EXE" pwd)"
outdir="bin/dag-fanout-${target}"
rm -rf "$outdir"
mkdir -p "$outdir"
if [ -n "$item_list_target" ]; then
  if [ -n "${FANOUT_ITEMS:-}" ]; then
    printf '%s\n' $FANOUT_ITEMS >"$outdir/items"
  else
    "$BASHY_EXE" dag "$item_list_target" | awk 'NF && $1 != "==>" { print $1 }' >"$outdir/items"
  fi
  [ -s "$outdir/items" ] || { echo "dag-fanout: no items from $item_list_target" >&2; exit 2; }
  i=1
  while [ "$i" -le "$chunks" ]; do : >"$outdir/group-$i"; i=$((i + 1)); done
  use_plan=0
  if [ -n "$plan_file" ] && [ -f "$plan_file" ] && [ "$replan" != 1 ]; then
    awk -v chunks="$chunks" -v outdir="$outdir" '
      NR == FNR { wanted[$1] = 1; total++; next }
      $1 ~ /^[0-9]+$/ && $1 >= 1 && $1 <= chunks && wanted[$2] {
        print $2 >> (outdir "/group-" $1)
        if (!assigned[$2]) assigned_count++
        assigned[$2] = 1
      }
      END {
        for (item in wanted) if (!assigned[item]) missing++
        if (missing || assigned_count != total) exit 1
      }
    ' "$outdir/items" "$plan_file" && use_plan=1 || use_plan=0
  fi
  if [ "$use_plan" != 1 ]; then
    i=1
    while [ "$i" -le "$chunks" ]; do : >"$outdir/group-$i"; i=$((i + 1)); done
  while IFS= read -r item; do
    dur=1
    if [ -n "$durations_file" ] && [ -f "$durations_file" ]; then
      found=$(awk -v item="$item" '$1 == item { print $2; found=1; exit } END { if (!found) print "" }' "$durations_file")
      [ -n "$found" ] && dur="$found"
    fi
    printf '%s\t%s\n' "$dur" "$item"
  done <"$outdir/items" | sort -nr >"$outdir/items.weighted"
  awk -v chunks="$chunks" -v outdir="$outdir" '
    BEGIN {
      for (i = 1; i <= chunks; i++) load[i] = 0
    }
    {
      dur = $1 + 0
      item = $2
      best = 1
      for (i = 2; i <= chunks; i++) if (load[i] < load[best]) best = i
      print item >> (outdir "/group-" best)
      load[best] += dur
    }
  ' "$outdir/items.weighted"
  fi
  : >"$outdir/plan.tsv"
  i=1
  while [ "$i" -le "$chunks" ]; do
    awk -v chunk="$i" '{ print chunk "\t" $1 }' "$outdir/group-$i" >>"$outdir/plan.tsv"
    i=$((i + 1))
  done
  if [ -n "$plan_file" ] && [ "$replan" = 1 ]; then
    mkdir -p "$(dirname "$plan_file")"
    cp "$outdir/plan.tsv" "$plan_file"
  fi
fi
set -- $hosts
host_count=$#
[ "$host_count" -gt 0 ] || { echo "HOSTS must not be empty" >&2; exit 2; }
if [ -n "$prep_target" ]; then
  prep_i=1
  for host in "$@"; do
    remote_dir="$repo"
    case "$host" in
      *=*) remote="${host%%=*}"; remote_dir="${host#*=}" ;;
      *) remote="$host" ;;
    esac
    echo "dag-fanout: preparing $remote with $prep_target"
    if [ "$remote" = local ]; then
      "$BASHY_EXE" dag "$prep_target" >"$outdir/prep-$prep_i.out" 2>&1 || {
        cat "$outdir/prep-$prep_i.out"
        exit 1
      }
    else
      ssh "$remote" "cd '$remote_dir' && if [ -x ./bashy ]; then b=./bashy; elif [ -x ./bin/bashy.exe ]; then b=./bin/bashy.exe; else b=./bin/bashy; fi; BASH53_TESTDATA_REPO='${BASH53_TESTDATA_REPO:-}' \"\$b\" dag '$prep_target'" >"$outdir/prep-$prep_i.out" 2>&1 || {
        cat "$outdir/prep-$prep_i.out"
        exit 1
      }
    fi
    cat "$outdir/prep-$prep_i.out"
    prep_i=$((prep_i + 1))
  done
fi
# Optional resilience (FANOUT_RETRY>1, default 1 = original single pass): a chunk
# whose RUN fails for INFRASTRUCTURE reasons — a host dropping off the network, an
# ssh/transport error, an OOM/OCI kill before it produced output — is re-dispatched
# onto a DIFFERENT host (round-robin offset by the attempt) up to FANOUT_RETRY
# times, so infra failures cost wall time but NEVER change the result. A legitimate
# non-zero TASK result (the target ran and produced output) is kept, not retried.
# Set FANOUT_OK_GREP to a pattern a completed chunk must print (e.g. '^Results:')
# for stricter evidence-based classification. Works for any TARGET — tests or tasks.
fanout_retry="${FANOUT_RETRY:-1}"
ok_grep="${FANOUT_OK_GREP:-}"
chunk_incomplete() {
  n="$1"
  st="$(cat "$outdir/chunk-$n.status" 2>/dev/null || echo 255)"
  if [ -n "$ok_grep" ]; then
    grep -q "$ok_grep" "$outdir/chunk-$n.out" 2>/dev/null && return 1 || return 0
  fi
  [ "$st" = 255 ] && return 0                                              # ssh/transport failure
  { [ "$st" != 0 ] && [ ! -s "$outdir/chunk-$n.out" ]; } && return 0       # died before any output
  return 1
}
pending=""; i=1
while [ "$i" -le "$chunks" ]; do pending="$pending $i"; i=$((i + 1)); done
attempt=1
while [ -n "${pending# }" ] && [ "$attempt" -le "$fanout_retry" ]; do
  [ "$attempt" -gt 1 ] && echo "dag-fanout: retry $attempt — re-dispatching run-failures onto alternate hosts:$pending" >&2
  for i in $pending; do
    idx=$(( (i - 1 + attempt - 1) % host_count + 1 ))
    eval "host=\${$idx}"
    (
      remote_dir="$repo"
      case "$host" in
        *=*) remote="${host%%=*}"; remote_dir="${host#*=}" ;;
        *) remote="$host" ;;
      esac
      if [ "$remote" = local ]; then
        if [ -n "$item_list_target" ]; then
          items=$(tr '\n' ' ' <"$outdir/group-$i")
          export "$item_env=$items"
          set +e
          "$BASHY_EXE" dag "$target" >"$outdir/chunk-$i.out" 2>&1
          rc=$?
          set -e
        else
          set +e
          CHUNK="$i/$chunks" "$BASHY_EXE" dag "$target" >"$outdir/chunk-$i.out" 2>&1
          rc=$?
          set -e
        fi
      else
        if [ -n "$item_list_target" ]; then
          items=$(tr '\n' ' ' <"$outdir/group-$i")
          set +e
          ssh "$remote" "cd '$remote_dir' && if [ -x ./bashy ]; then b=./bashy; elif [ -x ./bin/bashy.exe ]; then b=./bin/bashy.exe; else b=./bin/bashy; fi; export BASH53_TESTDATA_REPO='${BASH53_TESTDATA_REPO:-}' $item_env='$items'; \"\$b\" dag '$target'" >"$outdir/chunk-$i.out" 2>&1
          rc=$?
          set -e
        else
          set +e
          ssh "$remote" "cd '$remote_dir' && if [ -x ./bashy ]; then b=./bashy; elif [ -x ./bin/bashy.exe ]; then b=./bin/bashy.exe; else b=./bin/bashy; fi; BASH53_TESTDATA_REPO='${BASH53_TESTDATA_REPO:-}' CHUNK='$i/$chunks' \"\$b\" dag '$target'" >"$outdir/chunk-$i.out" 2>&1
          rc=$?
          set -e
        fi
      fi
      echo "$rc" >"$outdir/chunk-$i.status"
    ) &
  done
  wait || true
  np=""; i=1
  while [ "$i" -le "$chunks" ]; do
    chunk_incomplete "$i" && np="$np $i"
    i=$((i + 1))
  done
  pending="$np"
  attempt=$((attempt + 1))
done
cat "$outdir"/chunk-*.out
bad=0
for status in "$outdir"/chunk-*.status; do
  [ "$(cat "$status")" = 0 ] || bad=1
done
set +e
awk '
  /^Results:/ {
    p += $2; f += $4; s += $6; t += $8; seen++
  }
  END {
    printf("\nChunk aggregate: %d passed, %d failed, %d skipped, %d timed out (%d chunks)\n", p, f, s, t, seen)
    if (seen == 0 || f != 0 || t != 0) exit 1
  }
' "$outdir"/chunk-*.out
aggregate=$?
set -e
if [ -n "$durations_file" ]; then
  awk '$1 == "DURATION" { print $2 "\t" $3 }' "$outdir"/chunk-*.out >"$outdir/durations.new"
  [ -s "$outdir/durations.new" ] && cp "$outdir/durations.new" "$durations_file"
fi
[ "$aggregate" -eq 0 ] || exit "$aggregate"
[ "$bad" -eq 0 ]
```

### dag-fanout-tune
Run a generic fanout target repeatedly until chunking settles or `MAX_ROUNDS`
is reached. Each round replans from the duration profile left by the previous
round, records wall time, and saves the best assignment to `PLAN_FILE` for
normal future runs. Set `SETTLE_ROUNDS=N` to stop after N rounds without a new
best wall time.

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
target="${TARGET:?set TARGET to a DAG target, for example TARGET=test-bash}"
chunks="${CHUNKS:-12}"
max_rounds="${MAX_ROUNDS:-3}"
settle_rounds="${SETTLE_ROUNDS:-2}"
plan_file="${PLAN_FILE:-bin/dag-fanout-${target}.plan.tsv}"
outdir="bin/dag-fanout-tune-${target}"
case "$max_rounds" in ''|*[!0-9]*) echo "MAX_ROUNDS must be a positive integer" >&2; exit 2;; esac
case "$settle_rounds" in ''|*[!0-9]*) echo "SETTLE_ROUNDS must be a positive integer" >&2; exit 2;; esac
[ "$max_rounds" -gt 0 ] || { echo "MAX_ROUNDS must be > 0" >&2; exit 2; }
[ "$settle_rounds" -gt 0 ] || { echo "SETTLE_ROUNDS must be > 0" >&2; exit 2; }
rm -rf "$outdir"
mkdir -p "$outdir"
best_wall=""
best_round=0
quiet_rounds=0
overall=0
round=1
while [ "$round" -le "$max_rounds" ]; do
  start=$(date +%s)
  round_plan="$outdir/round-$round.plan.tsv"
  set +e
  TARGET="$target" CHUNKS="$chunks" HOSTS="${HOSTS:-local}" \
  PREP_TARGET="${PREP_TARGET:-}" \
  ITEM_LIST_TARGET="${ITEM_LIST_TARGET:-}" ITEM_ENV="${ITEM_ENV:-ITEMS}" \
  FANOUT_ITEMS="${FANOUT_ITEMS:-}" DURATIONS_FILE="${DURATIONS_FILE:-}" \
  PLAN_FILE="$round_plan" REPLAN=1 "$BASHY_EXE" dag dag-fanout
  rc=$?
  set -e
  end=$(date +%s)
  wall=$((end - start))
  echo "$round	$wall	$rc" >>"$outdir/rounds.tsv"
  cp -R "bin/dag-fanout-${target}" "$outdir/round-$round"
  improved=0
  if [ -z "$best_wall" ]; then
    improved=1
  elif awk -v wall="$wall" -v best="$best_wall" 'BEGIN { exit !(wall < best) }'; then
    improved=1
  fi
  if [ "$improved" = 1 ]; then
    best_wall="$wall"
    best_round="$round"
    quiet_rounds=0
    cp "$round_plan" "$outdir/best.plan.tsv"
  else
    quiet_rounds=$((quiet_rounds + 1))
  fi
  [ "$rc" = 0 ] || overall="$rc"
  echo "Tune round $round: ${wall}s (exit $rc, best round $best_round at ${best_wall}s)"
  [ "$quiet_rounds" -lt "$settle_rounds" ] || break
  round=$((round + 1))
done
if [ -f "$outdir/best.plan.tsv" ]; then
  mkdir -p "$(dirname "$plan_file")"
  cp "$outdir/best.plan.tsv" "$plan_file"
fi
echo "Tune best: round $best_round at ${best_wall}s; saved $plan_file"
exit "$overall"
```

### test-bash-chunks
Run the GNU Bash 5.3 suite through the generic DAG fanout target on the native
host OS. This is the baremetal lane: use it when platform behavior is part of
the test. For heterogeneous fleet capacity, prefer `test-bash-chunks-container`.
Chunk membership and chunk count come from committed `chunks.json`; `HOSTS`
controls only how many manifest chunks run concurrently and where they are
placed. `BASH53_TIMEOUT=55s` can be used for exploratory runs; the canonical
single-process gate keeps its default 60s timeout. Add a remote host such as
the Windows host (`HOSTS="local windows-host=C:/path/to/bashy"`) only when it
can run the target noninteractively and the host OS variance is intentional.
Requires: build, test-bash-data

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
mkdir -p bin
pinned_chunks="$("$BASHY_EXE" go run ./tools/bash53suite -chunk-count)"
if [ -n "${CHUNKS:-}" ] && [ "$CHUNKS" != "$pinned_chunks" ]; then
  echo "test-bash-chunks: CHUNKS=$CHUNKS conflicts with chunks.json chunk_count=$pinned_chunks" >&2
  exit 2
fi
TARGET="${TARGET:-test-bash-run}" \
PREP_TARGET="${PREP_TARGET:-test-bash-prepare}" \
CHUNKS="$pinned_chunks" \
"$BASHY_EXE" dag dag-fanout
```

### test-bash-fleet-check
Check that the configured distributed Bash 5.3 test fleet is reachable and that
each remote checkout exposes a usable bashy binary. Set `BASHY_FLEET_HOSTS` (or
per-run `HOSTS`) to space-separated `local` or `host=/path/to/bashy` entries in
private operator configuration; there is no built-in host list.
Requires: test-bash-fleet-prepare

```bash
set -e
hosts="${HOSTS:-${BASHY_FLEET_HOSTS:-}}"
set -- $hosts
if [ "$#" -eq 0 ]; then
  echo 'test-bash-fleet-check: BASHY_FLEET_HOSTS is unset; set BASHY_FLEET_HOSTS="local linux-host=/path/to/bashy windows-host=C:/path/to/bashy" (or pass HOSTS=...)' >&2
  exit 2
fi
BASHY_EXE="${BASHY:-bashy}"
repo="$("$BASHY_EXE" pwd)"
for host in "$@"; do
  remote_dir="$repo"
  case "$host" in
    *=*) remote="${host%%=*}"; remote_dir="${host#*=}" ;;
    *) remote="$host" ;;
  esac
  if [ "$remote" = local ]; then
    "$BASHY_EXE" -c 'echo local ok'
  else
    ssh "$remote" "cd '$remote_dir' && if [ -f ./bin/bashy.exe ]; then b=./bin/bashy.exe; elif [ -f ./bin/bashy ]; then b=./bin/bashy; else b=./bashy; fi; echo '$remote using' \"\$b\"; \"\$b\" -c 'echo $remote ok'"
  fi
done
```

### test-bash-fleet-prepare
Prepare the configured distributed Bash 5.3 test fleet. `FLEET_REF=latest` or a
version tag like `v0.4.1` installs a released bashy seed where possible.
`FLEET_REF=HEAD`, a branch, or a commit hash builds `bin/bashy` and `bin/bash`
from the remote checkout; source refs are checked out without force-resetting
the worktree. By default, `FLEET_REF` is the local commit hash, so remotes do
not silently test stale checkouts. Set `BASHY_FLEET_HOSTS` (or per-run `HOSTS`)
to space-separated `local` or `host=/path/to/bashy` entries in private operator
configuration; there is no built-in host list.
Requires: build

```bash
set -e
hosts="${HOSTS:-${BASHY_FLEET_HOSTS:-}}"
set -- $hosts
if [ "$#" -eq 0 ]; then
  echo 'test-bash-fleet-prepare: BASHY_FLEET_HOSTS is unset; set BASHY_FLEET_HOSTS="local linux-host=/path/to/bashy windows-host=C:/path/to/bashy" (or pass HOSTS=...)' >&2
  exit 2
fi
BASHY_EXE="${BASHY:-bashy}"
repo="$("$BASHY_EXE" pwd)"
fleet_ref="${FLEET_REF:-$("$BASHY_EXE" git rev-parse HEAD 2>/dev/null || echo HEAD)}"
for host in "$@"; do
  remote_dir="$repo"
  case "$host" in
    *=*) remote="${host%%=*}"; remote_dir="${host#*=}" ;;
    *) remote="$host" ;;
  esac
  if [ "$remote" = local ]; then
    "$BASHY_EXE" dag build VERSION="$fleet_ref"
    continue
  fi
  ssh "$remote" "cd '$remote_dir'
    FLEET_REF='$fleet_ref'
    set -e
    ref=\"\${FLEET_REF:-HEAD}\"
    mode=source
    case \"\$ref\" in latest|v[0-9]*) mode=release ;; esac
    ext=
    case \"\$(uname -s 2>/dev/null || echo unknown)\" in Windows*) ext=.exe ;; esac
    mkdir -p bin
    fetch_release_seed() {
      want=\"\$1\"
      os=\"\$(uname -s 2>/dev/null || echo unknown)\"
      arch=\"\$(uname -m 2>/dev/null || echo unknown)\"
      case \"\$os\" in
        Darwin*) os=darwin ;;
        Linux*) os=linux ;;
        Windows*) os=windows ;;
        *) echo \"fleet prepare: unsupported release os \$os\" >&2; return 1 ;;
      esac
      case \"\$arch\" in
        x86_64|amd64) arch=amd64 ;;
        arm64|aarch64) arch=arm64 ;;
        *) echo \"fleet prepare: unsupported release arch \$arch\" >&2; return 1 ;;
      esac
      suffix=tar.gz
      [ \"\$os\" = windows ] && suffix=zip
      archive=\"bin/bashy-release.\$suffix\"
      if [ \"\$want\" = latest ]; then
        url=\"https://github.com/qiangli/bashy/releases/latest/download/bashy-\$os-\$arch.\$suffix\"
      else
        url=\"https://github.com/qiangli/bashy/releases/download/\$want/bashy-\$os-\$arch.\$suffix\"
      fi
      command -v curl >/dev/null 2>&1 || return 1
      command -v tar >/dev/null 2>&1 || return 1
      curl -fsSL -o \"\$archive\" \"\$url\"
      tar -xf \"\$archive\" -C bin
      chmod +x \"bin/bashy\$ext\" 2>/dev/null || true
      [ -f \"bin/bashy\$ext\" ]
    }
    fix_windows_ext() {
      [ -n \"\$ext\" ] || return 0
      [ -f bin/bashy ] && cp bin/bashy \"bin/bashy\$ext\"
      [ -f bin/bash ] && cp bin/bash \"bin/bash\$ext\"
      chmod +x \"bin/bashy\$ext\" \"bin/bash\$ext\" 2>/dev/null || true
    }
    seed=
    for candidate in ./bin/bashy\$ext ./bashy bashy; do
      case \"\$candidate\" in
        ./*) [ -f \"\$candidate\" ] || continue ;;
        *) command -v \"\$candidate\" >/dev/null 2>&1 || continue ;;
      esac
      if \"\$candidate\" --version >/dev/null 2>&1; then
        seed=\"\$candidate\"
        break
      fi
    done
    refresh_latest_seed() {
      if [ -n \"\$seed\" ] && \"\$seed\" self install --version latest \"bin/bashy\$ext\" >/dev/null 2>&1; then
        seed=\"./bin/bashy\$ext\"
        return 0
      fi
      if command -v outpost >/dev/null 2>&1 && outpost bashy --install-dir bin >/dev/null 2>&1; then
        seed=\"./bin/bashy\$ext\"
        return 0
      fi
      if fetch_release_seed latest; then
        seed=\"./bin/bashy\$ext\"
        return 0
      fi
      return 1
    }
    if [ \"\$mode\" = release ]; then
      if [ -n \"\$seed\" ] && \"\$seed\" self install --version \"\$ref\" \"bin/bashy\$ext\" >/dev/null 2>&1; then
        seed=\"./bin/bashy\$ext\"
      elif command -v outpost >/dev/null 2>&1; then
        outpost bashy --install-dir bin >/dev/null
        seed=\"./bin/bashy\$ext\"
      elif fetch_release_seed \"\$ref\"; then
        seed=\"./bin/bashy\$ext\"
      fi
      [ -n \"\$seed\" ] || { echo \"fleet prepare: no released bashy seed for \$ref\" >&2; exit 127; }
      \"\$seed\" --version
      exit 0
    fi
    refresh_latest_seed || true
    if [ \"\$ref\" != HEAD ]; then
      if command -v git >/dev/null 2>&1; then
        git fetch --all --tags --quiet || true
        git checkout \"\$ref\"
      elif [ -n \"\$seed\" ]; then
        \"\$seed\" git fetch --all --tags --quiet || true
        \"\$seed\" git checkout \"\$ref\"
      else
        echo \"fleet prepare: cannot checkout \$ref without git or bashy git\" >&2
        exit 127
      fi
    fi
    root=\"\$(pwd)\"
    if [ -n \"\$seed\" ]; then
      if \"\$seed\" self build \"bin/bashy\$ext\" --version \"\$ref\" >/dev/null 2>&1; then
        \"./bin/bashy\$ext\" dag build VERSION=\"\$ref\"
      else
        BASHY=\"\$seed\" \"\$seed\" dag build VERSION=\"\$ref\"
      fi
      fix_windows_ext
    elif command -v go >/dev/null 2>&1; then
      build_id=\"\"
      if [ -e .git ] && git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
        build_id=\$(git describe --tags --exact-match HEAD 2>/dev/null || git rev-parse --short=7 HEAD 2>/dev/null || true)
        if [ -n \"\$build_id\" ]; then
          if ! git diff --quiet --ignore-submodules -- 2>/dev/null || ! git diff --cached --quiet --ignore-submodules -- 2>/dev/null; then
            build_id=\"\$build_id-dirty\"
          fi
        fi
      fi
      shell_runtime_commit=\$(sed -n -E 's|^[[:space:]]*(require[[:space:]]+)?github[.]com/qiangli/bash[[:space:]]+([^[:space:]]+).*|\2|p' go.mod)
      shell_runtime_commit_time=
      LDFLAGS=\"-w -X github.com/bashsharp/bashsharp/cli.bashVersion=5.3.0(1)-bashy-\$ref -X github.com/bashsharp/bashsharp/cli.buildID=\$build_id -X github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommit=\$shell_runtime_commit -X github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommitTime=\$shell_runtime_commit_time\"
      ./scripts/build-bashy-artifact.sh \"bin/bashy\$ext\" \"\$LDFLAGS\"
      \"./bin/bashy\$ext\" dag build VERSION=\"\$ref\"
      fix_windows_ext
    elif command -v outpost >/dev/null 2>&1; then
      outpost bashy --install-dir bin >/dev/null
      \"./bin/bashy\$ext\" dag build VERSION=\"\$ref\"
      fix_windows_ext
    elif fetch_release_seed latest; then
      \"./bin/bashy\$ext\" dag build VERSION=\"\$ref\"
      fix_windows_ext
    else
      echo \"fleet prepare: no bashy seed, go, outpost, or release download path available\" >&2
      exit 127
    fi"
done
```

### test-bash-chunks-fleet
Run the GNU Bash 5.3 chunked suite through the configured development fleet
using the container-normalized lane. The committed `chunks.json` manifest
defines the 8 chunks; the fleet only decides how many of those chunks can run
concurrently. Typical host roles include:

- `local` (this dev-host checkout)
- the Linux or macOS peer host (`linux-host=/path/to/bashy`)
- the Windows host (`windows-host=C:/path/to/bashy`)

Each remote entry points at that host's bashy checkout. `test-bash-fleet-prepare`
ensures a usable bashy exists first; the remote checkouts must still contain the
source, sibling repos, external Bash 5.3 test data, and a working container
substrate. Set `BASHY_FLEET_HOSTS` (or per-run `HOSTS`) to space-separated
`local` or `host=/path/to/bashy` entries in private operator configuration;
there is no built-in host list. Use `TARGET=test-bash` with `dag-fanout`
directly when native baremetal behavior is the coverage goal.
Requires: build, test-bash-data, test-bash-fleet-check

```bash
set -e
hosts="${HOSTS:-${BASHY_FLEET_HOSTS:-}}"
set -- $hosts
if [ "$#" -eq 0 ]; then
  echo 'test-bash-chunks-fleet: BASHY_FLEET_HOSTS is unset; set BASHY_FLEET_HOSTS="local linux-host=/path/to/bashy windows-host=C:/path/to/bashy" (or pass HOSTS=...)' >&2
  exit 2
fi
BASHY_EXE="${BASHY:-bashy}"
BASH53_TESTDATA_REPO="${BASH53_TESTDATA_REPO:-https://github.com/qiangli/bash53-testdata}" \
HOSTS="$hosts" \
"$BASHY_EXE" dag test-bash-chunks-container
```

### test-bash-chunks-tune
Tune GNU Bash 5.3 chunk assignments with bounded repeated fanout runs. Each
round replans from the latest `bin/bash53-durations.tsv`, and the best observed
assignment is saved to `bin/bash53-chunks.plan.tsv` for manual review before
updating committed `chunks.json`. Set `MAX_ROUNDS=5`, `SETTLE_ROUNDS=2`, and
optionally `HOSTS=...`.
Requires: build, test-bash-data

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
mkdir -p bin
TARGET="${TARGET:-test-bash-run}" \
PREP_TARGET="${PREP_TARGET:-test-bash-prepare}" \
ITEM_LIST_TARGET="${ITEM_LIST_TARGET:-test-bash-list}" \
ITEM_ENV="${ITEM_ENV:-TESTS}" \
FANOUT_ITEMS="${FANOUT_ITEMS:-${TESTS:-}}" \
DURATIONS_FILE="${DURATIONS_FILE:-bin/bash53-durations.tsv}" \
PLAN_FILE="${PLAN_FILE:-bin/bash53-chunks.plan.tsv}" \
"$BASHY_EXE" dag dag-fanout-tune
```

### test-bash-container
Run the authoritative 86-fixture Bash 5.3 gate in a self-contained Linux image
through bashy podman (mode 0, BASH53_BASHPP=0).
Effects: exec, net, read, write

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
BASH53_BASHPP=0 BASH53_OCI="${BASH53_OCI:-$BASHY_EXE podman}" \
  scripts/test-bash-container.sh
```

### test-bash-container-bashpp
Run the same hermetic 86-fixture gate with Bash++ selected explicitly for each
top-level testee process (mode 1, BASH53_BASHPP=1).
Effects: exec, net, read, write

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
BASH53_BASHPP=1 BASH53_OCI="${BASH53_OCI:-$BASHY_EXE podman}" \
  scripts/test-bash-container.sh
```

### test-bash-gate
Release gate, sealed 86/86 in both modes (off then on).
Writes bin/bash53-evidence-{0,1}.json; BASH53_BASELINE compares fixture names.
Effects: exec, net, read, write

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
BASH53_BASHPP=0 BASH53_GATE=1 BASH53_OCI="${BASH53_OCI:-$BASHY_EXE podman}" \
  scripts/test-bash-container.sh
BASH53_BASHPP=1 BASH53_GATE=1 BASH53_OCI="${BASH53_OCI:-$BASHY_EXE podman}" \
  scripts/test-bash-container.sh
```

### test-posix-profile-d
Print the procedure for the licensed POSIX run of the pure-Go product
(Profile D: this shell plus the pure-Go utilities, with no GNU or host utility
supplying anything). Profile D is the certification scope and the only
licensed run whose results say anything about a utility. `test-posix-shell`
below is the shell-only regression (Profile B: 1 set, 493 test purposes, GNU
and host utilities around the shell) and is a different test; a result from
it is never evidence for a utility.

The executable procedure is a Bash# skill-script in the private licensed
harness (`posix-profile-d.bsh`, with the harness's own `DAG.md` targets); this
target prints its sequence, from sealed candidate bundle to retired host and
the result table whose checksum two runs of one candidate must share. The
public background is the kb page `full-profile-d-posix-runbook`.
Effects: exec, read

```bash
set -eu
: "${VSC_PCTS_HARNESS_DIR:?set VSC_PCTS_HARNESS_DIR to the licensed harness checkout}"
s="$VSC_PCTS_HARNESS_DIR/posix-profile-d.bsh"
if [ ! -x "$s" ]; then
  echo "test-posix-profile-d: $s is missing; update the licensed harness checkout (git pull there), then run this target again" >&2
  exit 1
fi
exec "$s" --skill
```

### test-posix-shell
Run the licensed POSIX Profile B **shell-only** release gate, explicitly and
only from a clean, pushed Bashy checkout at the supervisor-approved commit.
The private harness and approval remain outside this repository. Its supervisor
issues a 10-field `.vsc-phase-gate` file (gitignored, mode 0600) in the private
harness checkout; this target never issues or edits approval. Configure a new
unique arm and new private/public evidence roots outside Git, then run:

    cd /absolute/path/to/bashy
    export VSC_PCTS_HARNESS_DIR=/absolute/path/to/private/harness
    export VSC_DO_STATE_DIR=/absolute/path/to/test-host-state-root
    export VSC_DO_STATE="$VSC_DO_STATE_DIR/state"
    export VSC_SHELL_ARM=shell-only-unique-arm-name
    export VSC_PRIVATE_EVIDENCE_DIR=/absolute/path/to/new-private-evidence
    export VSC_PUBLIC_EVIDENCE_DIR=/absolute/path/to/new-public-evidence
    bashy dag test-posix-shell

The DAG passes its absolute source root as `BASHY_SOURCE_DIR`. The private
wrapper checks its clean HEAD and sibling pins against the approval before
transfer, builds `cmd/sh` on the leased Linux test host, wires it as the pure SUT, runs preflight and
phase gate, then dispatches **one shell set/493 TPs** under the original
envelope with external GNU/system providers and no utility sets. It retrieves
sealed evidence into the configured roots and must return success only for
493 certification-pass-group TPs, zero blockers, caps, and runner failures.
Record the arm, exact approved commits, public ledger/runner hashes, and
retrieval verdict in the release evidence. Missing harness/approval, source
drift, incomplete receipt, or any red TP exits nonzero and blocks the Bashy
POSIX release gate. The local strict `bin/sh` build checks the same
source/target recipe; the leased Linux test host rebuilds its own Linux SUT bytes. The GNU-compatible
`bin/bash` 86-fixture gate remains separate.
Effects: cred, exec, net, read, write

```bash
set -eu
BASHY_EXE="${BASHY:-bashy}"
: "${VSC_PCTS_HARNESS_DIR:?set VSC_PCTS_HARNESS_DIR to the licensed harness checkout}"
: "${VSC_DO_STATE_DIR:?set VSC_DO_STATE_DIR to the approved leased test-host state directory}"
: "${VSC_DO_STATE:?set VSC_DO_STATE to the approved leased test-host state file (e.g. \$VSC_DO_STATE_DIR/state)}"
: "${VSC_SHELL_ARM:?set VSC_SHELL_ARM to a new shell-only arm name}"
: "${VSC_PRIVATE_EVIDENCE_DIR:?set VSC_PRIVATE_EVIDENCE_DIR outside Git}"
: "${VSC_PUBLIC_EVIDENCE_DIR:?set VSC_PUBLIC_EVIDENCE_DIR outside Git}"
gate="$VSC_PCTS_HARNESS_DIR/scripts/release-posix-shell-gate.sh"
if [ ! -x "$gate" ]; then
  echo "test-posix-shell: licensed gate wrapper missing or not executable" >&2
  exit 1
fi
export BASHY_SOURCE_DIR="$(pwd -P)"
"$BASHY_EXE" dag build-sh
env "$gate"
```

### build-image
The offline bashy image from this checkout (Sprint 227, "Bashy is all you
need"): build the static `bashy_scratch` linux artifact for
`BASHY_IMAGE_ARCH` (default: the host arch — what podman runs natively, also
inside the macOS/Windows machine) and wrap it `FROM scratch` through
`bashy self image`, which builds via `bashy podman` — the engine bashy
provisions for itself. A user with only the release download runs
`bashy self image` (it fetches the published artifact instead); this target is
the repo/CI form that images the CANDIDATE. Then:

    bashy podman run --rm --network=none -v "$PWD:/work" -w /work localhost/bashy:<ver>-linux-<arch> --bashsharp ./script.bsh


```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
arch="${BASHY_IMAGE_ARCH:-$("$BASHY_EXE" go env GOARCH)}"
version="${BASHY_IMAGE_VERSION:-dev}"
"$BASHY_EXE" dag build-bashy-scratch BASHY_SCRATCH_GOARCH="$arch"
BASHY_SCRATCH_BIN="bin/scratch/bashy-linux-$arch" "$BASHY_EXE" self image --arch "$arch" --version "$version"
```

### smoke-airgap
The airgap gate (Sprint 227): build the offline image (`build-image`) and
prove every row of `docs/airgap-image.md` — shell modes, every builtin,
every coreutil, every yoke verb — under `--network=none --read-only
--cap-drop=ALL`, through `bashy podman`. SKIPs without a usable engine; with
one, any failing row or a doc table that differs from the measurement fails.
`AIRGAP_WRITE_DOC=1` regenerates the table. The gate that fails without an
engine is `contained-gate`, on the gate host for every merge to main; the
Linux CI job (`airgap-image.yml`, amd64 + arm64) is manual.

```bash
set -e
BASHY="${BASHY:-bashy}" scripts/airgap-container-smoke.sh
```

### smoke-self-contained-image
"Bashy is all you need" (Sprint 227), as one gate: from the PUBLISHED release
archive of `SELF_TAG` (e.g. `v0.25.0-dev`), on a PATH scrubbed of
git/go/cc/podman/docker and an empty cache, run `bashy self image` and
`bashy podman run --network=none` on a Bash# script, then print the
provision inventory (what bashy fetched, with digests) — the doc's "What
the host needs". Never SKIPs. Run it on each OS the doc claims.

```bash
set -e
[ -n "${SELF_TAG:-}" ] || { echo "SELF_TAG=vX.Y.Z[-dev] is required" >&2; exit 2; }
scripts/self-contained-image-smoke.sh "$SELF_TAG"
```

### test-bash-container-prepare
Prepare the GNU Bash 5.3 container-normalized lane once per host. This builds
the host-architecture Linux testee and harness and validates the current
bashy's container surface before fanout starts.
Requires: test-bash-data
Effects: destroy, exec, net, persist, write

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
host_goos="$("$BASHY_EXE" go env GOOS)"
host_goarch="$("$BASHY_EXE" go env GOARCH)"
ext=""
[ "$host_goos" = windows ] && ext=.exe
testee_dir="bin/bash-linux-${host_goarch}"
testee="${testee_dir}/bash"
harness="bin/bash53suite-linux-${host_goarch}"
[ -f "$testee_dir" ] && rm -f "$testee_dir"
mkdir -p "$testee_dir"
GOOS=linux GOARCH="$host_goarch" CGO_ENABLED=0 scripts/go-product.sh build -trimpath -o "$testee" github.com/qiangli/bash/cmd/bash
GOOS=linux GOARCH="$host_goarch" CGO_ENABLED=0 "$BASHY_EXE" go build -trimpath -o "$harness" ./tools/bash53suite
oci="${BASH53_OCI:-$BASHY_EXE podman}"
$oci info >/dev/null
# Build the locale-baked, hexdump-carrying substrate so the container lane
# reproduces the native gate (the stock gcc image is missing both, and its
# default root user trips the fixtures that refuse to run as root — the lane
# runs it non-root via --userns=keep-id). Layer-cached, so a no-change rebuild
# is instant.
image="${BASH53_IMAGE:-localhost/bash53-conformance:latest}"
$oci build -t "$image" -f tools/bash53-container/Containerfile tools/bash53-container
```

### test-bash-container-run
Run the GNU Bash 5.3 container harness against an already prepared checkout.
This is the chunk worker leaf used by `test-bash-chunks-container`.
Effects: exec, net, persist, read

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
host_goos="$("$BASHY_EXE" go env GOOS)"
host_goarch="$("$BASHY_EXE" go env GOARCH)"
runner="${BASH53_RUNNER:-container-${host_goarch}-$(printf '%s' "$(hostname)" | sha256sum | cut -c1-8)}"
ext=""
[ "$host_goos" = windows ] && ext=.exe
testee_dir="bin/bash-linux-${host_goarch}"
testee="${testee_dir}/bash"
harness="bin/bash53suite-linux-${host_goarch}"
[ -x "$testee" ] || { echo "missing $testee; run bashy dag test-bash-container-prepare" >&2; exit 2; }
[ -x "$harness" ] || { echo "missing $harness; run bashy dag test-bash-container-prepare" >&2; exit 2; }
repo="$("$BASHY_EXE" pwd)"
tests_root="$(cd external/bash-5.3 && pwd -P)"
oci="${BASH53_OCI:-$BASHY_EXE podman}"
image="${BASH53_IMAGE:-localhost/bash53-conformance:latest}"
# Run as a non-root uid so the fixtures that refuse to run as root (test,
# new-exp, execscript) and the permission-sensitive ones (redir) behave as they
# do natively. The harness copies the corpus to a private tree under the
# container's writable /tmp (os.MkdirTemp) and reads the world-executable testee
# off the /work mount, so a plain numeric --user needs no host-uid match and no
# passwd entry. We deliberately do NOT use --userns=keep-id: its per-container
# userns+devpts setup races when chunk containers are created at the same
# instant on one host (`crun: mount devpts ... Invalid argument`), whereas plain
# --user has no such race. (A very high single-host fan-out can still exhaust the
# container VM's memory/pid budget and lose the heaviest chunks; the fleet lane
# spreads chunks across separate hosts, so each runs only a few at once and stays
# well under that ceiling.)
$oci run --rm \
  --user 1000:1000 \
  -v "$repo:/work" \
  -v "$tests_root:/bash53" \
  -w /work \
  -e TESTS="${TESTS:-}" \
  -e CHUNK="${CHUNK:-}" \
  -e BASH53_TIMEOUT="${BASH53_TIMEOUT:-}" \
  -e BASH53_JOBS_TIMEOUT="${BASH53_JOBS_TIMEOUT:-}" \
  -e BASH53_RUNNER="$runner" \
  "$image" \
  "./$harness" -tests-dir /bash53/tests -bash "./$testee"
```

### test-bash-chunks-container
Run GNU Bash 5.3 compatibility chunks in the container-normalized lane. This is
the fleet-safe target for heterogeneous hosts: each worker runs the same Linux
container substrate, while the native `test-bash-chunks` target remains
available for explicit baremetal OS coverage. Chunk membership and chunk count
come from committed `chunks.json`.
Requires: test-bash-data

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
mkdir -p bin
pinned_chunks="$("$BASHY_EXE" go run ./tools/bash53suite -chunk-count)"
if [ -n "${CHUNKS:-}" ] && [ "$CHUNKS" != "$pinned_chunks" ]; then
  echo "test-bash-chunks-container: CHUNKS=$CHUNKS conflicts with chunks.json chunk_count=$pinned_chunks" >&2
  exit 2
fi
TARGET="${TARGET:-test-bash-container-run}" \
PREP_TARGET="${PREP_TARGET:-test-bash-container-prepare}" \
CHUNKS="$pinned_chunks" \
FANOUT_OK_GREP="${FANOUT_OK_GREP:-^Results:}" \
FANOUT_RETRY="${FANOUT_RETRY:-3}" \
"$BASHY_EXE" dag dag-fanout
```

### test-bash-chunks-container-tune
Tune GNU Bash 5.3 container-normalized chunk assignments. This should be used
for fleet throughput tuning; use `test-bash-chunks-tune` only for native
baremetal timing.
Requires: test-bash-data

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
mkdir -p bin
TARGET="${TARGET:-test-bash-container-run}" \
PREP_TARGET="${PREP_TARGET:-test-bash-container-prepare}" \
ITEM_LIST_TARGET="${ITEM_LIST_TARGET:-test-bash-list}" \
ITEM_ENV="${ITEM_ENV:-TESTS}" \
FANOUT_ITEMS="${FANOUT_ITEMS:-${TESTS:-}}" \
DURATIONS_FILE="${DURATIONS_FILE:-bin/bash53-container-durations.tsv}" \
PLAN_FILE="${PLAN_FILE:-bin/bash53-container-chunks.plan.tsv}" \
"$BASHY_EXE" dag dag-fanout-tune
```

### yash
**yash POSIX (`-p`) conformance test** — the POSIX-conformance frontier metric
(an INFO probe, not a 0/1 gate). Cross-builds the pure `cmd/bash` for the
container arch, clones yash's GPL test suite into a gitignored cache
(`.yash-tests/`, never vendored), and runs the testee in POSIX mode across two
oracle panels (alpine: bash 5.3/dash/ash/yash/mksh/loksh/zsh; debian adds
posh/ksh93), reporting bashy's pass rate vs each. Needs a container engine
(`bashy podman` on a unix host, or docker). Current claims point to `yash-chunks.json` and
`docs/public-claims-evidence.md`: fixture completion is not assertion conformance.
Recheck per-panel assertion counts on the RC; older panel results remain in
`docs/cross-shell-conformance-baseline.md` as historical evidence.
Effects: write

```bash
scripts/yash-posix-suite.sh
```

### yash-list
List chunkable yash POSIX suite files. The GPL yash test checkout remains a
gitignored runtime cache; this target only prints file basenames for DAG fanout.
Effects: write, net

```bash
scripts/yash-posix-suite.sh --list
```

### yash-chunk
Run one chunk of the yash POSIX INFO suite. `YASH_TESTS` is normally supplied by
`dag-fanout`; set it manually for local triage, for example
`YASH_TESTS="alias-p arith-p" bashy dag yash-chunk`.
Effects: write

```bash
scripts/yash-posix-suite.sh "${YASH_OUT:-}"
```

### yash-chunks
Run the yash POSIX INFO suite through generic DAG fanout. Completion is the
success criterion: yash failures are measured and reported by the suite, but
they are not a 0/1 gate for this repo.

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
mkdir -p bin
TARGET="${TARGET:-yash-chunk}" \
ITEM_LIST_TARGET="${ITEM_LIST_TARGET:-yash-list}" \
ITEM_ENV="${ITEM_ENV:-YASH_TESTS}" \
FANOUT_ITEMS="${FANOUT_ITEMS:-${YASH_TESTS:-}}" \
DURATIONS_FILE="${DURATIONS_FILE:-bin/yash-durations.tsv}" \
PLAN_FILE="${PLAN_FILE:-bin/yash-chunks.plan.tsv}" \
"$BASHY_EXE" dag dag-fanout
```

### yash-chunks-tune
Tune yash POSIX INFO suite chunk assignments with bounded repeated fanout runs.

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
mkdir -p bin
TARGET="${TARGET:-yash-chunk}" \
ITEM_LIST_TARGET="${ITEM_LIST_TARGET:-yash-list}" \
ITEM_ENV="${ITEM_ENV:-YASH_TESTS}" \
FANOUT_ITEMS="${FANOUT_ITEMS:-${YASH_TESTS:-}}" \
DURATIONS_FILE="${DURATIONS_FILE:-bin/yash-durations.tsv}" \
PLAN_FILE="${PLAN_FILE:-bin/yash-chunks.plan.tsv}" \
"$BASHY_EXE" dag dag-fanout-tune
```

### tidy
go mod tidy + gofmt -s -w . + go vet ./...
Effects: exec, net, write

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
"$BASHY_EXE" go mod tidy
"$BASHY_EXE" go fmt ./...
"$BASHY_EXE" go vet ./...
```

### clean
Remove built binaries.
Effects: destroy

```bash
bin_dir="${BIN_DIR:-bin}"
rm -rf "$bin_dir"
```

### build-bash
Build ONLY `bin/bash` — the pure Bash 5.3 drop-in from cmd/bash (import graph
never includes coreutils; ~5.7 MB). All the conformance harness needs. Uses
`scripts/go-product.sh build` so the startup signal contract is enabled.
Effects: cred, destroy, exec, net, read, write

```bash
set -e
bin_dir="${BIN_DIR:-bin}"
mkdir -p "$bin_dir"
BASHY_EXE="${BASHY:-bashy}"
go_cmd="${GO:-$BASHY_EXE go}"
goos="${GOOS:-$($go_cmd env GOOS)}"
ext=""
[ "$goos" = windows ] && ext=.exe
BUILD_ID="${BUILD_ID:-}"
if [ -z "$BUILD_ID" ] && [ -e .git ] && "$BASHY_EXE" git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  BUILD_ID=$("$BASHY_EXE" git --external=true describe --tags --exact-match HEAD 2>/dev/null || "$BASHY_EXE" git rev-parse --short=7 HEAD 2>/dev/null || true)
  if [ -n "$BUILD_ID" ]; then
    if ! "$BASHY_EXE" git --external=true diff --quiet --ignore-submodules -- 2>/dev/null || ! "$BASHY_EXE" git --external=true diff --cached --quiet --ignore-submodules -- 2>/dev/null; then
      BUILD_ID="${BUILD_ID}-dirty"
    fi
  fi
fi
SHELL_RUNTIME_COMMIT=$(sed -n -E 's|^[[:space:]]*(require[[:space:]]+)?github[.]com/qiangli/bash[[:space:]]+([^[:space:]]+).*|\2|p' go.mod)
SHELL_RUNTIME_COMMIT_TIME=
LDFLAGS="-s -w -X 'github.com/bashsharp/bashsharp/cli.bashVersion=5.3.0(1)-bashy-${VERSION:-dev}' -X 'github.com/bashsharp/bashsharp/cli.buildID=${BUILD_ID}' -X 'github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommit=${SHELL_RUNTIME_COMMIT}' -X 'github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommitTime=${SHELL_RUNTIME_COMMIT_TIME}'"
out="$bin_dir/bash"
if [ -n "${GO:-}" ]; then
  CGO_ENABLED=0 BASHY_EXE="" scripts/go-product.sh build -trimpath -ldflags "$LDFLAGS" -o "$out$ext" github.com/qiangli/bash/cmd/bash
else
  CGO_ENABLED=0 BASHY_EXE="$BASHY_EXE" scripts/go-product.sh build -trimpath -ldflags "$LDFLAGS" -o "$out$ext" github.com/qiangli/bash/cmd/bash
fi
# Clean obsolete payloads only after a successful replacement.
[ -n "$ext" ] || rm -f "$out.real"
echo "built $out (pure drop-in)"
```

### build-sh
Build ONLY `bin/sh` — the pure strict POSIX sh for the opt-in shell conformance gate.
Effects: cred, destroy, exec, net, read, write

```bash
set -e
bin_dir="${BIN_DIR:-bin}"
mkdir -p "$bin_dir"
BASHY_EXE="${BASHY:-bashy}"
go_cmd="${GO:-$BASHY_EXE go}"
goos="${GOOS:-$($go_cmd env GOOS)}"
ext=""
[ "$goos" = windows ] && ext=.exe
BUILD_ID="${BUILD_ID:-}"
if [ -z "$BUILD_ID" ] && [ -e .git ] && "$BASHY_EXE" git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  BUILD_ID=$("$BASHY_EXE" git --external=true describe --tags --exact-match HEAD 2>/dev/null || "$BASHY_EXE" git rev-parse --short=7 HEAD 2>/dev/null || true)
  if [ -n "$BUILD_ID" ]; then
    if ! "$BASHY_EXE" git --external=true diff --quiet --ignore-submodules -- 2>/dev/null || ! "$BASHY_EXE" git --external=true diff --cached --quiet --ignore-submodules -- 2>/dev/null; then
      BUILD_ID="${BUILD_ID}-dirty"
    fi
  fi
fi
SHELL_RUNTIME_COMMIT=$(sed -n -E 's|^[[:space:]]*(require[[:space:]]+)?github[.]com/qiangli/bash[[:space:]]+([^[:space:]]+).*|\2|p' go.mod)
SHELL_RUNTIME_COMMIT_TIME=
LDFLAGS="-s -w -X 'github.com/bashsharp/bashsharp/cli.bashVersion=5.3.0(1)-bashy-${VERSION:-dev}' -X 'github.com/bashsharp/bashsharp/cli.buildID=${BUILD_ID}' -X 'github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommit=${SHELL_RUNTIME_COMMIT}' -X 'github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommitTime=${SHELL_RUNTIME_COMMIT_TIME}'"
out="$bin_dir/sh"
if [ -n "${GO:-}" ]; then
  CGO_ENABLED=0 BASHY_EXE="" scripts/go-product.sh build -trimpath -ldflags "$LDFLAGS" -o "$out$ext" github.com/qiangli/bash/cmd/sh
else
  CGO_ENABLED=0 BASHY_EXE="$BASHY_EXE" scripts/go-product.sh build -trimpath -ldflags "$LDFLAGS" -o "$out$ext" github.com/qiangli/bash/cmd/sh
fi
# Clean obsolete payloads only after a successful replacement.
[ -n "$ext" ] || rm -f "$out.real"
echo "built $out (pure POSIX sh)"
```

### build-bashy
Build ONLY `bin/bashy` — the AgentOS shell from cmd/bashy. Set BASHY_TAGS to add
embed tags (embed_podman/…). Lean worker by default.
Effects: cred, exec, net, read, write

```bash
set -e
bin_dir="${BIN_DIR:-bin}"
mkdir -p "$bin_dir"
BASHY_EXE="${BASHY:-bashy}"
go_cmd="${GO:-$BASHY_EXE go}"
goos="${GOOS:-$($go_cmd env GOOS)}"
ext=""
[ "$goos" = windows ] && ext=.exe
"$BASHY_EXE" scripts/build-meet-spa.sh optional >/dev/null
# BUILD_ID from the caller wins (the official build image builds from source
# trees without .git and passes the commit); otherwise read it from git.
BUILD_ID="${BUILD_ID:-}"
if [ -z "$BUILD_ID" ] && [ -e .git ] && "$BASHY_EXE" git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  BUILD_ID=$("$BASHY_EXE" git --external=true describe --tags --exact-match HEAD 2>/dev/null || "$BASHY_EXE" git rev-parse --short=7 HEAD 2>/dev/null || true)
  if [ -n "$BUILD_ID" ]; then
    if ! "$BASHY_EXE" git --external=true diff --quiet --ignore-submodules -- 2>/dev/null || ! "$BASHY_EXE" git --external=true diff --cached --quiet --ignore-submodules -- 2>/dev/null; then
      BUILD_ID="${BUILD_ID}-dirty"
    fi
  fi
fi
SHELL_RUNTIME_COMMIT=$(sed -n -E 's|^[[:space:]]*(require[[:space:]]+)?github[.]com/qiangli/bash[[:space:]]+([^[:space:]]+).*|\2|p' go.mod)
SHELL_RUNTIME_COMMIT_TIME=
LDFLAGS="-s -w -X 'github.com/bashsharp/bashsharp/cli.bashVersion=5.3.0(1)-bashy-${VERSION:-dev}' -X 'github.com/bashsharp/bashsharp/cli.buildID=${BUILD_ID}' -X 'github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommit=${SHELL_RUNTIME_COMMIT}' -X 'github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommitTime=${SHELL_RUNTIME_COMMIT_TIME}'"
case "${GOOS:-$(uname -s)}" in
  linux|Linux) BASHY_LDFLAGS=${LDFLAGS#-s } ;;
  *) BASHY_LDFLAGS=$LDFLAGS ;;
esac
tags="${BASHY_TAGS:-}"
out="$bin_dir/bashy$ext"
if [ -n "${GO:-}" ]; then
  BASHY_EXE="" "$BASHY_EXE" scripts/build-bashy-artifact.sh "$out" "$BASHY_LDFLAGS" "$tags"
else
  BASHY_EXE="$BASHY_EXE" "$BASHY_EXE" scripts/build-bashy-artifact.sh "$out" "$BASHY_LDFLAGS" "$tags"
fi
echo "built $out (AgentOS)"
```

### native-build
Opt-in Linux amd64 self-build for a dedicated unprivileged gate account.
Run from a trusted driver checkout. Inputs are the pre-staged native runner,
the pinned Bashy, a clean standalone checkout, its full commit, a verified Go
SDK and trusted tree digest from preload, and an expanded Go module cache.
Choose a new output path outside the input trees on a filesystem with room
for the cold build. No engine fallback. See tools/bashy-build/README.md.
Effects: exec, read, write

```bsh
set -eu
"${NATIVE_RUNNER:?set the trusted absolute runner path}" \
  -source "${NATIVE_SOURCE:?set the frozen checkout}" -commit "${COMMIT:?set the full SHA}" \
  -bashy "${NATIVE_BASHY:?set the locked Bashy}" -go "${NATIVE_GO:?set the Go SDK}" \
  -go-sha256 "${NATIVE_GO_SHA256:?set the trusted tree digest}" \
  -modules "${NATIVE_MODULES:?set the preloaded module cache}" -out "${NATIVE_OUT:?set a fresh output path}"
```

### build-bashy-scratch
Build the lean, static linux Bashy profile used by Cloudbox and by the offline image (`bashy self image`).
The stable amd64 artifact path is bin/scratch/bashy-linux-amd64; BASHY_SCRATCH_GOARCH=arm64
builds bin/scratch/bashy-linux-arm64 (override BASHY_SCRATCH_ARTIFACT to move it).
Effects: cred, exec, net, read, write

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
bin_dir="${BIN_DIR:-bin}"
arch="${BASHY_SCRATCH_GOARCH:-amd64}"
out="${BASHY_SCRATCH_ARTIFACT:-}"
if [ -z "$out" ] || { [ "$out" = "$bin_dir/scratch/bashy-linux-amd64" ] && [ "$arch" != amd64 ]; }; then
  out="$bin_dir/scratch/bashy-linux-$arch"
fi
mkdir -p "$(dirname "$out")"
echo "building static linux/$arch Bashy at $out ..."
BUILD_ID="${BUILD_ID:-}"
if [ -z "$BUILD_ID" ] && [ -e .git ] && "$BASHY_EXE" git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  BUILD_ID=$("$BASHY_EXE" git --external=true describe --tags --exact-match HEAD 2>/dev/null || "$BASHY_EXE" git rev-parse --short=7 HEAD 2>/dev/null || true)
  if [ -n "$BUILD_ID" ]; then
    if ! "$BASHY_EXE" git --external=true diff --quiet --ignore-submodules -- 2>/dev/null || ! "$BASHY_EXE" git --external=true diff --cached --quiet --ignore-submodules -- 2>/dev/null; then
      BUILD_ID="${BUILD_ID}-dirty"
    fi
  fi
fi
SHELL_RUNTIME_COMMIT=$(sed -n -E 's|^[[:space:]]*(require[[:space:]]+)?github[.]com/qiangli/bash[[:space:]]+([^[:space:]]+).*|\2|p' go.mod)
SHELL_RUNTIME_COMMIT_TIME=
LDFLAGS="-s -w -X 'github.com/bashsharp/bashsharp/cli.bashVersion=5.3.0(1)-bashy-${VERSION:-dev}' -X 'github.com/bashsharp/bashsharp/cli.buildID=${BUILD_ID}' -X 'github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommit=${SHELL_RUNTIME_COMMIT}' -X 'github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommitTime=${SHELL_RUNTIME_COMMIT_TIME}'"
BASHY_LDFLAGS=${LDFLAGS#-s }
if [ -n "${GO:-}" ]; then
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" BASHY_EXE="" "$BASHY_EXE" scripts/build-bashy-artifact.sh "$out" "$BASHY_LDFLAGS" "bashy_scratch"
else
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" BASHY_EXE="$BASHY_EXE" "$BASHY_EXE" scripts/build-bashy-artifact.sh "$out" "$BASHY_LDFLAGS" "bashy_scratch"
fi
```

### test-bash-fixtures
Ensure the pinned GNU Bash 5.3 fixtures are present.
The default tree is SHA-256 verified, cached under the user cache directory,
and linked at external/bash-5.3. A custom BASH_TESTS_DIR is never downloaded.
Effects: exec, net, read, write

```bash
set -e
BASHY_EXE="${BASHY:-bashy}"
go_cmd="${HOST_GO:-${GO:-$BASHY_EXE go}}"
BASH_TESTS_DIR="${BASH_TESTS_DIR:-external/bash-5.3/tests}"
if [ "$BASH_TESTS_DIR" = "external/bash-5.3/tests" ]; then
  $go_cmd run ./tools/bash53fixtures -root "$(pwd -P)" >/dev/null
elif [ ! -d "$BASH_TESTS_DIR" ]; then
  echo "test-bash-fixtures: custom BASH_TESTS_DIR is missing: $BASH_TESTS_DIR" >&2
  exit 2
fi
```

### build-fips
Build both binaries against the Go FIPS 140-3 Cryptographic Module
(GOFIPS140=v1.0.0). Go cryptography without BoringCrypto; Darwin releases
still link the inherited-signal C constructor via CGo (see
`docs/public-claims-evidence.md`). Use GODEBUG=fips140=on at
runtime (keeps md5sum working), not fips140=only.
Sources: cmd, internal, go.mod, go.sum
Generates: bin/bash, bin/bashy
Effects: exec, net, write

```bash
set -e
mkdir -p bin
BASHY_EXE="${BASHY:-bashy}"
V="${GOFIPS140_VERSION:-v1.0.0}"
echo "building with the Go FIPS 140-3 module (GOFIPS140=$V) ..."
GOFIPS140="$V" scripts/go-product.sh build -trimpath -o bin/bash github.com/qiangli/bash/cmd/bash
tags=""; [ -n "${BASHY_TAGS:-}" ] && tags=${BASHY_TAGS}
GOFIPS140="$V" BASHY_EXE="$BASHY_EXE" "$BASHY_EXE" scripts/build-bashy-artifact.sh bin/bashy "-w" "$tags"
echo "built bin/{bash,bashy} in FIPS mode"
```

### test-bash-helpers
Compile the recho/zecho/xcase C helpers the bash-5.3 suite needs (the only place
`cc` is invoked — for test fixtures, not for bashy). Also stubs external/config.h.
Requires: test-bash-data
Sources: external/bash-5.3
Effects: write

```bash
set -e
D="${BASH_TESTS_DIR:-external/bash-5.3/tests}"
cd "$D"
[ -f recho ] || cc -o recho ../support/recho.c 2>/dev/null || true
[ -f zecho ] || cc -o zecho ../support/zecho.c 2>/dev/null || true
[ -f xcase ] || cc -o xcase ../support/xcase.c 2>/dev/null || true
[ -f ../config.h ] || for i in $(seq 1 128); do printf '/* stub config.h line %03d */\n' "$i"; done > ../config.h
echo "test-bash-helpers: recho/zecho/xcase + config.h ready"
```

### test-bash-parallel
The **canonical 86/86 gate** — the bash-5.3 fixture suite fanned across cores via
the single `tools/bash53suite` runner. Same runner as `test-bash`; parallel is
the fast path. JOBS overrides the worker count.
Requires: build-bash, test-bash-helpers
Sources: tools/bash53suite, external/bash-5.3
Effects: write

```bash
set -e
JOBS="${JOBS:-}" BASH_TESTS_DIR="${BASH_TESTS_DIR:-external/bash-5.3/tests}" BASH_TEST_SKIP="${BASH_TEST_SKIP:-}" /bin/bash scripts/test-bash-parallel.sh
```

### test-uutils
Contained uutils/coreutils suite vs the pure-Go multicall (INFO metric).
Requires the offline dependency image from `prepare-uutils-image`.
Sources: scripts/uutils-scoreboard.sh, scripts/uutils-scoreboard-inner.sh
Effects: write

```bash
set -e
scripts/uutils-scoreboard.sh "${UUTILS_OUT:-}"
```

### prepare-uutils-image
Prepare the dependency-only OCI image. This networked step runs
`cargo fetch --locked` during image construction, but never builds or executes
the foreign suite.
Sources: scripts/uutils-prepare-image.sh, scripts/uutils.Containerfile
Effects: write, net

```bash
set -e
scripts/uutils-prepare-image.sh
```

### test-uutils-safety
Bounded containment/parser regression tests using synthetic logs and a stub OCI
runtime only. Never invokes cargo or uutils.
Sources: scripts/test-uutils-scoreboard.sh, scripts/uutils-oci-lib.sh, scripts/uutils-scoreboard-parse.sh
Effects: write

```bash
set -e
scripts/test-uutils-scoreboard.sh
```

### test-zsh
zsh-own-suite Tier-0 scoreboard (tools/ztst runner; INFO metric, not a gate).
Sources: scripts/zsh-scoreboard.sh
Effects: write

```bash
set -e
scripts/zsh-scoreboard.sh "${ZSH_OUT:-}"
```

### hooks
Install the git pre-push hook (pin-drift guard). Bypass with `git push --no-verify`.
Effects: write

```bash
"${BASHY:-bashy}" git config core.hooksPath scripts/hooks
echo "hooks: core.hooksPath -> scripts/hooks (bypass with 'git push --no-verify')"
```

### test-uutils-list
Print the current uutils failure list (INFO; the -list companion to test-uutils).
Sources: scripts/uutils-scoreboard.sh
Effects: read

```bash
set -e
scripts/uutils-scoreboard.sh --list "${UUTILS_OUT:-}"
```

### test-zsh-list
Print the current bashy-specific zsh failure list (INFO; companion to test-zsh).
Sources: scripts/zsh-scoreboard.sh
Effects: read

```bash
set -e
scripts/zsh-scoreboard.sh --list "${ZSH_OUT:-}"
```

### dks-conformance-apply
Submit the self-contained GNU Bash or yash conformance image as an Indexed DKS
Job. `VENUE=vk-podman` selects all eligible Podman virtual nodes and enables the
bounded terminal-status evidence fallback; `VENUE=agent` retains the ordinary
k3s lane for comparison. Set `IMAGE` to a registry-addressable digest/tag for
vk-podman (or a side-loaded image for agent), plus the suite-specific
`SUITE_CMD`. Chunk membership comes from the committed manifest, never current
fleet size.

```bash
set -e
: "${IMAGE:?set IMAGE to the self-contained conformance image}"
. scripts/dks-profile.sh
dks_kubectl_init "$BASHY kubectl"
scripts/dag-to-k8s-job.sh | dks_kubectl apply -f -
```

### dks-conformance-result
Aggregate one completed DKS conformance Job. Reads ordinary Kubernetes logs
when available and falls back to the opted-in terminal log tail on virtual
nodes. Missing chunks or missing `Results:` evidence fail closed.
Effects: net, read

```bash
set -e
scripts/k8s-job-aggregate.sh
```

### dks-native-apply
Submit one native-platform task to a real `vk-native` host. `TARGET_OS` is
required (`linux`, `darwin`, or `windows`); optionally constrain
`TARGET_ARCH`/`TARGET_HOST`. `ARTIFACT_URL`, `ARTIFACT_SHA256`, and
`ARTIFACT_PATH` identify the immutable published Bashy release input. This
proves the verified candidate executes on the host OS rather than in the host's
Linux agent/container runtime. `TASK=smoke|build|unit|bash53|yash`; source tasks also
require immutable `SOURCE_REF`, and `bash53` requires `BASH53_TESTDATA_REPO`.
The `yash` task likewise requires immutable `YASH_TESTDATA_REPO` and
`YASH_TESTDATA_REF` inputs.

```bash
set -e
: "${TARGET_OS:?set TARGET_OS to linux, darwin, or windows}"
. scripts/dks-profile.sh
dks_kubectl_init "$BASHY kubectl"
scripts/dks-native-job.sh | dks_kubectl apply -f -
```

### dks-native-result
Validate one native-platform DKS Job from its bounded terminal RunRecord. A
Succeeded Pod without the `DKS_RESULT` marker is INCOMPLETE, never a pass.
Effects: net, read

```bash
set -e
scripts/dks-native-result.sh
```

### dks-release-gate
Fail-closed pre-tag release gate over explicit completed DKS Jobs.
`EXPECTED_SOURCE_REF` is the exact Bashy commit; `NATIVE_JOBS` and
`CONFORMANCE_JOBS` are space-separated Job names. By default the native
evidence must cover Linux, macOS, and Windows; override
`REQUIRED_PLATFORMS` only for a deliberately narrower non-release run.
Effects: net, read

```bash
set -e
scripts/dks-release-gate.sh
```

### release-dist
Build the frozen candidate on BASHY_RELEASE_GATE_HOST. See docs/release-runbook.md for inputs.
Effects: cred, exec, net, read, write

```bsh
echo 'release-dist: pinned sources, preload, preflight, verify, dist, verify, receipt' >&2
set -euo pipefail
: "${TAG:?set TAG to the candidate vX.Y.Z[-rc.N]-dev}"
[[ $TAG =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?-dev$ ]] || { echo "invalid candidate TAG" >&2; exit 2; }
: "${BASHY_RELEASE_GATE_HOST:?set BASHY_RELEASE_GATE_HOST to the gate SSH target}"
: "${COMMIT:?set COMMIT to the full candidate SHA}"
[[ $COMMIT =~ ^[0-9a-f]{40}$ ]] || { echo 'COMMIT must be a full SHA' >&2; exit 2; }
# The remote prefix is trusted operator configuration (for example a WSL launcher).
module=$(LC_ALL=C awk '$1=="module" {print $2;exit}' go.mod)
[[ $module =~ ^github\.com/[a-zA-Z0-9._-]+/bashy$ ]]
. scripts/release-ssh.sh
release_ssh dist "$BASHY_RELEASE_GATE_HOST" "${BASHY_RELEASE_GATE_PREFIX:-} bashy --bashsharp -s -- $TAG $COMMIT $module" <<'GATE'
set -euo pipefail
self=$(type -P bashy)
tag=$1 commit=$2 module=$3
root=$(mktemp -d "${TMPDIR:-/tmp}/bashy-dist.XXXXXXXX")
echo "release source and evidence root: $root"
cd "$root"
"$self" git clone "https://$module.git" bashy
"$self" git -C bashy checkout --detach "$commit"
printf '{"tag":"%s","sources":{"bashy":{"path":"bashy","commit":"%s"}' "$tag" "$commit" > dist-inputs.json
for name in bash outpost yoke; do
  sibling=${module%/*}/$name
  version=$(LC_ALL=C awk -v m="$sibling" '$1==m {print $2} $1=="require" && $2==m {print $3}' bashy/go.mod)
  [[ -n $version ]] || { echo "missing $sibling pin" >&2; exit 1; }
  rev=$version
  [[ $version =~ -([0-9a-f]{12})$ ]] && rev=${BASH_REMATCH[1]}
  "$self" git clone "https://$sibling.git" "$name"
  "$self" git -C "$name" checkout --detach "$rev"
  sha=$("$self" git -C "$name" rev-parse HEAD)
  printf ',"%s":{"path":"%s","commit":"%s"}' "$name" "$name" "$sha" >> dist-inputs.json
done
printf '}}\n' >> dist-inputs.json
"$self" git -C yoke submodule update --init external/ollama/src external/podman/src
cd bashy
image() { "$self" dag image-run "RUN_SRC=$root" "RUN_CMD=$1"; }
image 'set -e; for m in bashy bashy/tools/release bashy/tools/licensegate bashy/tools/releaseeligibility bashy/yoke bash bash/cmd outpost yoke yoke/external/otel; do (cd /work/$m && GOWORK=off go mod download); done'
image 'cd /work/bashy && /bashy scripts/go-tool.sh release closure preload'
export BASHY_BUILD_OFFLINE=1 BASHY_BUILD_CACHE_REQUIRED=1
image 'cd /work/bashy && /bashy scripts/go-tool.sh release closure verify && mkdir -p bin && CGO_ENABLED=0 go build -buildvcs=false -o bin/bashy-build-preflight ./tools/bashy-build/preflight'
verify='set -e; for m in bashy bashy/tools/release bashy/tools/licensegate bashy/tools/releaseeligibility bashy/yoke bash bash/cmd outpost yoke yoke/external/otel; do (cd /work/$m && GOWORK=off go mod verify); done'
image "$verify"
"$self" dag dist "DIST_SOURCE_ROOT=$root"
image "$verify"
image 'cd /work/bashy && test -s /work/dist/release-assets.json && /bashy scripts/go-tool.sh release closure receipt && LOCAL_DIST_MANIFEST=/work/dist/release-assets.json LOCAL_RELEASE_GATE_OUT=/work/receipt /bashy dag receipt'
echo "Review $root/dist and $root/receipt/evidence.json"
GATE
```

### release-publish
Publish the reviewed local assets and receipt as a development candidate. See docs/release-runbook.md for inputs.
Effects: cred, exec, net, read, write

```bsh
echo 'release-publish: verify receipt and assets, push note and dev tag, create draft, dispatch release.yml' >&2
set -euo pipefail
: "${TAG:?set TAG to the candidate vX.Y.Z[-rc.N]-dev}"
[[ $TAG =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?-dev$ ]] || { echo "invalid candidate TAG" >&2; exit 2; }
: "${COMMIT:?set COMMIT to the reviewed full SHA}" "${DIST:?set DIST to the reviewed dist directory}" "${RECEIPT:?set RECEIPT to the reviewed evidence.json}"
[[ $COMMIT =~ ^[0-9a-f]{40}$ ]]
LC_ALL=C "$BASHY" scripts/verify-release-asset-set.sh "$DIST/assets"
"$BASHY" scripts/go-tool.sh release evidence verify "$RECEIPT" --commit "$COMMIT" --dist "$DIST/assets"
: "${NOTES:?set NOTES to the reviewed candidate notes including the signing status line}"
signing='^Signing: darwin[.]signed=(true|false) windows[.]signed=(true|false)$'
count=0
while IFS= read -r line || [[ -n $line ]]; do
  [[ ${line%$'\r'} =~ $signing ]] && count=$((count+1))
done < "$NOTES"
[[ $count == 1 ]] || { echo 'release notes need exactly one signing manifest line' >&2; exit 1; }
if [[ -z ${GH_REPO:-} ]]; then
  origin=$("$BASHY" git remote get-url origin)
  case "$origin" in
    https://github.com/*|ssh://git@github.com/*) slug=${origin#*github.com/};;
    git@github.com:*) slug=${origin#*:};;
    *) echo 'set GH_REPO to the release repository' >&2; exit 2;;
  esac
  export GH_REPO=${slug%.git}
fi
notes=refs/notes/bashy-local-gates
evidence=$("$BASHY" scripts/go-tool.sh release evidence-note "$COMMIT" "$RECEIPT")
"$BASHY" scripts/go-tool.sh release push-atomic "$evidence:$notes" "$COMMIT:refs/tags/$TAG"
"$BASHY" gh release create "$TAG" --verify-tag --draft --prerelease --target "$COMMIT" --title "$TAG" --notes-file "$NOTES" "$DIST"/assets/*
"$BASHY" gh workflow run release.yml --ref "$TAG" -f "evidence_commit=$evidence"
```

### release-qa
Smoke the published candidate on BASHY_QA_LINUX, BASHY_QA_MACOS and BASHY_QA_WINDOWS. See docs/release-runbook.md for inputs.
Effects: cred, exec, net, read, write

```bsh
echo 'release-qa: public installers, version, runtime, src fetch, dag qa, in-place upgrade, Linux bridge, record QA refs' >&2
set -euo pipefail
: "${TAG:?set TAG to the candidate vX.Y.Z[-rc.N]-dev}"
[[ $TAG =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?-dev$ ]] || { echo "invalid candidate TAG" >&2; exit 2; }
base=${TAG%-dev}
: "${BASHY_QA_LINUX:?set BASHY_QA_LINUX to the Linux SSH target}" "${BASHY_QA_MACOS:?set BASHY_QA_MACOS to the macOS SSH target}" "${BASHY_QA_WINDOWS:?set BASHY_QA_WINDOWS to the Windows SSH target}"
"$BASHY" git fetch --no-tags origin "refs/tags/$TAG:refs/tags/$TAG"
commit=$("$BASHY" git rev-parse --verify "refs/tags/$TAG^{commit}")
[[ $commit =~ ^[0-9a-f]{40}$ ]]
from=${BASHY_RELEASE_FROM:-$("$BASHY" gh release view --json tagName --jq .tagName)}
[[ $from =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?(-dev)?$ && $from != "$TAG" ]] || { echo 'invalid upgrade FROM release' >&2; exit 2; }
. scripts/release-ssh.sh
qa_lane() {
  release_ssh "$2" "$1" "bashy --bashsharp -s -- $2 $TAG $commit $from" <<'QA_LANE'
set -euo pipefail
self=$(type -P bashy)
os=$1 tag=$2 commit=$3 from=$4
host_os=$("$self" uname -s)
case "$host_os" in Windows_NT|windows_nt|Windows) host_os=windows;; esac
[[ ${host_os,,} == "$os" ]]
scratch=$(mktemp -d)
conf=/etc/containers/containers.conf
plant=
start_dir=$PWD
cleanup() {
  cd "$start_dir"
  if [[ -n ${plant:-} ]]; then
    if [[ $conf -ef $plant ]]; then "$self" rm -f "$conf"; fi
    "$self" rm -f "$plant"
  fi
  # A scratch Go module cache holds read-only files.
  chmod -R u+w "$scratch" 2>/dev/null || :
  rm -rf "$scratch"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
# Download the installer with the bootstrap bashy's own home: its curl is an
# adapter built from the source tree there, which a fresh scratch home lacks.
if [[ $os == windows ]]; then
  "$self" curl -fsSL https://dhnt.io/install.ps1 -o "$scratch/install.ps1"
else
  "$self" curl -fsSL https://dhnt.io/install.sh -o "$scratch/install.sh"
fi
export HOME="$scratch" BASHY_HOME="$scratch/.bashy"
if [[ $os == windows ]]; then
  powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "$scratch/install.ps1" -Version "$tag" -Dir "$scratch/bin" -NoService
  bin=$scratch/bin/bashy.exe
else
  "$self" "$scratch/install.sh" --no-service --version "$tag" --dir "$scratch/bin"
  bin=$scratch/bin/bashy
fi
version=$("$bin" --version)
[[ "${version} " == *"bashy-$tag "* || "${version} " == *"bashy-${tag%-dev} "* ]]
[[ $("$bin" -c 'echo $((6*7))') == 42 ]]
"$bin" src fetch bashy
if ! checkout=$("$bin" src path bashy 2>/dev/null) || [[ ! -d $checkout ]]; then
  checkout=$BASHY_HOME/src/github.com/qiangli/bashy
  if [[ ! -d $checkout ]]; then checkout=$BASHY_HOME/src/bashy; fi
  [[ -d $checkout ]] || { echo "no checkout at $BASHY_HOME/src/github.com/qiangli/bashy or $BASHY_HOME/src/bashy" >&2; exit 1; }
fi
cd "$checkout"
[[ $("$bin" git rev-parse HEAD) == "$commit" ]]
"$bin" dag qa "BASHY_TEST_VERSION=$tag"
installer=$scratch/install.sh
if [[ $os == windows ]]; then installer=$scratch/install.ps1; fi
QA_OS=$os QA_COMMIT=$commit "$bin" script/bashy-release-qa-lane.sh --upgrade "$from:$tag" --installer "$installer"
if [[ $os == linux ]]; then
  image=$(BASHY_SCRATCH_BIN="$bin" "$bin" self image --version "$tag")
  "$bin" oci run --rm --pull=never --network=none "$image" -c true
  if [[ ! -e $conf && ! -L $conf ]]; then
    "$self" mkdir -p /etc/containers
    plant=$("$self" mktemp "$conf.XXXXXX")
    printf '[network]\nfirewall_driver = "iptables"\n' | "$self" tee "$plant" >/dev/null
    "$self" chmod 644 "$plant"
    "$self" ln "$plant" "$conf"
  fi
  # The image entrypoint is bashy. Its awk reads the kernel IPv4 route table.
  "$bin" oci run --rm --pull=never --network=bridge "$image" awk '$2 == "00000000" && $8 == "00000000" {found=1} END {exit !found}' /proc/net/route
fi
QA_LANE
}
qa_lane "$BASHY_QA_LINUX" linux &
linux=$!
qa_lane "$BASHY_QA_MACOS" darwin &
mac=$!
status=0
qa_lane "$BASHY_QA_WINDOWS" windows || status=1
wait "$linux" || status=1
wait "$mac" || status=1
(( status == 0 )) || exit 1
for os in linux darwin windows; do
  "$BASHY" git update-ref "refs/qa/$base/$os" "$commit"
done
```

### release-promote
Promote the candidate after its tier verdict and native QA pass. See docs/release-runbook.md for inputs.
Effects: cred, exec, net, read, write

```bsh
echo 'release-promote: validate pinned tier verdict and QA refs, push QA refs and bare tag, promote.yml' >&2
set -euo pipefail
: "${TAG:?set TAG to the candidate vX.Y.Z[-rc.N]-dev}"
[[ $TAG =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?-dev$ ]] || { echo "invalid candidate TAG" >&2; exit 2; }
base=${TAG%-dev}
: "${TIER_VERDICT:?set TIER_VERDICT to a commit-pinned HTTPS verdict URL}"
[[ $TIER_VERDICT =~ ^https://[^?#[:space:]]+/[0-9a-f]{40}/[^?#[:space:]]+$ ]] || { echo 'TIER_VERDICT requires a full commit in the URL path' >&2; exit 2; }
"$BASHY" git fetch --no-tags origin "refs/tags/$TAG:refs/tags/$TAG"
commit=$("$BASHY" git rev-parse --verify "refs/tags/$TAG^{commit}")
[[ $commit =~ ^[0-9a-f]{40}$ ]]
verdict=$(mktemp)
trap 'rm -f "$verdict"' EXIT
"$BASHY" curl -fsSL "$TIER_VERDICT" -o "$verdict"
"$BASHY" scripts/go-tool.sh releaseeligibility --tier-verdict "$verdict" --commit "$commit"
refs=()
for os in linux darwin windows; do
  ref=refs/qa/$base/$os
  [[ $("$BASHY" git rev-parse --verify "$ref") == "$commit" ]] || { echo "run release-qa: missing or stale $ref" >&2; exit 1; }
  refs+=("$commit:$ref")
done
if [[ -z ${GH_REPO:-} ]]; then
  origin=$("$BASHY" git remote get-url origin)
  case "$origin" in
    https://github.com/*|ssh://git@github.com/*) slug=${origin#*github.com/};;
    git@github.com:*) slug=${origin#*:};;
    *) echo 'set GH_REPO to the release repository' >&2; exit 2;;
  esac
  export GH_REPO=${slug%.git}
fi
# A stable tag push itself triggers promote.yml and consumes the repo variable.
if [[ $base != *-rc.* ]]; then
  [[ $("$BASHY" gh variable get TIER_VERDICT) == "$TIER_VERDICT" ]] || { echo 'set repository variable TIER_VERDICT to the reviewed URL' >&2; exit 1; }
fi
"$BASHY" scripts/go-tool.sh release push-atomic "${refs[@]}" "$commit:refs/tags/$base"
if [[ $base == *-rc.* ]]; then
  "$BASHY" gh workflow run promote.yml --ref "$base" -f "version=$base" -f 'required_os=linux darwin windows' -f "tier_verdict=$TIER_VERDICT"
fi
```

### qa
Per-OS release smoke (the release gate): download the released
`$BASHY_TEST_VERSION` asset for the host OS/arch, verify its sha256 against the
published `checksums.txt`, extract it, and smoke the binary — hard-failing on any
mismatch or missing piece. Pure bashy userland: the runner's own curl/sha256sum/tar
plus awk for the checksums lookup (no sort -V, grep -o, or host /tmp — the work
happens in a cwd-local, gitignored `bin/qa-*` dir). The released `bashy` is a bash
drop-in: it reports its version via the GNU `--version` flag (which also carries
the bashy tag, e.g. `5.3.0(1)-bashy-0.18.0`) and runs scripts via `-c`; there is no
standalone `version`/`shell` subcommand, so the smokes exercise those real front
doors instead. Set `BASHY_TEST_VERSION` (e.g. `v0.18.0`).
Effects: exec, net, read, write

```bsh
set -e
[ -n "$BASHY_TEST_VERSION" ] || { echo "qa: set BASHY_TEST_VERSION (e.g. v0.18.0)" >&2; exit 2; }
base=${BASHY_TEST_VERSION#v}; base=${base%-dev}
os=$("$BASHY" uname -s | tr A-Z a-z)
arch=$("$BASHY" uname -m); case "$arch" in x86_64) arch=amd64;; aarch64|arm64) arch=arm64;; esac
ext=tar.gz
case "$os" in windows|windows_nt) os=windows; ext=zip;; esac
asset="bashy-${os}-${arch}.${ext}"
base_url="https://github.com/qiangli/bashy/releases/download/$BASHY_TEST_VERSION"
go_tool="$PWD/scripts/go-tool.sh"
tmp="$PWD/bin/qa-$$"; trap 'rm -rf "$tmp"' EXIT; mkdir -p "$tmp"; cd "$tmp"
"$BASHY" curl -fsSL -o "$asset" "$base_url/$asset"
"$BASHY" curl -fsSL -o checksums.txt "$base_url/checksums.txt"
exp=$(awk -v a="$asset" '$2==a{print $1}' checksums.txt)
[ -n "$exp" ] || { echo "qa: $asset missing from checksums.txt" >&2; exit 1; }
act=$("$BASHY" sha256sum "$asset" | awk '{print $1}')
[ "$exp" = "$act" ] || { echo "qa: sha256 mismatch (expected $exp got $act)" >&2; exit 1; }
bin="$PWD/bashy"
if [ "$ext" = zip ]; then
  bin="$PWD/bashy.exe"
  "$BASHY" "$go_tool" release windows-qa-binary "$asset" > "$bin"
  chmod +x "$bin"
else
  "$BASHY" tar -xzf "$asset"
fi
[ -f "$bin" ] || { echo "qa: extracted binary not found" >&2; exit 1; }
ver=$("$bin" --version 2>&1)
case "$ver" in *"$base"*) ;; *) echo "qa: version '$ver' missing '$base'" >&2; exit 1;; esac
[ "$("$bin" -c 'echo runtime-ok' 2>&1)" = "runtime-ok" ] || { echo "qa: runtime smoke failed" >&2; exit 1; }
curlout=$("$bin" curl --version 2>&1) || { echo "qa: curl --version failed" >&2; exit 1; }
case "$curlout" in *curl*) ;; *) echo "qa: no curl line from curl --version" >&2; exit 1;; esac
echo "Results: PASS qa $BASHY_TEST_VERSION $asset (version=$base, runtime-ok, curl ok)"
```

### build-bashy-oci
Build the reusable Ubuntu/glibc Bashy base image. Override BASHY_OCI, BASHY_OCI_IMAGE,
or BASHY_OCI_PLATFORM as needed.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
tools/bashy-oci/build-smoke.sh build
```

### smoke-bashy-oci
Smoke the already-built Bashy base with no network, a read-only root, dropped
capabilities, and temporary work directories.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
tools/bashy-oci/build-smoke.sh smoke
```

### test-bashy-oci-policy
Offline structural checks for the OCI base contract.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
tools/bashy-oci/test-policy.sh
```

### check-seed-bands
Apply the seed freshness rule to VERSION (for release builds).
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/check-seed-bands.sh "${VERSION:-dev}"
```

### govulncheck
Release gate. Pinned govulncheck (v1.9.0, built with the go.mod toolchain) in source
mode over bashy, ../outpost and ../yoke; a reachable finding fails, package/module-level
findings are reported.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/govulncheck-release.sh
```

### license-gate
Shipped Go dependency license gate (bashy, yoke, sh, outpost + vendored/third_party)
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/verify-license-gate.sh
```

### test-awd-installed-stress
Stress repeat (25x by default, AWD_STRESS_RUNS) of the installed-binary awd
concurrency e2e against a throwaway install dir — the repetition gate for the
intermittent awd temp-dir race. The old recipe's recursive make install
becomes a dag install into the same temp dir. Not part of test.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
set -eu
install_dir=$(mktemp -d)
trap 'rm -rf "$install_dir"' EXIT HUP INT TERM
DHNT_BIN_DIR="$install_dir" "$BASHY" dag install
race=''; case "$(go env GOOS)/$(go env GOARCH)" in
  linux/amd64|linux/arm64|linux/ppc64le|darwin/amd64|darwin/arm64|freebsd/amd64|windows/amd64) race='-race' ;;
esac
BASHY_E2E_BIN="$install_dir/bashy" go test $race -tags e2e \
  -run '^TestAwdE2EConcurrentFrontDoorIsolation$' -count=${AWD_STRESS_RUNS:-25} ./internal/agentos
```

### test-yash
yash POSIX (-p) conformance scoreboard — the yash analogue of test-bash. Runs every
shell-agnostic *-p.tst against bashy AND real bash in one container, per testcase, and
lists the BASHY-SPECIFIC failures (bash passes, bashy fails) — the genuine bugs to fix.
Job-control/signal suites excluded (goroutine ceiling). Output dir via YASH_OUT (default
lane-specific /tmp/yash-scoreboard-*).
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/yash-scoreboard.sh ${YASH_OUT:-}
```

### test-yash-list
print the current bashy-specific yash failure list (suite line desc).
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Requires: test-yash
Effects: exec, net, write

```bash
lane=$(. scripts/test-lane-id.sh; bashy_test_lane "$PWD")
cat "${YASH_OUT:-${TMPDIR:-/tmp}/yash-scoreboard-$lane}/failures.txt"
```

### smoke-chat
drive `bashy chat` interactive under a real pty against an installed agent — asserts the
governed-launcher contract (native launch · registry · steer · capture tee · teardown).
INFO, never a gate: SKIPs cleanly without an agent or a pty (headless CI). Pass an agent
as the first arg: bashy dag smoke-chat AGENT=codex-gpt-5.5.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/chat-smoke.sh ${AGENT:-}
```

### smoke-llm-local
bashy local-model e2e (Sprint 379 Y2) — pull a tiny model, `llm up`, chat through the
OpenAI + Anthropic paths, assert non-empty answers. INFO, never a gate: pulls ~1 GB and
runs inference, so it runs on a real host (macOS / Windows / Linux), never headless CI.
Override with E2E_MODEL=<name>, skip the pull with E2E_NO_PULL=1.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/e2e-llm-local.sh
```

### smoke-python-imports
Explicit installed-product smoke for Sprint 183's unchanged nanochat and mini-SWE-agent
checkouts (NANOCHAT_ROOT and MINISWEAGENT_ROOT name them). Not part of build/test.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/s183-python-import-smoke.sh
```

### smoke-dag-python
Installed-product smoke for the examples/dag Python front doors (Sprint 185): `bashy awd
ROOT -- bashy dag -f examples/dag/<repo>/dag.md` against pinned cache clones unless
MINISWEAGENT_ROOT / NANOCHAT_ROOT name existing checkouts, fenced-Python smoke targets
included. Not part of build/test.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/dag-python-examples-smoke.sh
```

### smoke-dag-typescript
Installed-product smoke for the examples/dag TypeScript front doors (Sprint 186): `bashy
awd ROOT -- bashy dag -f examples/dag/<repo>/dag.md` against pinned cache clones unless
OPENCODE_ROOT / OPENCLAW_ROOT / HERMESAGENT_ROOT name existing checkouts,
fenced-TypeScript (and, for Hermes, Python + TypeScript) smoke targets included. Not
part of build/test.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/dag-typescript-examples-smoke.sh
```

### smoke-dag-rust
Installed-product smoke for the examples/dag Rust front doors (Sprint 194): `bashy awd
ROOT -- bashy dag -f examples/dag/<repo>/dag.md` against pinned cache clones unless
CODEX_ROOT / UV_ROOT / BUN_ROOT / MISE_ROOT name existing checkouts, fenced-Rust smoke
AND launcher targets included (uv and Codex build their CLIs; Mise's cache clone runs
its own build/unit-test front doors, while an explicit MISE_ROOT gets only a zero-env
read-only smoke; RUST_TOOLCHAIN_BIN fronts a toolchain when the PATH cargo is below a
workspace's MSRV). Not part of build/test.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/dag-rust-examples-smoke.sh
```

### smoke-dag-c
Installed-product smoke for the examples/dag C and C++ front doors (Sprint 190): `bashy
awd ROOT -- bashy dag -f examples/dag/<repo>/dag.md` against unchanged FFmpeg / curl /
git (C) and tesseract / llama.cpp / CMake (C++) checkouts — pinned and cloned by the
gate into <user cache>/bashy/examples unless FFMPEG_ROOT / CURL_ROOT / GIT_ROOT /
TESSERACT_ROOT / LLAMACPP_ROOT / CMAKE_ROOT name existing ones — fenced smoke AND
launcher targets included (every graph builds its binary; CMAKE_BIN fronts a cmake, else
the PATH one, else `bashy cmake`'s provisioned tree). Not part of `test`.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/dag-c-examples-smoke.sh
```

### smoke-dag-go
Installed-product smoke for gh, Hugo, and Caddy Go front doors (Sprint 192). Pinned
checkouts are cloned into <user cache>/bashy/examples unless GH_ROOT / HUGO_ROOT /
CADDY_ROOT name existing ones. Each graph runs a focused test, imports the checkout
from a go fence, builds, launches, and leaves git status unchanged. gh's smoke additionally proves
the Sprint 216 (Story 541) contract path: the island call under @require/@ensure/@guard
in an agentic function — exit 3/126/6, then 0 on resume — and its four receipts in the
skills/craft ledger. Not part of `test`.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/dag-go-examples-smoke.sh
```

### smoke-dag-powershell
Installed-product smoke for the examples/dag PowerShell front door (Sprint 358): `bashy
awd DIR -- bashy dag -f examples/dag/powershell/dag.md` exercising Bash#-owned control
flow (loops, conditionals, pipe command form, error binding) calling the fenced
PowerShell guest language via pinned PowerShell 7.6.6. Not part of build/test.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/dag-powershell-examples-smoke.sh
```

### smoke-dag-csharp
Installed-product smoke for the examples/dag C# front door (Sprint 358): `bashy awd DIR
-- bashy dag -f examples/dag/csharp/dag.md` exercising Bash#-owned control flow (loops,
conditionals, string joins, exception error binding) calling the fenced C# guest
language compiled via Add-Type on the pinned PowerShell 7.6.6 runtime. Not part of
build/test.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/dag-csharp-examples-smoke.sh
```

### smoke-dag-text
Installed-product smoke for the Sprint 234 text fences (B30): the Caddy graph's `image`
target (a ```bashpp body holding a ~~~dockerfile fence, built with the checkout's Linux
build as a named build context and run from the image) and
examples/quickstart/pipeline.bsh (a script carrying its own CI/CD as a ~~~dag island,
targets as methods, Effects: enforced by @guard). Needs a running container engine;
FAILS by name without one. The Caddy checkout is cloned into <user cache>/bashy/examples
unless CADDY_ROOT names one. Not part of `test`.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/dag-text-examples-smoke.sh
```

### smoke-dag-manifests
Installed-product smoke for the Sprint 238 manifest fences:
examples/manifests/<tool>/build.bsh (cargo, pyproject, gomod, cmake, makefile, package)
each run through `bashy awd` in a scratch copy of its directory, the expected line
asserted and the copy byte-identical afterwards. Toolchains are what bashy provisions;
none is needed on the host. Not part of `test`.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/manifest-examples-smoke.sh
```

### smoke-runners
Installed-product smoke for the rod (Sprint 238): a language or toolchain bashy has
never heard of added with a runner and nothing else — examples/runners/{awk,zig,env}.bsh
(registered runner, inline func builder, inline shell runner) plus the refusal of an
unregistered program. Not part of `test`.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/runner-examples-smoke.sh
```

### smoke-quickstart
Three-mode process-level example check (Sprint 216, Story 540). (a) bashy + .bsh
interpreted, no toolchain; (b) transpile --standalone: Bash# → Go binary, no bashy at
runtime; (c) pre-prepared Python island via check --prepare. This is a fast host check,
NOT the authoritative proof — the FROM-scratch images are proved by
smoke-quickstart-container / the Linux CI job. Not part of `test`.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/quickstart-smoke.sh
```

### smoke-quickstart-container
AUTHORITATIVE three-mode FROM-scratch gate (Sprint 216, Story 540). Builds and RUNS
three real `FROM scratch` images from examples/quickstart/Containerfile (each with
--network=none) and reports each image's compressed/uncompressed size + the standalone
binary's `go version -m` SBOM line. SKIPs (exit 0) when no podman/docker engine is
usable; with an engine present, any build/run failure fails. The required Linux CI job
(.github/workflows/quickstart-scratch.yml) is the release gate. Not part of `test`.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/quickstart-container-smoke.sh
```

### smoke-airgap-container
The airgap gate (Sprint 227): build the offline bashy image (build-image) and prove
every row of docs/airgap-image.md under --network=none --read-only --cap-drop=ALL,
through bashy podman. SKIPs (exit 0) without a usable engine; the doc's table must match
what was measured (AIRGAP_WRITE_DOC=1 regenerates it). The gate that fails without
an engine is contained-gate, on the gate host for every merge to main; the Linux CI
job (.github/workflows/airgap-image.yml, amd64 + arm64) is manual.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
scripts/airgap-container-smoke.sh
```

### test-self-container
Run build/unit tests in an agent-owned Ubuntu OCI lane.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
BASHY_TEST_OCI="${BASHY_TEST_OCI:-bashy podman}" scripts/test-self-container.sh
```

### test-groups-check
Drift guard for the test-group table in scripts/test-groups.sh: fails if a
*_test.go package belongs to no group or a group pattern matches nothing.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
GOWORK=off scripts/test-groups.sh --check
```

### test-group
Run named test groups as parallel local lanes, e.g. bashy dag test-group G="core agentos".
e2e always runs fresh (-count=1); the other groups reuse Go's content-keyed test cache.
Ported from the Makefile in Sprint 660 R3; the body is the old recipe's commands.
Effects: exec, net, write

```bash
test -n "${G:-}" || { echo 'test-group: set G="core agentos frontend tooling examples e2e"' >&2; exit 2; }
GOWORK=off scripts/test-groups.sh run $G
```

### test-agentos-shards
Run ./internal/agentos as parallel test-name shards built from a single test
binary, with per-shard isolated temp/HOME and exact test-list coverage check.
Use BASHY_TEST_SHARD_JOBS to override the CPU/memory concurrency cap and
BASHY_TEST_SHARD_COUNT=1 for an uncached run.
Effects: exec, net, write

```bash
GOWORK=off scripts/test-groups.sh shards agentos ./internal/agentos
```
