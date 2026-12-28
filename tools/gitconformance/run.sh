#!/usr/bin/env bash
# Runs git's own, unmodified test scripts against `bashy git` and lists the
# result of every test by name. Linux test lane only.
#
# The suite is GPL-2.0. It is given as an archive, checked by checksum, unpacked
# in a temporary directory and removed again. It is never copied into this repo.
#
#   run.sh --suite-archive git-2.56.1.tar.gz --bashy-bin BASHY --report-bin BIN \
#          --out DIR [--phase safety|everyday|all] [--scripts "t7102-reset.sh ..."]
#          [--focus "reset clean ..."]
#
# Real git, built from the same archive, runs the same scripts as the control.
# DIR/results.txt has one line per test; DIR/summary.txt the totals.
# --focus sends only the named commands to bashy git and all others to the real
# git. It is not a conformance result: it shows what one command does when the
# set-up around it is right. Without it, no other git may run at all.
# Exit 0 means the run is complete, not that every test passed.
set -euo pipefail

EXPECTED_SHA256="fd0c0495427dc9ac445fdced8e36bb5eb6f233a14da5db3c6dfd8dcfa7f85761"
MAX_CPUS=6
MAX_RUN_SECONDS=3600
SCRIPT_LIMIT=600 # seconds for one test script
RUN_LIMIT="${RUN_LIMIT:-$MAX_RUN_SECONDS}" # seconds for the whole run (<= 60 minutes)
[[ "$RUN_LIMIT" =~ ^[0-9]+$ ]] && (( RUN_LIMIT >= 1 && RUN_LIMIT <= MAX_RUN_SECONDS )) || {
  echo "gitconformance: RUN_LIMIT must be 1..${MAX_RUN_SECONDS}s" >&2
  exit 1
}
SUITE_ARCHIVE="" BASHY_BIN="" REPORT_BIN="" OUT_DIR="" PHASE=safety SCRIPTS="" FOCUS=""

die() { echo "gitconformance: $*" >&2; exit 1; }

TIMED_INNER=0
if [[ "${1:-}" == "--_timed-inner" ]]; then
  [[ $# -ge 2 && -f "$2" && "$(cat "$2" 2>/dev/null)" == "gitconformance-timed" ]] || {
    echo "gitconformance: invalid internal option --_timed-inner" >&2
    exit 1
  }
  rm -f "$2"
  TIMED_INNER=1
  shift 2
fi
ORIG_ARGS=("$@")
while [[ $# -gt 0 ]]; do
  case "$1" in
    -h|--help) sed -n '2,18p' "$0"; exit 0 ;;
    --suite-archive|--bashy-bin|--report-bin|--out|--phase|--scripts|--focus)
      [[ $# -ge 2 ]] || die "$1 needs a value; see --help"
      case "$1" in
        --suite-archive) SUITE_ARCHIVE=$2 ;;
        --bashy-bin) BASHY_BIN=$2 ;;
        --report-bin) REPORT_BIN=$2 ;;
        --out) OUT_DIR=$2 ;;
        --phase) PHASE=$2 ;;
        --scripts) SCRIPTS=$2 ;;
        --focus) FOCUS=$2 ;;
      esac
      shift 2 ;;
    *) die "unknown option $1; see --help" ;;
  esac
done

[[ "$(uname -s)" == Linux ]] || die "refused: git's test suite runs on the Linux test lane only"
if (( TIMED_INNER == 0 )); then
  timed_token=$(mktemp "${TMPDIR:-/tmp}/git-conf-timed.XXXXXXXX")
  printf 'gitconformance-timed' >"$timed_token"
  rc=0
  timeout -k 30 "$RUN_LIMIT" "$0" --_timed-inner "$timed_token" "${ORIG_ARGS[@]}" || rc=$?
  rm -f "$timed_token"
  exit "$rc"
fi
RUN_DEADLINE=$(( $(date +%s) + RUN_LIMIT ))
[[ "$(id -u)" != 0 ]] || die "refused: run as an ordinary user; git's permission tests are skipped for root"
[[ -f "$SUITE_ARCHIVE" ]] || die "no suite archive at '$SUITE_ARCHIVE'; pass --suite-archive"
[[ -x "$BASHY_BIN" ]] || die "no program at '$BASHY_BIN'; pass --bashy-bin"
[[ -x "$REPORT_BIN" ]] || die "no program at '$REPORT_BIN'; build it with 'go build ./tools/gitconformance' and pass --report-bin"
[[ -n "$OUT_DIR" ]] || die "pass --out DIR"
echo "$EXPECTED_SHA256  $SUITE_ARCHIVE" | sha256sum -c --quiet - || die "the suite archive is not the pinned git 2.56.1"

mkdir -p "$OUT_DIR"
OUT_DIR=$(cd "$OUT_DIR" && pwd)
[[ -z "$(ls -A "$OUT_DIR")" ]] || die "$OUT_DIR is not empty; pass a new directory"
WORK=$(mktemp -d "${TMPDIR:-/tmp}/git-conf-XXXXXXXX")
trap 'chmod -R u+rwx "$WORK" 2>/dev/null || true; rm -rf "$WORK"' EXIT

JOBS=$(nproc)
[[ "$JOBS" -le "$MAX_CPUS" ]] || JOBS=$MAX_CPUS

echo "[1/4] building the control git ($JOBS jobs)"
tar -xzf "$SUITE_ARCHIVE" -C "$WORK"
SRC="$WORK/git-2.56.1"
make -C "$SRC" -j"$JOBS" NO_RUST=1 NO_GETTEXT=1 NO_TCLTK=1 NO_PYTHON=1 >"$OUT_DIR/build.log" 2>&1 ||
  die "building the control git failed; see $OUT_DIR/build.log"

if [[ -z "$SCRIPTS" ]]; then
  case "$PHASE" in
    safety) pat='(reset|clean|rm|stash|checkout|worktree)' ;;
    everyday) pat='(add|commit|status|diff|log|branch|tag|clone|fetch|pull|push)' ;;
    all) pat='' ;;
    *) die "unknown phase $PHASE; use safety, everyday or all" ;;
  esac
  SCRIPTS=$(cd "$SRC/t" && ls | grep -E "^t[0-9]{4}-.*$pat.*\.sh$")
fi
for s in $SCRIPTS; do [[ -f "$SRC/t/$s" ]] || die "the suite has no script $s"; done
printf '%s\n' $SCRIPTS >"$OUT_DIR/scripts.txt"

# Every git the tests call is this file. It notes the call, its exit code and a
# refusal in the log of the running test, where the test's own header shows which
# test it belongs to. bashy's own files stay outside the test's home directory.
mkdir -p "$WORK/shim" "$WORK/no-exec-path" "$WORK/bashy-home" "$WORK/real"
cat >"$WORK/shim/git" <<SHIM
#!/bin/sh
log=\${GIT_TEST_TEE_OUTPUT_FILE:-/dev/null}
# The test library itself asks these before the first test; they are not under
# test, and a refusal here would be blamed for every later failure.
case "\$*" in
--exec-path) echo '$WORK/no-exec-path'; exit 0 ;;
version | 'version --build-options') exec '$WORK/real/git' "\$@" ;;
esac
if test -n '$FOCUS'; then
	skip= verb=
	for a; do
		if test -n "\$skip"; then skip=; continue; fi
		case "\$a" in
		-C | -c | --git-dir | --work-tree | --namespace) skip=1 ;;
		-*) ;;
		*) verb=\$a; break ;;
		esac
	done
	case ' $FOCUS ' in
	*" \$verb "*) ;;
	*) GIT_EXEC_PATH='$WORK/real' exec '$WORK/real/git' "\$@" ;;
	esac
fi
printf '### bashy-git call: %s\n' "\$(printf '%s ' "\$@" | tr '\n' ' ' | sed 's/ *\$//')" >>"\$log"
# The library makes some test repositories with an empty template. That is its
# own set-up, before the first test; refused, it would hide the whole script.
if test \$# = 3 && test "\$1 \$2" = 'init --template='; then
	case "\$3" in *'/trash directory.'*) set -- init "\$3" ;; esac
fi
# The suite names its first branch through a variable only real git reads.
if test "\$1" = init && test -n "\$GIT_TEST_DEFAULT_INITIAL_BRANCH_NAME"; then
	case " \$* " in
	*' -b '* | *' --initial-branch'* | *' --bare '*) ;;
	*) shift; set -- init -b "\$GIT_TEST_DEFAULT_INITIAL_BRANCH_NAME" "\$@" ;;
	esac
fi
err=\$(mktemp '$WORK/err.XXXXXXXX') || exit 125
before=\$(mktemp '$WORK/before.XXXXXXXX') || exit 125
after=\$(mktemp '$WORK/after.XXXXXXXX') || exit 125
inbuf=
case " \$* " in
*' --index-info '* | *' diff-pairs '*)
	if ! test -t 0; then
		inbuf=\$(mktemp '$WORK/in.XXXXXXXX') || exit 125
		cat >"\$inbuf"
		exec <"\$inbuf"
	fi
	;;
esac
out1=\$(readlink -f /proc/self/fd/1 2>/dev/null || true)
out2=\$(readlink -f /proc/self/fd/2 2>/dev/null || true)
tab=\$(printf '\t')
snap_tree() {
	find . -type f ! -path './.bashy/*' -printf '%p\t%i\t%s\t%T@\t%C@\n' 2>/dev/null | LC_ALL=C sort
}
snap_tree >"\$before"
BASHY_HOME='$WORK/bashy-home' XDG_CACHE_HOME='$WORK/bashy-home/cache' BASHY_OTEL_SPOOL='$WORK/bashy-home/spans.jsonl' BASHY_HINTS=off '$BASHY_BIN' git "\$@" 2>"\$err"
rc=\$?
if test \$rc -ne 0; then
	why=\$(grep -m1 -E "not served by|not applied by bashy|nothing ran|not supported by|needs host Git" "\$err") && {
		printf '### bashy-git refused: %s\n' "\$why" >>"\$log"
		snap_tree >"\$after"
		changed=
		while IFS="\$tab" read -r p _rest; do
			test -n "\$p" || continue
			rp=\$(readlink -f "\$p" 2>/dev/null || printf '%s' "\$p")
			test "\$rp" = "\$out1" && continue
			test "\$rp" = "\$out2" && continue
			changed=\$p
			break
		done <<EOF_DIFF
\$(comm -3 "\$before" "\$after" | sed 's/^	//')
EOF_DIFF
		test -z "\$changed" || printf '### bashy-git refused but changed: %s\n' "\$changed" >>"\$log"
	}
fi
printf '### bashy-git exit: %s\n' "\$rc" >>"\$log"
cat "\$err" >&2
rm -f "\$err" "\$before" "\$after" \${inbuf:+"\$inbuf"}
exit \$rc
SHIM
chmod 0755 "$WORK/shim/git"

# One script: its exit code is recorded, never swallowed.
cat >"$WORK/one" <<'ONE'
#!/usr/bin/env bash
cd "$SRC/t" || exit 255
rc=0
timeout -k 10 "$SCRIPT_LIMIT" "./$1" --verbose-log -x >"$SIDE/tap/$1" 2>"$SIDE/tap/$1.err" </dev/null || rc=$?
echo "$rc" >"$SIDE/tap/$1.exit"
ONE
chmod 0755 "$WORK/one"

run_side() { # NAME [ENV=VALUE ...]
  local side="$OUT_DIR/$1"; shift
  local rem=$(( RUN_DEADLINE - $(date +%s) ))
  (( rem > 0 )) || die "exceeded ${RUN_LIMIT}s gate budget before $1 side"
  mkdir -p "$side/tap"
  timeout -k 30 "$rem" env SRC="$SRC" SIDE="$side" SCRIPT_LIMIT="$SCRIPT_LIMIT" TEST_OUTPUT_DIRECTORY="$side" "$@" \
    xargs -P "$JOBS" -n 1 "$WORK/one" <"$OUT_DIR/scripts.txt" ||
    die "$1 side exceeded ${RUN_LIMIT}s gate budget or xargs failed"
  chmod -R u+rwx "$side" && rm -rf "$side"/trash*
}

echo "[2/4] control: $(wc -l <"$OUT_DIR/scripts.txt") scripts with real git"
run_side control
echo "[3/4] the same scripts with bashy git"
# Put the control git away and leave a trap in its place: a test that reaches
# any git but the one under test shows it in its log, and the run is refused.
# The same trap stands in for the programs go-git's own transport starts.
cat >"$WORK/trap" <<'TRAP'
#!/bin/sh
echo "### other git reached: $0 $*" >>"${GIT_TEST_TEE_OUTPUT_FILE:-/dev/null}"
echo "gitconformance: another git was reached: $0" >&2
exit 125
TRAP
chmod 0755 "$WORK/trap"
traps=()
for f in "$SRC"/git "$SRC"/git-*; do
  [[ -f "$f" ]] || continue
  cp "$f" "$WORK/real/"
  [[ -x "$f" ]] || continue
  traps+=("$f")
done
for f in "$SRC"/git-sh-i18n*; do
  [[ -f "$f" && ! -x "$f" ]] && cp "$f" "$WORK/no-exec-path/"
done
# These are hard links to one file: remove each, never write into it.
for f in "${traps[@]}"; do
  rm -f "$f"
  cp "$WORK/trap" "$f"
done
for f in git-upload-pack git-receive-pack git-upload-archive git-shell; do
  cp "$WORK/trap" "$WORK/shim/$f"
done
if [[ -z "$FOCUS" ]]; then
  IFS=: read -r -a path_dirs <<<"${PATH:-}:"
  for d in "${path_dirs[@]}"; do
    dir="${d:-.}"
    [[ ! -e "$dir/git" ]] || die "refused: $dir/git is on PATH; run in a container without another git on PATH"
  done
  if found_git=$(type -P git 2>/dev/null) && [[ -n "$found_git" ]]; then
    die "refused: $found_git is on PATH; run in a container without another git on PATH"
  fi
fi
run_side bashy GIT_TEST_INSTALLED="$WORK/shim"
echo "[4/4] results"
"$REPORT_BIN" "$OUT_DIR"
