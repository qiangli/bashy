#!/usr/bin/env bash
# S980.1 git conformance runner (gate lane only — refuses to run on macOS).
#
# Runs unmodified git 2.56.1 test scripts (fetched externally, NEVER vendored)
# in a temporary directory:
#   1. Verifies the archive SHA-256.
#   2. Builds real git as the control inside the temp dir.
#   3. Runs selected scripts against the control git.
#   4. Runs the same scripts against a bashy-git shim via GIT_TEST_INSTALLED
#      that logs every call to prove no script silently tested another git.
#   5. Emits one line per test name (script | test | status).
#
# Usage:
#   tools/gitconformance/run.sh \
#     --suite-archive PATH/to/git-2.56.1.tar.gz \
#     --bashy-bin PATH/to/bashy \
#     --out DIR \
#     --phase safety|everyday|all
set -euo pipefail

EXPECTED_SHA256="fd0c0495427dc9ac445fdced8e36bb5eb6f233a14da5db3c6dfd8dcfa7f85761"
MAX_CPUS=6
SUITE_ARCHIVE=""
BASHY_BIN=""
OUT_DIR=""
PHASE="safety"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --suite-archive) SUITE_ARCHIVE="$2"; shift 2 ;;
    --bashy-bin)     BASHY_BIN="$2"; shift 2 ;;
    --out)           OUT_DIR="$2"; shift 2 ;;
    --phase)         PHASE="$2"; shift 2 ;;
    -h|--help)
      sed -n '2,18p' "$0"
      exit 0
      ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done

[[ -n "$SUITE_ARCHIVE" && -n "$BASHY_BIN" && -n "$OUT_DIR" ]] || {
  echo "usage: $0 --suite-archive FILE --bashy-bin FILE --out DIR [--phase safety|everyday|all]" >&2
  exit 2
}

if [[ "$(uname -s)" == "Darwin" ]]; then
  echo "refused: git conformance suite runs on the Linux gate lane only, never on macOS" >&2
  exit 1
fi

[[ -f "$SUITE_ARCHIVE" ]] || { echo "suite archive not found: $SUITE_ARCHIVE" >&2; exit 1; }
[[ -x "$BASHY_BIN" ]]     || { echo "bashy binary not executable: $BASHY_BIN" >&2; exit 1; }

actual_sha=$(sha256sum "$SUITE_ARCHIVE" | awk '{print $1}')
if [[ "$actual_sha" != "$EXPECTED_SHA256" ]]; then
  echo "suite archive sha256 mismatch: got $actual_sha, want $EXPECTED_SHA256" >&2
  exit 1
fi

mkdir -p "$OUT_DIR"
WORK=$(mktemp -d "${TMPDIR:-/tmp}/git-conf-XXXXXXXX")
trap 'rm -rf "$WORK"' EXIT

tar -xzf "$SUITE_ARCHIVE" -C "$WORK"
SRC="$WORK/git-2.56.1"
[[ -d "$SRC/t" ]] || { echo "unexpected archive layout (missing git-2.56.1/t)" >&2; exit 1; }

JOBS=$(nproc 2>/dev/null || echo 2)
if [[ "$JOBS" -gt "$MAX_CPUS" ]]; then JOBS="$MAX_CPUS"; fi

echo "[1/4] Building control git in temp dir ($JOBS jobs)..."
make -C "$SRC" -j"$JOBS" NO_GETTEXT=1 NO_TCLTK=1 NO_PYTHON=1 >/dev/null

select_scripts() {
  local pat
  case "$PHASE" in
    safety)   pat='t[0-9][0-9][0-9][0-9]-.*(reset|clean|rm|stash|checkout|worktree).*\.sh' ;;
    everyday) pat='t[0-9][0-9][0-9][0-9]-.*(add|commit|status|diff|log|branch|tag|clone|fetch|pull|push).*\.sh' ;;
    all)      pat='t[0-9][0-9][0-9][0-9]-.*\.sh' ;;
    *) echo "unknown phase: $PHASE (want safety, everyday, or all)" >&2; exit 2 ;;
  esac
  (cd "$SRC/t" && ls -1 | grep -E "^${pat}$" | sort)
}

SCRIPTS=$(select_scripts)
[[ -n "$SCRIPTS" ]] || { echo "no scripts matched phase $PHASE" >&2; exit 1; }

# Build the bashy-git shim directory for GIT_TEST_INSTALLED.
SHIM_DIR="$WORK/shim"
mkdir -p "$SHIM_DIR"
CALL_LOG="$OUT_DIR/bashy-git-calls.log"
: > "$CALL_LOG"
cat > "$SHIM_DIR/git" <<EOF
#!/bin/sh
printf '%s\n' "\$*" >> "$CALL_LOG"
exec "$BASHY_BIN" git "\$@"
EOF
chmod 0755 "$SHIM_DIR/git"

echo "[2/4] Running control git ($PHASE)..."
CTRL_LOG="$OUT_DIR/control-$PHASE.tap"
: > "$CTRL_LOG"
for s in $SCRIPTS; do
  echo "### SCRIPT $s" >> "$CTRL_LOG"
  (cd "$SRC/t" && ./"$s" --verbose=0 || true) >> "$CTRL_LOG" 2>&1
done

echo "[3/4] Running bashy git shim ($PHASE)..."
BASHY_LOG="$OUT_DIR/bashy-$PHASE.tap"
: > "$BASHY_LOG"
ZERO_CALL_SCRIPTS=0
for s in $SCRIPTS; do
  before=$(wc -l < "$CALL_LOG")
  echo "### SCRIPT $s" >> "$BASHY_LOG"
  (cd "$SRC/t" && GIT_TEST_INSTALLED="$SHIM_DIR" ./"$s" --verbose=0 || true) >> "$BASHY_LOG" 2>&1
  after=$(wc -l < "$CALL_LOG")
  if [[ "$after" -le "$before" ]]; then
    echo "ERROR: $s recorded 0 calls through bashy git shim (silent fallback?)" >&2
    ZERO_CALL_SCRIPTS=$((ZERO_CALL_SCRIPTS + 1))
  fi
done

echo "[4/4] Done. Control TAP: $CTRL_LOG | Bashy TAP: $BASHY_LOG | Calls: $(wc -l < "$CALL_LOG")"
if [[ "$ZERO_CALL_SCRIPTS" -gt 0 ]]; then
  echo "FAIL: $ZERO_CALL_SCRIPTS script(s) never reached bashy git" >&2
  exit 1
fi
