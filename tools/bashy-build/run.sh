#!/bin/sh
# The one entry point for builds and tests: run a command in the official
# build image named by tools/bashy-build/image.lock, through bashy oci.
#
#   tools/bashy-build/run.sh SRC_DIR -- COMMAND...
#
# SRC_DIR is mounted at /work (chowned to the image's unprivileged user).
# Go module and build caches live in a named volume on this runner and are
# reused by every run, so nothing is downloaded twice. The volume hides the
# image's cache directories, so each run creates them inside it first.
set -eu
here=$(CDPATH= cd -P "$(dirname "$0")" && pwd)
lock=${BASHY_BUILD_LOCK:-$here/image.lock}
fail() { echo "bashy-build run: $*" >&2; exit 1; }
get() { sed -n "s/^$1=//p" "$lock" | head -n 1; }

[ $# -ge 3 ] && [ "$2" = "--" ] || fail "usage: run.sh SRC_DIR -- COMMAND..."
src=$(CDPATH= cd -P "$1" && pwd) || fail "no source directory: $1"
shift 2

preflight_mode=${BASHY_BUILD_PREFLIGHT_MODE:-}
if [ -n "$preflight_mode" ]; then
  if [ "${BASHY_BUILD_PREFLIGHT:-}" = off ]; then
    echo "bashy-build run: WARNING: preflight disabled for $preflight_mode by BASHY_BUILD_PREFLIGHT=off" >&2
    preflight_mode=
  else
    preflight=${BASHY_BUILD_PREFLIGHT:-$here/../../bin/bashy-build-preflight}
    [ -x "$preflight" ] || fail "missing preflight executable: $preflight (see tools/bashy-build/README.md)"
    "$preflight" -mode "$preflight_mode" -repo "$here/../.." -lock "$lock" -source "$src" >&2
  fi
fi

image=$(get image)
digest=$(get image_digest)
[ -n "$image" ] || fail "image.lock names no image"
[ -n "$digest" ] || fail "image.lock names no image_digest"
oci=${BASHY_OCI:-bashy oci}
# Run by the lock's unique tag and verify its digest: a local image is not
# reliably found by name@digest, and a mismatch must never fall back to a pull.
ref=$image
have=$($oci image inspect --format '{{.Digest}}' "$image" 2>/dev/null) ||
  fail "the locked image $image is not on this runner; build it with build.sh"
[ "$have" = "$digest" ] || fail "$image is $have, but the lock says $digest"
volume=${BASHY_BUILD_CACHE_VOLUME:-bashy-build-cache}
if ! $oci volume exists "$volume" 2>/dev/null; then
  [ -z "$preflight_mode" ] && [ "${BASHY_BUILD_CACHE_REQUIRED:-0}" != 1 ] ||
    fail "preloaded cache volume disappeared: $volume"
  $oci volume create "$volume" >/dev/null
fi

# --init: PID 1 is a real init that reaps orphans. Without it PID 1 is
# bashy, killed grandchildren linger as zombies and look alive, and every
# process-group kill test fails in the image (yoke agentpty, chat, cligw,
# dag signal; passes with --init).
#
# BASHY_BUILD_CPUS=N caps one run at N CPUs and N parallel go packages, so
# several runs can share a runner without starving each other.
#
# podman-init starts its child with SIGTSTP, SIGTTIN and SIGTTOU blocked, and
# a blocked mask is inherited across exec: bashy, like bash, keeps it and
# every test process got it (a background terminal read then fails with EIO
# instead of stopping; bashy internal/cli job-control tests failed). dash
# starts the commands it forks with an empty mask (measured), so it forks
# bashy rather than exec-ing it (the entrypoint is /bin/sh: dash in images
# built before Sprint 227, bashy itself in the bashy-based image): an exec keeps the blocked mask. Its exit
# status is bashy's. Both go away when bashy reaps as PID 1 (Sprint 653 R9).
user_cmd="$*"
set -- --rm --init --pull=never \
  -v "$volume:/var/cache/bashy-build:U" \
  -v "$src:/work:U" \
  -w /work \
  -e BASHY_BUILD_RUN=1
if [ -n "$preflight_mode" ]; then
  set -- "$@" -e "BASHY_BUILD_PREFLIGHT_MODE=$preflight_mode"
fi
if [ "${BASHY_BUILD_OFFLINE:-0}" = "1" ] || [ "${BASHY_OFFLINE:-0}" = "1" ]; then
  # Sealed: no network, and Go must find every module in the preloaded cache
  # (GOPROXY=off names a missing one instead of trying the network).
  set -- "$@" --network=none -e BASHY_OFFLINE=1 -e GOTOOLCHAIN=local -e GOPROXY=off
fi
if [ -n "${BASHY_ARTIFACTS_MOUNT:-}" ]; then
  artifacts_abs=$(CDPATH= cd -P "$BASHY_ARTIFACTS_MOUNT" && pwd) || fail "no artifacts directory: $BASHY_ARTIFACTS_MOUNT"
  set -- "$@" -v "$artifacts_abs:/var/lib/bashy/artifacts:ro" -e BASHY_ARTIFACTS_DIR=/var/lib/bashy/artifacts
fi
if [ -n "${BASHY_GO_TARBALL:-}" ] && [ -f "$BASHY_GO_TARBALL" ]; then
  tar_dir=$(CDPATH= cd -P "$(dirname "$BASHY_GO_TARBALL")" && pwd) || fail "no tarball directory: $BASHY_GO_TARBALL"
  tar_abs="$tar_dir/$(basename "$BASHY_GO_TARBALL")"
  set -- "$@" -v "$tar_abs:/var/cache/bashy-go-tarball.tgz:ro" -e BASHY_GO_TARBALL=/var/cache/bashy-go-tarball.tgz
fi
if [ -n "${BASHY_BUILD_OUT:-}" ]; then
  set -- "$@" -v "$BASHY_BUILD_OUT:/out:U"
fi
if [ -n "${BASHY_BUILD_CPUS:-}" ]; then
  set -- "$@" --cpus "$BASHY_BUILD_CPUS" -e "GOFLAGS=-p=$BASHY_BUILD_CPUS"
fi
set -- "$@" \
  --entrypoint /bin/sh \
  "$ref" -c '/bashy -c "$1"' dash \
  'mkdir -p "$GOMODCACHE" "$GOCACHE" "$GOTMPDIR" ${BASHY_ADAPTER_CACHE:+"$BASHY_ADAPTER_CACHE"} && '"$user_cmd"
exec $oci run "$@"
