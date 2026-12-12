#!/bin/sh
# Exercise the real Makefile/helper wiring without building or running OCI.
# The shebang's fake bash consumes the product selector, as Bashy does.
set -eu

root=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd -P)
scratch=$(mktemp -d "${TMPDIR:-/tmp}/bashy-container-mode.XXXXXX")
trap 'rm -rf "$scratch"' EXIT HUP INT TERM
mkdir -p "$scratch/repo/scripts" "$scratch/fakebin"
cp "$root/dag.md" "$scratch/repo/dag.md"
printf '%s\n' 'require github.com/qiangli/bash v0.0.0-test' >"$scratch/repo/go.mod"
cp "$root/scripts/test-bash-container.sh" "$root/scripts/test-lane-id.sh" \
  "$root/scripts/conformance-podman-preflight.sh" "$scratch/repo/scripts/"

cat >"$scratch/fakebin/bash" <<'EOF'
#!/bin/sh
unset BASHY_BASHPP
printf '%s\n' consumed >>"$MODE_SHELL_LOG"
exec /bin/bash "$@"
EOF
cat >"$scratch/fakebin/go" <<'EOF'
#!/bin/sh
case "$*" in
  'env GOARCH') printf '%s\n' amd64 ;;
  'run ./tools/bash53evidence '*) exit 0 ;;
  *) exit 81 ;;
esac
EOF
cat >"$scratch/fakebin/oci" <<'EOF'
#!/bin/sh
printf '%s\n' "$@" >>"$MODE_OCI_LOG"
case "$1" in
  info) exit 0 ;;
  image) printf '%s\n' sha256:fake; exit 0 ;;
  run) printf '%s\n' '{"schema_version":1,"infrastructure":{"status":"ok"},"verdicts":[],"summary":{"passed":0,"failed":0,"skipped":0,"timed_out":0}}'; exit 0 ;;
  *) exit 82 ;;
esac
EOF
cat >"$scratch/fakebin/git" <<'EOF'
#!/bin/sh
printf '%s\n' fakecommit
EOF
cat >"$scratch/repo/scripts/build-conformance-image.sh" <<'EOF'
#!/bin/sh
exit 0
EOF
chmod +x "$scratch/fakebin/bash" "$scratch/fakebin/go" "$scratch/fakebin/oci" "$scratch/fakebin/git" \
  "$scratch/repo/scripts/build-conformance-image.sh"
export MODE_OCI_LOG=$scratch/oci.log MODE_SHELL_LOG=$scratch/shell.log
bashy_bin=${BASHY:-$(command -v bashy 2>/dev/null || echo "$root/bin/bashy")}
export PATH=$scratch/fakebin:/usr/bin:/bin BASHY_TEST_LANE=mode-regression
export GO=go BASH53_OCI=oci CONTAINER_HOST=unused
fail() { echo "test-bash-container-mode: $*" >&2; exit 1; }

mkdir -p "$scratch/preflight-bin" "$scratch/sbin"
cat >"$scratch/preflight-bin/uname" <<'EOF'
#!/bin/sh
printf '%s\n' "$PREFLIGHT_OS"
EOF
chmod +x "$scratch/preflight-bin/uname"
preflight() {
  PREFLIGHT_OS="$1" PATH="$2" /bin/bash -c '
    set -eu
    . "$1"
    conformance_podman_preflight "$2"
  ' preflight "$root/scripts/conformance-podman-preflight.sh" "$scratch/sbin"
}
preflight Linux "$scratch/preflight-bin" || fail 'Linux without firewall tools was refused'
printf '#!/bin/sh\nexit 99\n' >"$scratch/sbin/iptables"
chmod +x "$scratch/sbin/iptables"
status=0
preflight Linux "$scratch/preflight-bin" 2>"$scratch/err" || status=$?
[ "$status" = 2 ] || fail "missing firewall PATH entry exited $status, want 2"
grep -qF "Podman network setup needs iptables or nft. iptables is in $scratch/sbin but is missing from PATH." \
  "$scratch/err" || fail 'missing firewall PATH diagnosis'
grep -qxF '  export PATH="$PATH:/usr/sbin:/sbin"' "$scratch/err" || fail 'missing PATH fix'
preflight Darwin "$scratch/preflight-bin" || fail 'macOS was refused'
preflight Linux "$scratch/preflight-bin:$scratch/sbin" || fail 'Linux with iptables on PATH was refused'
# Keep the mode wiring checks independent of the host's firewall installation.
export PATH="$PATH:$scratch/sbin"

for mode in 0 1; do
  target=test-bash-container
  [ "$mode" = 0 ] || target=test-bash-container-bashpp
  : >"$MODE_OCI_LOG"
  : >"$MODE_SHELL_LOG"
  # An inherited product selector and a stale harness request cannot override
  # either target. The helper's env-bash consumes the former before forwarding.
  (cd "$scratch/repo" && BASHY_BASHPP=1 BASH53_BASHPP=stale "$bashy_bin" dag "$target") >"$scratch/out" 2>"$scratch/err" || {
      cat "$scratch/err" >&2
      fail "target $target failed"
    }
  grep -qx consumed "$MODE_SHELL_LOG" || fail 'env-bash did not consume the product selector'
  grep -qx "BASH53_BASHPP=$mode" "$MODE_OCI_LOG" || fail "lost requested mode $mode"
  if grep -q '^BASHY_BASHPP=' "$MODE_OCI_LOG"; then
    fail 'helper forwarded the consumed product selector'
  fi
  awk -v expected="$mode" '
    previous == "-bashpp-mode" && $0 == expected { found = 1 }
    { previous = $0 }
    END { exit !found }
  ' "$MODE_OCI_LOG" || fail "runner did not receive an independent mode $mode assertion"
done

for mode in '' lost; do
  : >"$MODE_OCI_LOG"
  if BASH53_BASHPP="$mode" /bin/bash "$scratch/repo/scripts/test-bash-container.sh" \
    >"$scratch/out" 2>"$scratch/err"; then
    fail "invalid selector '$mode' succeeded"
  else
    status=$?
  fi
  [ "$status" = 2 ] || fail "invalid selector exited $status, want 2"
  grep -q 'require BASH53_BASHPP=0 or 1' "$scratch/err" || fail 'missing selector was silent'
  [ ! -s "$MODE_OCI_LOG" ] || fail 'invalid selector reached OCI'
done
echo 'test-bash-container-mode: PASS'
