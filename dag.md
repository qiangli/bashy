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
if [ -e .git ] && git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  BUILD_ID=$(git describe --tags --exact-match HEAD 2>/dev/null || git rev-parse --short=7 HEAD 2>/dev/null || true)
  if [ -n "$BUILD_ID" ]; then
    if ! git diff --quiet --ignore-submodules -- 2>/dev/null || ! git diff --cached --quiet --ignore-submodules -- 2>/dev/null; then
      BUILD_ID="${BUILD_ID}-dirty"
    fi
  fi
fi
SHELL_RUNTIME_COMMIT=$(sed -n -E 's|^[[:space:]]*(require[[:space:]]+)?github[.]com/qiangli/bash[[:space:]]+([^[:space:]]+).*|\2|p' go.mod)
SHELL_RUNTIME_COMMIT_TIME=
LDFLAGS="-s -w -X 'github.com/bashsharp/bashsharp/cli.bashVersion=5.3.0(1)-bashy-${VERSION}' -X 'github.com/bashsharp/bashsharp/cli.buildID=${BUILD_ID}' -X 'github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommit=${SHELL_RUNTIME_COMMIT}' -X 'github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommitTime=${SHELL_RUNTIME_COMMIT_TIME}'"
BASHY_LDFLAGS=${LDFLAGS#-s }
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
Requires: test-meet-spa-fresh-regression, test-meet-spa-fresh, test-build-fail-closed, test-isolated-lanes, test-release-qa-lane, test-build-tag-matrix, test-bash-container-mode, verify-bashy-scratch, test-startup-linux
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
or fails closed when no node/pnpm toolchain is available.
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
env GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -o "$artifacts/bashy" ./cmd/bashy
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
  git -C ../yoke submodule update --init external/ollama/src external/podman/src || true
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
`DIST_STAGE=build`, sign the staged Darwin files using
`scripts/sign-darwin-release.sh`, then `DIST_STAGE=package` inside the locked
image; the original wall clock continues across this handoff. The signer writes
`dist/metadata/signature-status/darwin-arm64.json`. Stage times and failure logs
are retained. A five-minute result is established only by an actual candidate
run and the separately measured upload handoff.
Effects: exec, net, read, write

```bash
"${BASHY:-bashy}" scripts/dist.sh
```

### dist-plan
Inspect the immutable-source/platform/budget inputs without building or publishing.
(Builds and caches the Go release tool in bin/.tools on first use.)
Effects: exec, read, write

```bash
"${BASHY:-bashy}" scripts/go-tool.sh release dist --plan --inputs "${DIST_SOURCE_ROOT:?}/dist-inputs.json"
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
fleet_ref="${FLEET_REF:-$(git rev-parse HEAD 2>/dev/null || echo HEAD)}"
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
POSIX release gate. The local strict `bin/sh{,.real}` build checks the same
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
`AIRGAP_WRITE_DOC=1` regenerates the table. The Linux CI job
(`airgap-image.yml`, amd64 + arm64) is the release gate.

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
Effects: cred, exec, net, read, write

```bash
set -e
bin_dir="${BIN_DIR:-bin}"
mkdir -p "$bin_dir"
BASHY_EXE="${BASHY:-bashy}"
go_cmd="${GO:-$BASHY_EXE go}"
goos="${GOOS:-$($go_cmd env GOOS)}"
goarch="${GOARCH:-$($go_cmd env GOARCH)}"
hostgoos="$($go_cmd env GOHOSTOS)"
hostgoarch="$($go_cmd env GOHOSTARCH)"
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
if [ "$goos" = "$hostgoos" ] && [ "$goarch" = "$hostgoarch" ] && [ "$(BASHY="$BASHY_EXE" "$BASHY_EXE" scripts/launcher-wanted.sh build-bash)" = 1 ]; then
  if [ -n "${GO:-}" ]; then
    BASHY_EXE="" scripts/go-product.sh build -trimpath -ldflags "$LDFLAGS" -o "$out.real" github.com/qiangli/bash/cmd/bash
  else
    BASHY_EXE="$BASHY_EXE" scripts/go-product.sh build -trimpath -ldflags "$LDFLAGS" -o "$out.real" github.com/qiangli/bash/cmd/bash
  fi
  cc -x c -std=c11 -O2 -Wall -Wextra -Werror -o "$out" native/siglaunch.c.in
else
  rm -f "$out.real"
  if [ -n "${GO:-}" ]; then
    BASHY_EXE="" scripts/go-product.sh build -trimpath -ldflags "$LDFLAGS" -o "$out$ext" github.com/qiangli/bash/cmd/bash
  else
    BASHY_EXE="$BASHY_EXE" scripts/go-product.sh build -trimpath -ldflags "$LDFLAGS" -o "$out$ext" github.com/qiangli/bash/cmd/bash
  fi
fi
echo "built $out (pure drop-in)"
```

### build-sh
Build ONLY `bin/sh` — the pure strict POSIX sh for the opt-in shell conformance gate.
Effects: cred, exec, net, read, write

```bash
set -e
bin_dir="${BIN_DIR:-bin}"
mkdir -p "$bin_dir"
BASHY_EXE="${BASHY:-bashy}"
go_cmd="${GO:-$BASHY_EXE go}"
goos="${GOOS:-$($go_cmd env GOOS)}"
goarch="${GOARCH:-$($go_cmd env GOARCH)}"
hostgoos="$($go_cmd env GOHOSTOS)"
hostgoarch="$($go_cmd env GOHOSTARCH)"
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
if [ "$goos" = "$hostgoos" ] && [ "$goarch" = "$hostgoarch" ] && [ "$(BASHY="$BASHY_EXE" "$BASHY_EXE" scripts/launcher-wanted.sh build-sh)" = 1 ]; then
  if [ -n "${GO:-}" ]; then
    BASHY_EXE="" scripts/go-product.sh build -trimpath -ldflags "$LDFLAGS" -o "$out.real" ./cmd/sh
  else
    BASHY_EXE="$BASHY_EXE" scripts/go-product.sh build -trimpath -ldflags "$LDFLAGS" -o "$out.real" ./cmd/sh
  fi
  cc -x c -std=c11 -O2 -Wall -Wextra -Werror -o "$out" native/siglaunch.c.in
else
  rm -f "$out.real"
  if [ -n "${GO:-}" ]; then
    BASHY_EXE="" scripts/go-product.sh build -trimpath -ldflags "$LDFLAGS" -o "$out$ext" ./cmd/sh
  else
    BASHY_EXE="$BASHY_EXE" scripts/go-product.sh build -trimpath -ldflags "$LDFLAGS" -o "$out$ext" ./cmd/sh
  fi
fi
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
BASHY_LDFLAGS=${LDFLAGS#-s }
tags="${BASHY_TAGS:-}"
out="$bin_dir/bashy$ext"
if [ -n "${GO:-}" ]; then
  BASHY_EXE="" "$BASHY_EXE" scripts/build-bashy-artifact.sh "$out" "$BASHY_LDFLAGS" "$tags"
else
  BASHY_EXE="$BASHY_EXE" "$BASHY_EXE" scripts/build-bashy-artifact.sh "$out" "$BASHY_LDFLAGS" "$tags"
fi
echo "built $out (AgentOS)"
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
git config core.hooksPath scripts/hooks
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

```bash
set -e
[ -n "$BASHY_TEST_VERSION" ] || { echo "qa: set BASHY_TEST_VERSION (e.g. v0.18.0)" >&2; exit 2; }
base=${BASHY_TEST_VERSION#v}; base=${base%-dev}
os=$("$BASHY" uname -s | tr A-Z a-z)
arch=$("$BASHY" uname -m); case "$arch" in x86_64) arch=amd64;; aarch64|arm64) arch=arm64;; esac
ext=tar.gz; [ "$os" = windows ] && ext=zip
asset="bashy-${os}-${arch}.${ext}"
base_url="https://github.com/qiangli/bashy/releases/download/$BASHY_TEST_VERSION"
tmp="$PWD/bin/qa-$$"; trap 'rm -rf "$tmp"' EXIT; mkdir -p "$tmp"; cd "$tmp"
"$BASHY" curl -fsSL -o "$asset" "$base_url/$asset"
"$BASHY" curl -fsSL -o checksums.txt "$base_url/checksums.txt"
exp=$(awk -v a="$asset" '$2==a{print $1}' checksums.txt)
[ -n "$exp" ] || { echo "qa: $asset missing from checksums.txt" >&2; exit 1; }
act=$("$BASHY" sha256sum "$asset" | awk '{print $1}')
[ "$exp" = "$act" ] || { echo "qa: sha256 mismatch (expected $exp got $act)" >&2; exit 1; }
[ "$ext" = zip ] && { echo "qa: zip extraction not yet supported in pure bashy" >&2; exit 1; }
"$BASHY" tar -xzf "$asset"
bin="$PWD/bashy"; [ -x "$bin" ] || { echo "qa: extracted binary not found" >&2; exit 1; }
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
what was measured (AIRGAP_WRITE_DOC=1 regenerates it). The Linux CI job
(.github/workflows/airgap-image.yml, amd64 + arm64) is the release gate.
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
