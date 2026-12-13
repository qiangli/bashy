#!/bin/sh
# scripts/test-release-qa-lane.sh — focused test for script/bashy-release-qa-lane.sh.
#
# Hermetic: every tour checkout, cases.tsv, story register, and check.sh
# stub is built under a temp dir. No network, no hostnames.
set -u

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
lane=$script_dir/../script/bashy-release-qa-lane.sh
tmp=${TMPDIR:-/tmp}/test-qa-lane.$$
trap 'rm -rf "$tmp"' EXIT HUP INT TERM
mkdir -p "$tmp/todo" "$tmp/tour"
printf '#!/bin/sh\nexit 0\n' >"$tmp/fake-bashy"

story() { # id body... -> writes todo/<id>-story.md
    id=$1; shift
    { printf -- '---\nid: %s\nkind: task\ntitle: probe\nseq: 1\nstatus: todo\n' "$id"; printf '%s\n' "$@"; printf -- '---\n'; } >"$tmp/todo/$id-story.md"
}
story deadbeef12345678 'sprint: 517' 'due: 2099-01-15T00:00:00Z'
story feedface12345678 'sprint: 517'
story cafef00d12345678 'due: 2099-01-15T00:00:00Z'
story 0badc0de12345678 'sprint: 517' 'due: 2001-02-03T00:00:00Z'

# A stub tour: canned transcript lines plus a check.sh-style summary.
# STUB_SUMMARY and STUB_RC tune it per case.
mk_tour() { # cases-body...
    rm -f "$tmp/tour/cases.tsv" "$tmp/tour/check.sh"
    printf '# id\tmode\tfile\tneeds\trc\txfail\n%s\n' "$1" >"$tmp/tour/cases.tsv"
    cat >"$tmp/tour/check.sh" <<'EOF'
#!/bin/sh
printf '%s\n' "$STUB_LINES"
printf 'tour: %s\n' "$STUB_SUMMARY"
exit "${STUB_RC:-0}"
EOF
}
run_lane() { # args... -> runs the lane against the fixture tour+register
    STUB_LINES=${STUB_LINES:-} STUB_SUMMARY=${STUB_SUMMARY:-} STUB_RC=${STUB_RC:-0} \
        sh "$lane" --tour-dir "$tmp/tour" --todo-dir "$tmp/todo" "$@"
}
expect_ok() {
    out=$("$@" 2>&1) || { echo "expected success: $*"; printf '%s\n' "$out"; exit 1; }
    printf '%s\n' "$out"
}
expect_fail() {
    if out=$("$@" 2>&1); then echo "expected failure: $*"; printf '%s\n' "$out"; exit 1; fi
    printf '%s\n' "$out"
}

TAB=$(printf '\t')

# 1. No markers: tour summary counts are re-printed by the lane.
STUB_LINES='tour: PASS a' STUB_SUMMARY='3 passed, 0 failed, 1 skipped, 2 known-failing (v)' STUB_RC=0
mk_tour "a${TAB}run${TAB}f.bsh${TAB}-${TAB}0"
out=$(expect_ok run_lane --binary "$tmp/fake-bashy")
printf '%s\n' "$out" | grep -q 'qa-lane: 3 passed, 0 failed, 2 known-failing, 1 skipped' ||
    { echo "lane summary must carry known-failing and skipped counts"; printf '%s\n' "$out"; exit 1; }

# 2. Storied + dated markers pass --check-only.
mk_tour "a${TAB}run${TAB}f.bsh${TAB}-${TAB}0${TAB}windows=todo:deadbeef12345678;ci:darwin=todo:deadbeef12345678"
expect_ok run_lane --binary "$tmp/fake-bashy" --check-only >/dev/null

# 3. Each undated/unstoried shape fails --check-only.
mk_tour "a${TAB}run${TAB}f.bsh${TAB}-${TAB}0${TAB}windows=todo:79d2994c"
expect_fail run_lane --binary "$tmp/fake-bashy" --check-only >/dev/null
mk_tour "a${TAB}run${TAB}f.bsh${TAB}-${TAB}0${TAB}windows=todo:feedface12345678"
out=$(expect_fail run_lane --binary "$tmp/fake-bashy" --check-only); printf '%s\n' "$out" | grep -q 'no due date' || exit 1
mk_tour "a${TAB}run${TAB}f.bsh${TAB}-${TAB}0${TAB}windows=todo:cafef00d12345678"
out=$(expect_fail run_lane --binary "$tmp/fake-bashy" --check-only); printf '%s\n' "$out" | grep -q 'on no sprint' || exit 1
mk_tour "a${TAB}run${TAB}f.bsh${TAB}-${TAB}0${TAB}windows=todo:0badc0de12345678"
out=$(expect_fail run_lane --binary "$tmp/fake-bashy" --check-only); printf '%s\n' "$out" | grep -q 'is past' || exit 1
mk_tour "a${TAB}run${TAB}f.bsh${TAB}-${TAB}0${TAB}plan9=todo:deadbeef12345678"
expect_fail run_lane --binary "$tmp/fake-bashy" --check-only >/dev/null
mk_tour "a${TAB}run${TAB}f.bsh${TAB}-${TAB}0${TAB}windows=web:1234"
expect_fail run_lane --binary "$tmp/fake-bashy" --check-only >/dev/null

# 4. Ambiguous story id fails closed.
story deadbeef12345678b 'sprint: 517' 'due: 2099-01-15T00:00:00Z'
story deadbeef12345678c 'sprint: 517' 'due: 2099-01-15T00:00:00Z'
mk_tour "a${TAB}run${TAB}f.bsh${TAB}-${TAB}0${TAB}windows=todo:deadbeef12345678"
expect_fail run_lane --binary "$tmp/fake-bashy" --check-only >/dev/null
rm "$tmp/todo/deadbeef12345678b-story.md" "$tmp/todo/deadbeef12345678c-story.md"

# 5. A tour failure fails the lane even with clean cards; the lane still
#    prints its counts summary.
STUB_LINES='tour: FAIL a' STUB_SUMMARY='1 passed, 1 failed, 0 skipped, 0 known-failing (v)' STUB_RC=1
mk_tour "a${TAB}run${TAB}f.bsh${TAB}-${TAB}0"
out=$(expect_fail run_lane --binary "$tmp/fake-bashy"); printf '%s\n' "$out" | grep -q 'qa-lane: 1 passed, 1 failed' || exit 1

# 6. A tour that prints no countable summary fails the lane closed.
STUB_LINES='tour: PASS a' STUB_SUMMARY='all good (no numbers)' STUB_RC=0
mk_tour "a${TAB}run${TAB}f.bsh${TAB}-${TAB}0"
out=$(expect_fail run_lane --binary "$tmp/fake-bashy"); printf '%s\n' "$out" | grep -q 'no countable summary' || exit 1

# 7. Upgrade step: a stub installer drops a bashy that reports the requested
#    release and its commit, and moves the source checkout (pristine ref) to
#    that commit like `bashy self install` does; STUB_BREAK=<release> makes the
#    probe fail after that install; STUB_STALE_SRC=1 leaves the source checkout
#    at the previous release (the rc.42 red 3 shape).
cat >"$tmp/installer.sh" <<'EOF'
#!/bin/sh
while [ $# -gt 0 ]; do case "$1" in --version) v=$2; shift 2 ;; *) shift ;; esac; done
case "$v" in *rc.41*) c=4141414141414141414141414141414141414141 ;; *) c=4242424242424242424242424242424242424242 ;; esac
src=$BASHY_HOME/src/${STUB_LAYOUT:-github.com/qiangli/bashy}/.git/refs/heads
mkdir -p "$src"
[ -n "${STUB_STALE_SRC:-}" ] && [ -s "$src/pristine" ] || echo "$c" >"$src/pristine"
d=$HOME/.local/bin
mkdir -p "$d"
cat >"$d/bashy" <<IN
#!/bin/sh
case "\$1:\$2" in
git:-C) case "\$4" in
    checkout) test "\$5:\$6" = "--detach:$c" && touch "\$3/.git/detached" ;;
    rev-parse) if [ -f "\$3/.git/detached" ] && [ -n "\${STUB_STALE_DETACHED:-}" ]; then echo stale; else cat "\$3/.git/refs/heads/pristine"; fi ;;
    *) exit 1 ;;
    esac ;;
src:status) echo "state: pristine"; echo "pristine: $c" ;;
src:path) [ -z "\${STUB_LAYOUT:-}" ] || exit 1; echo "\$HOME/.bashy/src/github.com/qiangli/bashy" ;;
src:fetch|self:refresh-src) exit 0 ;;
--version:) echo "bashy, GNU Bash 5.3 compatible, version 5.3.0(1)-bashy-${v%-dev} ($c)" ;;
*) [ "\${STUB_BREAK:-}" = "$v" ] && { echo "go: go.mod file not found" >&2; exit 1; }; echo "probe ok" ;;
esac
IN
chmod +x "$d/bashy"
EOF
out=$(expect_ok sh "$lane" --upgrade v1.0.0-rc.41:v1.0.0-rc.42-dev --installer "$tmp/installer.sh")
printf '%s\n' "$out" | grep -q 'upgrade QA passed (v1.0.0-rc.41 -> v1.0.0-rc.42-dev)' ||
    { echo "upgrade step must pass when the probe works after both installs"; printf '%s\n' "$out"; exit 1; }
out=$(STUB_BREAK=v1.0.0-rc.42-dev expect_fail sh "$lane" --upgrade v1.0.0-rc.41:v1.0.0-rc.42-dev --installer "$tmp/installer.sh")
printf '%s\n' "$out" | grep -q "failed after installing v1.0.0-rc.42-dev" ||
    { echo "upgrade step must fail when the probe breaks after the upgrade"; printf '%s\n' "$out"; exit 1; }
out=$(STUB_STALE_SRC=1 expect_fail sh "$lane" --upgrade v1.0.0-rc.41:v1.0.0-rc.42-dev --installer "$tmp/installer.sh")
printf '%s\n' "$out" | grep -q "source checkout at 4141414141414141414141414141414141414141, installed release at 4242424242424242424242424242424242424242" ||
    { echo "upgrade step must fail when the source checkout stays at the previous release"; printf '%s\n' "$out"; exit 1; }
expect_fail sh "$lane" --upgrade v1.0.0-rc.41 --installer "$tmp/installer.sh" >/dev/null

# Native Windows installer interface, with a legacy checkout and no src path.
cat >"$tmp/powershell.exe" <<'EOF'
#!/bin/sh
test "$5" = -File && test "$7" = -Version && test "$9" = -Dir || exit 1
sh "$6" --version "$8" && cp "${10}/bashy" "${10}/bashy.exe"
EOF
chmod +x "$tmp/powershell.exe"
out=$(PATH="$tmp:$PATH" QA_OS=windows STUB_LAYOUT=bashy expect_ok sh "$lane" --upgrade v1.0.0-rc.41:v1.0.0-rc.42-dev --installer "$tmp/installer.sh")
printf '%s\n' "$out" | grep -q 'upgrade (detached): install v1.0.0-rc.42-dev' || exit 1
out=$(PATH="$tmp:$PATH" QA_OS=windows STUB_LAYOUT=bashy STUB_STALE_DETACHED=1 expect_fail sh "$lane" --upgrade v1.0.0-rc.41:v1.0.0-rc.42-dev --installer "$tmp/installer.sh")
printf '%s\n' "$out" | grep -q 'source checkout at stale' || exit 1

echo 'test-release-qa-lane: PASS'
