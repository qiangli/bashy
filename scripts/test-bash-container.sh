#!/usr/bin/env bash
# Run the complete GNU Bash 5.3 fixture gate from a self-contained OCI image.
# No checkout or fixture mount is visible to the runtime container.
set -euo pipefail

# This is a harness request, not a shell invocation selector. In particular,
# an env-bash shebang may consume BASHY_BASHPP before this script starts.
# Require an explicit request so a lost channel cannot become an OFF green.
case "${BASH53_BASHPP:-}" in
  0|1) ;;
  *) echo 'test-bash-container: require BASH53_BASHPP=0 or 1 (use the Makefile targets)' >&2; exit 2 ;;
esac

REPO="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO"
# shellcheck source=scripts/test-lane-id.sh
. "$REPO/scripts/test-lane-id.sh"
LANE="$(bashy_test_lane "$REPO")" || { echo 'test-bash-container: unsafe BASHY_TEST_LANE' >&2; exit 2; }

GO_CMD=${GO:-}
if [ -z "$GO_CMD" ]; then
  if command -v go >/dev/null 2>&1; then GO_CMD=go
  elif command -v bashy >/dev/null 2>&1; then GO_CMD="$(command -v bashy) go"
  elif [ -x "$HOME/.local/bin/bashy" ]; then GO_CMD="$HOME/.local/bin/bashy go"
  else echo 'test-bash-container: need go or bashy go to build the baked testee' >&2; exit 2
  fi
fi
read -r -a go_cmd <<<"$GO_CMD"

ARCH="${BASH53_ARCH:-$("${go_cmd[@]}" env GOARCH)}"
IMAGE="${BASH53_IMAGE:-localhost/bash53-conformance-hermetic:$LANE-$ARCH}"
OCI="${BASH53_OCI:-bashy podman}"
CONTAINER="bashy-bash53-$LANE"
BASE_IMAGE="${BASH53_BASE_IMAGE:-docker.io/library/ubuntu@sha256:33ceb71981b602c1a7443a53469e4dba065f7503eab3078a2d7a57a2ab987517}"

# On macOS, use Bashy's private Podman Machine API socket directly. This keeps
# the hermetic lane independent of unrelated or malformed entries in the
# operator's ~/.ssh/known_hosts while retaining the private-machine boundary.
if [ -z "${CONTAINER_HOST:-}" ] && [ "$(uname -s)" = Darwin ]; then
  machine_socket="$({ $OCI machine inspect bashy 2>/dev/null | sed -n 's/^[[:space:]]*"Path": "\([^"]*api\.sock\)".*/\1/p' | head -1; } || true)"
  if [ -n "$machine_socket" ] && [ -S "$machine_socket" ]; then
    export CONTAINER_HOST="unix://$machine_socket"
  fi
fi

case "$ARCH" in
  amd64|arm64) ;;
  *)
    echo "test-bash-container: unsupported Linux container architecture: $ARCH" >&2
    exit 2
    ;;
esac

. "$REPO/scripts/conformance-podman-preflight.sh"
conformance_podman_preflight /usr/sbin /sbin

echo ">> building self-contained Bash 5.3 conformance image $IMAGE (linux/$ARCH)" >&2
$OCI info >/dev/null
OCI="$OCI" GO="$GO_CMD" SUITE=bash53 ARCH="$ARCH" IMAGE="$IMAGE" BASE_IMAGE="$BASE_IMAGE" SELFCHECK=inventory \
  scripts/build-conformance-image.sh

echo ">> running all 86 fixtures in the hermetic image" >&2
evidence="${BASH53_EVIDENCE:-bin/bash53-evidence-$BASH53_BASHPP.json}"
mkdir -p "$(dirname "$evidence")"
suite_json="$(mktemp)"
trap 'rm -f "$suite_json"' EXIT
image_id="$($OCI image inspect --format '{{.Id}}' "$IMAGE")"
commit="$(git rev-parse HEAD)"
sh_pin="$(sed -n -E 's|^[[:space:]]*(require[[:space:]]+)?github[.]com/qiangli/bash[[:space:]]+([^[:space:]]+).*|\2|p' go.mod)"
[ -n "$sh_pin" ] || { echo 'test-bash-container: missing sh pin' >&2; exit 2; }
host_os="$(uname -s)"
# --tty supplies a controlling terminal for read/test/vredir. A fresh tmpfs
# prevents fixed upstream names such as /tmp/bash from colliding with host or
# prior-run state. The baked fixture tree and binaries remain immutable.
set +e
$OCI run --rm --platform "linux/$ARCH" \
  --name "$CONTAINER" --label "io.dhnt.test.lane=$LANE" \
  --cpus "${BASHY_TEST_CPUS:-2}" --memory "${BASHY_TEST_MEMORY:-6g}" --pids-limit 4096 \
  --user 1000:1000 \
  --tty \
  --network none \
  --read-only \
  --tmpfs /tmp:rw,exec,mode=1777 \
  --tmpfs /var/tmp:rw,exec,mode=1777 \
  -e BASH53_ARCH="$ARCH" \
  -e BASH53_RUNNER="hermetic-$LANE-$ARCH" \
  -e BASH53_TIMEOUT="${BASH53_TIMEOUT:-60s}" \
  -e BASH53_JOBS_TIMEOUT="${BASH53_JOBS_TIMEOUT:-120s}" \
  -e BASH53_MEM_KB="${BASH53_MEM_KB:-4194304}" \
  -e BASH53_BASHPP="$BASH53_BASHPP" \
  "$IMAGE" \
  sigdfl "./bin/bash53suite-linux-$ARCH" \
    -tests-dir /bash53/tests \
    -bash "./bin/bash-linux-$ARCH/bash" \
    -bashpp-mode "$BASH53_BASHPP" \
    -tests "${TESTS:-}" -json >"$suite_json"
runner_status=$?
set -e
cat "$suite_json"
# --tty merges the runner's stderr log into stdout and turns LF into CRLF, so
# the capture holds log lines around the one JSON report line; keep only it.
report_json="$(mktemp)"
trap 'rm -f "$suite_json" "$report_json"' EXIT
tr -d '\r' <"$suite_json" | grep '^{' | tail -n 1 >"$report_json" || true
evidence_args=(-input "$report_json" -output "$evidence" -bashy-commit "$commit" \
  -sh-pin "$sh_pin" -image-id "$image_id" -mode "$BASH53_BASHPP" \
  -uid 1000 -host-os "$host_os")
if [ -n "${BASH53_BASELINE:-}" ]; then evidence_args+=(-baseline "$BASH53_BASELINE"); fi
if [ "${BASH53_GATE:-0}" = 1 ]; then evidence_args+=(-gate); fi
# The evidence writer reads this host's files: run it with HOST_GO, since GO
# may build in a container (tools/bashy-build/go.sh).
read -r -a host_go_cmd <<<"${HOST_GO:-$GO_CMD}"
"${host_go_cmd[@]}" run ./tools/bash53evidence "${evidence_args[@]}"
exit "$runner_status"
