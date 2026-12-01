#!/bin/sh
# script/bashy-release-qa-upgrade.sh — release QA upgrade case (N-1 -> N).
#
# A release must work for a person who already has the previous one. This
# case does what that person does, in a clean container that has only curl:
#
#   1. install release N-1 with the documented one-liner;
#   2. run an adapter (default: podman) so the N-1 source checkout exists;
#   3. upgrade to release N with the same one-liner;
#   4. run the adapter again: it must succeed, and the source checkout
#      (~/.bashy/src/bashy) must be at the commit of the installed binary.
#
# Pick an adapter that moved or changed between the two releases; one that
# did not move can pass on the previous release's source. Found by rc.42:
# 47 adapters moved from custom/ to optional/, the checkout stayed at rc.41,
# and `bashy podman` failed with "go.mod file not found".
#
# Usage:
#   script/bashy-release-qa-upgrade.sh --from TAG --to TAG [options]
#   script/bashy-release-qa-upgrade.sh --from TAG --candidate BIN --candidate-commit SHA [options]
#
#   --from TAG              release N-1, installed first (e.g. v1.0.0-rc.41).
#   --to TAG                release N, installed over it with the one-liner.
#   --candidate BIN         a linux bashy binary not yet published: it replaces
#                           the installed one in step 3 instead of --to.
#   --candidate-commit SHA  the pushed commit the candidate's source is at
#                           (exported as BASHY_SRC_COMMIT, the documented
#                           override for a build without a release stamp).
#   --adapter NAME          adapter verb to run (default: podman).
#   --adapter-args ARGS     its arguments (default: --version).
#   --engine CMD            container engine (default: podman).
#   --image REF             base image (default: docker.io/library/ubuntu:24.04).
#   --installer URL         one-liner source (default: https://dhnt.io/install.sh).
#   --cpus N / --memory M   container limits (default: 4 / 4g).
#   --keep                  leave the container for inspection.
#
# Run it on a test host with a container engine, never on a dev box. Nothing
# site-local is hardcoded: the caller supplies tags, engine and image.
set -u

lane=qa-upgrade
fail() { echo "$lane: FAIL $*" >&2; exit 1; }
note() { echo "$lane: $*"; }

FROM= TO= CANDIDATE= CANDIDATE_COMMIT=
ADAPTER=podman ADAPTER_ARGS=--version
ENGINE=${QA_ENGINE:-podman}
IMAGE=docker.io/library/ubuntu:24.04
INSTALLER=https://dhnt.io/install.sh
CPUS=4 MEMORY=4g KEEP=0

while [ $# -gt 0 ]; do
    case "$1" in
    --from) FROM=${2:?--from needs a release tag}; shift 2 ;;
    --to) TO=${2:?--to needs a release tag}; shift 2 ;;
    --candidate) CANDIDATE=${2:?--candidate needs a binary path}; shift 2 ;;
    --candidate-commit) CANDIDATE_COMMIT=${2:?--candidate-commit needs a commit}; shift 2 ;;
    --adapter) ADAPTER=${2:?--adapter needs a verb}; shift 2 ;;
    --adapter-args) ADAPTER_ARGS=${2?--adapter-args needs a value}; shift 2 ;;
    --engine) ENGINE=${2:?--engine needs a command}; shift 2 ;;
    --image) IMAGE=${2:?--image needs a reference}; shift 2 ;;
    --installer) INSTALLER=${2:?--installer needs a URL}; shift 2 ;;
    --cpus) CPUS=${2:?--cpus needs a number}; shift 2 ;;
    --memory) MEMORY=${2:?--memory needs a size}; shift 2 ;;
    --keep) KEEP=1; shift ;;
    -h|--help) sed -n '2,/^set -u/p' "$0" | sed 's/^# //; s/^#$//'; exit 0 ;;
    *) fail "unknown argument: $1 (see --help)" ;;
    esac
done

[ -n "$FROM" ] || fail "--from TAG is required"
if [ -n "$CANDIDATE" ]; then
    [ -z "$TO" ] || fail "--to and --candidate are exclusive"
    [ -f "$CANDIDATE" ] || fail "candidate binary not found: $CANDIDATE"
    [ -n "$CANDIDATE_COMMIT" ] || fail "--candidate needs --candidate-commit SHA"
    target="candidate $CANDIDATE_COMMIT"
else
    [ -n "$TO" ] || fail "--to TAG or --candidate BIN is required"
    target=$TO
fi
command -v "$ENGINE" >/dev/null 2>&1 || fail "container engine not found: $ENGINE"

name=bashy-qa-upgrade-$$
cleanup() { [ "$KEEP" = 1 ] || "$ENGINE" rm -f "$name" >/dev/null 2>&1; }
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

"$ENGINE" run -d --name "$name" --cpus "$CPUS" --memory "$MEMORY" "$IMAGE" sleep 7200 >/dev/null ||
    fail "cannot start a $IMAGE container"
if [ -n "$CANDIDATE" ]; then
    "$ENGINE" cp "$CANDIDATE" "$name:/candidate-bashy" || fail "cannot copy the candidate into the container"
fi

# step NAME: runs the script on stdin inside the container.
step() {
    "$ENGINE" exec -i \
        -e QA_FROM="$FROM" -e QA_TO="$TO" -e QA_INSTALLER="$INSTALLER" \
        -e QA_ADAPTER="$ADAPTER" -e QA_ADAPTER_ARGS="$ADAPTER_ARGS" \
        -e QA_CANDIDATE_COMMIT="$CANDIDATE_COMMIT" \
        "$name" sh -s
}

note "$FROM -> $target, adapter '$ADAPTER $ADAPTER_ARGS', image $IMAGE"

step <<'EOF' || fail "install of $FROM (N-1) failed"
set -eu
export DEBIAN_FRONTEND=noninteractive
if ! command -v curl >/dev/null 2>&1; then
    apt-get update -qq >/dev/null
    apt-get install -y -qq curl ca-certificates >/dev/null
fi
curl -fsSL "$QA_INSTALLER" | sh -s -- --no-service --version "$QA_FROM"
PATH="$HOME/.local/bin:$PATH"
bashy --version | head -1
EOF

step <<'EOF' || fail "adapter '$ADAPTER' failed on $FROM (N-1): the case needs a working baseline"
set -eu
PATH="$HOME/.local/bin:$PATH"
# shellcheck disable=SC2086
bashy "$QA_ADAPTER" $QA_ADAPTER_ARGS
test -d "$HOME/.bashy/src/bashy/.git" || bashy src fetch bashy
EOF

step <<'EOF' || fail "upgrade to $target failed"
set -eu
PATH="$HOME/.local/bin:$PATH"
if [ -f /candidate-bashy ]; then
    installed=$(command -v bashy)
    cp /candidate-bashy "$installed.new"
    chmod 0755 "$installed.new"
    mv "$installed.new" "$installed"
else
    curl -fsSL "$QA_INSTALLER" | sh -s -- --no-service --version "$QA_TO"
fi
[ -z "$QA_CANDIDATE_COMMIT" ] || export BASHY_SRC_COMMIT="$QA_CANDIDATE_COMMIT"
bashy --version | head -1
EOF

step <<'EOF' || fail "after the upgrade to $target, 'bashy $ADAPTER $ADAPTER_ARGS' fails or the source checkout is not at the installed release"
set -u
PATH="$HOME/.local/bin:$PATH"
[ -z "$QA_CANDIDATE_COMMIT" ] || export BASHY_SRC_COMMIT="$QA_CANDIDATE_COMMIT"
# shellcheck disable=SC2086
bashy "$QA_ADAPTER" $QA_ADAPTER_ARGS || { echo "adapter exit status $?" >&2; exit 1; }
want=$QA_CANDIDATE_COMMIT
[ -n "$want" ] || want=$(bashy --version | head -1 | sed -n 's/.*(\([0-9a-f]\{40\}\)).*/\1/p')
got=$(cat "$HOME/.bashy/src/bashy/.git/refs/heads/pristine" 2>/dev/null || true)
[ -n "$want" ] || { echo "cannot read the installed release commit from bashy --version" >&2; exit 1; }
if [ "$got" != "$want" ]; then
    echo "source checkout at ${got:-unknown}, installed release at $want" >&2
    exit 1
fi
echo "source checkout at $got"
EOF

note "PASS $FROM -> $target ('$ADAPTER $ADAPTER_ARGS' runs, source checkout at the installed release)"
