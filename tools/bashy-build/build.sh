#!/bin/sh
# Build the official build image (tools/bashy-build/image.lock) as a rolling
# chain: the previous release builds the next one.
#
#   build.sh seed VERSION BINARY          # package a released binary as the start
#   build.sh roll NEW_VERSION SOURCES_DIR  # build NEW inside the locked image
#
# The rule: if the previous release cannot build the next, fix the bug in the
# new version's sources (never patch the old release), then roll the new
# version again inside itself to prove it self-hosts. SOURCES_DIR holds flat
# sibling trees (bashy, coreutils, sh, readline), optionally with commits.txt
# (name=commit lines) naming them. Run it on a gate runner, never on the dev
# box. It prints the lock values to commit; it never edits the lock itself.
set -eu
here=$(CDPATH= cd -P "$(dirname "$0")" && pwd)
lock=${BASHY_BUILD_LOCK:-$here/image.lock}
fail() { echo "bashy-build build: $*" >&2; exit 1; }
get() { sed -n "s/^$1=//p" "$lock" | head -n 1; }
oci=${BASHY_OCI:-bashy oci}
digest_of() { $oci image inspect --format '{{.Digest}}' "$1"; }
sha256_file() {
  "${BASHY:-bashy}" sha256sum "$1" | cut -d' ' -f1
}

mode=${1:-}
# Sealed build: no network in any container (BASHY_BUILD_OFFLINE=1; the older
# BASHY_OFFLINE=1 spelling still selects it). The host's own bashy is not
# sealed by this switch: it stages the pre-seeded inputs.
sealed=0
if [ "${BASHY_BUILD_OFFLINE:-0}" = 1 ] || [ "${BASHY_OFFLINE:-0}" = 1 ]; then
  sealed=1
  export BASHY_BUILD_OFFLINE=1
fi
case "$mode" in
  seed)
    [ $# -eq 3 ] || fail "usage: build.sh seed VERSION BINARY"
    version=$2
    binary=$3
    [ -x "$binary" ] || fail "no executable: $binary"
    ;;
  roll)
    [ $# -eq 3 ] || fail "usage: build.sh roll NEW_VERSION SOURCES_DIR"
    version=$2
    sources=$(CDPATH= cd -P "$3" && pwd) || fail "no sources: $3"
    export BASHY_BUILD_PREFLIGHT_MODE=roll
    if [ "${BASHY_BUILD_PREFLIGHT:-}" = off ]; then
      echo "bashy-build build: WARNING: preflight disabled for roll by BASHY_BUILD_PREFLIGHT=off" >&2
    else
      preflight=${BASHY_BUILD_PREFLIGHT:-$here/../../bin/bashy-build-preflight}
      [ -x "$preflight" ] || fail "missing preflight executable: $preflight (see tools/bashy-build/README.md)"
      "$preflight" -mode roll -repo "$here/../.." -lock "$lock" -source "$sources" >&2
    fi
    ;;
  *) fail "usage: build.sh seed VERSION BINARY | roll NEW_VERSION SOURCES_DIR" ;;
esac

go_version=$(get go_version)
go_sha256_amd64=$(get go_sha256_amd64)
go_sha256_arm64=$(get go_sha256_arm64)
python_version=$(get python_version)
python_release=$(get python_release)
python_sha256_amd64=$(get python_sha256_amd64)
zig_version=$(get zig_version)
zig_sha256_amd64=$(get zig_sha256_amd64)
base_image=localhost/bashy-base:$version
image=localhost/bashy-build:$version-go$go_version

ctx=$(mktemp -d)
trap 'rm -rf "$ctx"' EXIT
if [ "$mode" = seed ]; then
  # The start of the chain: a released binary, packaged as it shipped.
  mkdir -p "$ctx/rootfs"
  cp "$binary" "$ctx/rootfs/bashy"
  built_with=released-binary:sha256:$(sha256_file "$binary")
  previous=
else
  previous=$(get bashy_version)
  previous_image=$(get image)
  previous_digest=$(get image_digest)
  [ -n "$previous_digest" ] || fail "the lock has no image_digest for $previous; seed or roll it first"
  # Strictly upon the previous version: the previous bashy (the image's shell)
  # builds the new one with bashy's own dag target (Bash#, no make): the
  # static, purego-free scratch profile (the bashy-based image has no libc),
  # one Go file stamped with version and commit.
  build_id=
  [ -f "$sources/commits.txt" ] && build_id=$(sed -n 's/^bashy_commit=//p' "$sources/commits.txt" | cut -c1-7)
  if [ -z "${BASHY_GO_TARBALL:-}" ]; then
    case ${BASHY_GO_DL_BASE:-} in
      file://*) BASHY_GO_TARBALL=${BASHY_IMAGE_GO_TARBALL:-${BASHY_GO_DL_BASE#file://}/go$go_version.linux-amd64.tar.gz} ;;
      *) BASHY_GO_TARBALL=${BASHY_IMAGE_GO_TARBALL:-} ;;
    esac
    export BASHY_GO_TARBALL
  fi
  if [ -n "${BASHY_GO_TARBALL:-}" ]; then
    [ -f "$BASHY_GO_TARBALL" ] || fail "missing BASHY_GO_TARBALL: $BASHY_GO_TARBALL"
    case "${BASHY_GO_ARCH:-$(uname -m)}" in
      x86_64|amd64) want_go_sum=$go_sha256_amd64 ;;
      aarch64|arm64) want_go_sum=$go_sha256_arm64 ;;
      *) fail "unsupported arch ${BASHY_GO_ARCH:-$(uname -m)}" ;;
    esac
    got_go_sum=$(sha256_file "$BASHY_GO_TARBALL")
    [ "$got_go_sum" = "$want_go_sum" ] || fail "BASHY_GO_TARBALL sha256 $got_go_sum != locked $want_go_sum"
  fi
  # Released bashy never assumes GNU make to build itself: make is shadowed
  # by a stub that fails, so any make call in the self-build breaks loudly.
  # When rolling across a go_version bump, the previous release's image carries
  # the older Go SDK; stage the checksum-locked go_version SDK into binmgr's
  # tree cache so `bashy go` inside the builder uses the locked target SDK.
  go_dl_base=${BASHY_GO_DL_BASE:-https://go.dev/dl}
  BASHY_BUILD_PREFLIGHT_MODE= BASHY_BUILD_CACHE_REQUIRED=1 "${BASHY:-bashy}" "$here/run.sh" "$sources" -- "set -eu
mkdir -p /tmp/no-make
printf '#!/bin/sh\necho bashy self-build must not call make >&2\nexit 127\n' > /tmp/no-make/make
chmod +x /tmp/no-make/make
cp /tmp/no-make/make /tmp/no-make/gmake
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
export PATH=\"\$go_cache/go/bin:/tmp/no-make:\$PATH\"
cd bashy
GOWORK=off CGO_ENABLED=0 VERSION='$version' BUILD_ID='$build_id' BASHY_SCRATCH_ARTIFACT=bin/scratch/bashy-linux-image bashy dag build-bashy-scratch
test -x bin/scratch/bashy-linux-image"
  mkdir -p "$ctx/rootfs"
  cp "$sources/bashy/bin/scratch/bashy-linux-image" "$ctx/rootfs/bashy"
  built_with=$previous_image@$previous_digest
fi
# bashy-base is FROM scratch: a root tree holding bashy, /bin/sh linked to it
# and the builder user (Sprint 227: no distribution image, no package manager).
mkdir -p "$ctx/rootfs/bin" "$ctx/rootfs/etc" "$ctx/rootfs/tmp" "$ctx/rootfs/opt/bashy/bin" "$ctx/rootfs/usr/bin" "$ctx/rootfs/usr/local/bin"
ln -s /bashy "$ctx/rootfs/bin/sh"
ln -s /bashy "$ctx/rootfs/opt/bashy/bin/sh"
ln -s /bashy "$ctx/rootfs/usr/local/bin/bashy"
ln -s /bashy "$ctx/rootfs/usr/bin/env"
# Every command bashy ships for Linux, linked as a program: bashy invoked as
# sh is the strict POSIX shell, which runs a regular built-in (echo, pwd, ...)
# only when the name is also found on PATH, and has no coreutils of its own.
# The list is bashy's own command atlas (coreutils applets and the shell's
# built-ins), read here on the host.
"${BASHY:-bashy}" commands --view shipped --os linux --json </dev/null \
  | "${BASHY:-bashy}" jq -r '.commands[] | select(.dispatch_class == "coreutils" or .dispatch_class == "builtin") | .name' \
  | while read -r applet; do
      [ -e "$ctx/rootfs/opt/bashy/bin/$applet" ] || ln -s /bashy "$ctx/rootfs/opt/bashy/bin/$applet"
    done
[ -L "$ctx/rootfs/opt/bashy/bin/chmod" ] && [ -L "$ctx/rootfs/opt/bashy/bin/pwd" ] || fail "applet links were not staged (bashy commands --view shipped --os linux)"
printf 'root:x:0:0:root:/root:/bin/sh\nbuilder:x:10001:10001:builder:/home/builder:/bin/sh\n' > "$ctx/rootfs/etc/passwd"
printf 'root:x:0:\nbuilder:x:10001:\n' > "$ctx/rootfs/etc/group"
cp "$here/Containerfile.base" "$ctx/Containerfile"

# The build image's toolchains: pinned in image.lock, downloaded once and
# verified here, so the image build itself fetches nothing. Pre-seeded
# tarballs (BASHY_IMAGE_GO_TARBALL, BASHY_PYTHON_TARBALL) or file:// mirrors
# (BASHY_GO_DL_BASE, BASHY_PYTHON_DL_BASE) serve an offline run.
tctx=$ctx/toolchains
mkdir -p "$tctx"
cp "$here/Containerfile" "$tctx/Containerfile"
fetch_pinned() { # URL SHA256 OUT [PRESEEDED]
  if [ -n "${4:-}" ]; then
    [ -f "$4" ] || fail "missing pre-seeded tarball: $4"
    cp "$4" "$3"
  else
    case $1 in
      file://*) cp "${1#file://}" "$3" || fail "missing mirrored file: $1" ;;
      *)
        [ "$sealed" != 1 ] || fail "a sealed build refuses to download $1; pre-seed it (BASHY_IMAGE_GO_TARBALL / BASHY_PYTHON_TARBALL / BASHY_ZIG_TARBALL) or point BASHY_GO_DL_BASE / BASHY_PYTHON_DL_BASE at a file:// mirror"
        "${BASHY:-bashy}" fetch --fail --timeout 15m --output "$3" "$1" || fail "download failed: $1 (check network access, or pre-seed the tarball)" ;;
    esac
  fi
  got=$(sha256_file "$3")
  [ "$got" = "$2" ] || fail "$1: sha256 $got, but image.lock pins $2"
}
case "${BASHY_GO_ARCH:-$(uname -m)}" in
  x86_64|amd64) target_arch=amd64; go_sum=$go_sha256_amd64; py_sum=$python_sha256_amd64; zig_sum=$zig_sha256_amd64; py_arch=x86_64 ;;
  *) fail "the official build image is amd64: no pinned standalone Python for $(uname -m)" ;;
esac
image_go_base=${BASHY_GO_DL_BASE:-https://go.dev/dl}
image_python_base=${BASHY_PYTHON_DL_BASE:-https://github.com/astral-sh/python-build-standalone/releases/download}
image_zig_base=${BASHY_ZIG_DL_BASE:-https://ziglang.org/download}
fetch_pinned "$image_go_base/go$go_version.linux-$target_arch.tar.gz" "$go_sum" "$tctx/go.tar.gz" "${BASHY_IMAGE_GO_TARBALL:-}"
fetch_pinned "$image_python_base/$python_release/cpython-$python_version%2B$python_release-$py_arch-unknown-linux-musl-install_only.tar.gz" "$py_sum" "$tctx/python.tar.gz" "${BASHY_PYTHON_TARBALL:-}"
fetch_pinned "$image_zig_base/$zig_version/zig-$py_arch-linux-$zig_version.tar.xz" "$zig_sum" "$tctx/zig.tar.xz" "${BASHY_ZIG_TARBALL:-}"

oci_build_flags=
oci_run_flags=
if [ "$sealed" = 1 ]; then
  oci_build_flags="--pull=never --network=none"
  oci_run_flags="--network=none"
fi
# shellcheck disable=SC2086
$oci build $oci_build_flags -t "$base_image" \
  --build-arg VERSION="$version" \
  --build-arg BUILT_WITH="$built_with" \
  "$ctx"

base_digest=$(digest_of "$base_image")
# shellcheck disable=SC2086
$oci build $oci_build_flags -t "$image" -f "$tctx/Containerfile" \
  --build-arg BASE_IMAGE="$base_image@$base_digest" \
  --build-arg GO_VERSION="$go_version" \
  --build-arg GO_SHA256_AMD64="$go_sha256_amd64" \
  --build-arg GO_SHA256_ARM64="$go_sha256_arm64" \
  --build-arg PYTHON_VERSION="$python_version" \
  --build-arg PYTHON_SHA256_AMD64="$python_sha256_amd64" \
  --build-arg ZIG_VERSION="$zig_version" \
  --build-arg ZIG_SHA256_AMD64="$zig_sha256_amd64" \
  --build-arg TARGETARCH="$target_arch" \
  --build-arg IMAGE_ID="$image" \
  "$tctx"
image_digest=$(digest_of "$image")
# A unique tag per build: a later build reuses $image, and an untagged image
# cannot be found locally by name@digest, so the lock names this tag.
unique=$image-$(echo "$image_digest" | sed 's/^sha256://' | cut -c1-12)
$oci tag "$image" "$unique"

# Smoke: the image runs bashy as its shell and has the toolchain.
# shellcheck disable=SC2086
$oci run --rm $oci_run_flags "$image@$image_digest" -c 'bashy --version | head -1; go version; python3 --version; cc --version | head -1; test -n "$BASHY_BUILD_IMAGE"'

cat <<EOF
# image.lock values for $version (commit these):
bashy_version=$version
bashy_sha256=$(sha256_file "$ctx/rootfs/bashy")
previous_version=$previous
built_with_digest=$built_with
base_image=$base_image
base_digest=$base_digest
image=$unique
image_digest=$image_digest
EOF
if [ "$mode" = roll ] && [ -f "$sources/commits.txt" ]; then
  sed 's/^/source_/' "$sources/commits.txt"
fi
