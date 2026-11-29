#!/usr/bin/env bash
# Self-test of the one-file shapeware form (Sprint 754 V1).
#
# hello.bsh is a whole shapeware app in one file: its spec parts are fences.
# shapeware-expand.bsh writes the standard folder layout from it. This test
# checks that the expansion is a pure function of the file and that the
# unchanged judge accepts it:
#   deterministic  two expansions are byte-identical
#   lint           conform spec check reports nothing
#   lifecycle      dag source, build, test pass in the expansion
#   contract       conform run passes every assertion
#   cert           three runs, no noisy assertion
#   mutate         every mutant is killed
#
# Usage: selftest.sh   (needs bashy, and conform or `bashy conform`, on PATH)
set -eu
here=$(cd "$(dirname "$0")" && pwd)
BASHY=${BASHY_BIN:-bashy}
if command -v conform >/dev/null 2>&1; then conform() { command conform "$@"; }
else conform() { "$BASHY" conform "$@"; }; fi
export BASHY_HINTS=off
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
fail=0
ok()  { echo "PASS $1"; }
bad() { echo "FAIL $1"; fail=1; }
"$BASHY" --bashsharp "$here/shapeware-expand.bsh" "$here/hello.bsh" "$tmp/a" >/dev/null
"$BASHY" --bashsharp "$here/shapeware-expand.bsh" "$here/hello.bsh" "$tmp/b" >/dev/null
diff -r "$tmp/a" "$tmp/b" >/dev/null && ok deterministic || bad deterministic
cd "$tmp/a"
out=$(conform spec check . 2>&1) && [ -z "$out" ] && ok lint || bad "lint: $out"
{ "$BASHY" dag -f dag.md source && "$BASHY" dag -f dag.md build && "$BASHY" dag -f dag.md test; } >"$tmp/life.log" 2>&1 && ok lifecycle || bad lifecycle
conform run CONTRACT.md --path "$PWD/.shapeware/bin" --fresh-home >"$tmp/run.log" 2>&1 && ok contract || bad contract
conform cert --contract CONTRACT.md --reference-cmd "$PWD/.shapeware/bin/hello" --candidate-cmd "$PWD/.shapeware/bin/hello" --bin hello --runs 3 --fresh-home --out "$tmp/cert.json" >/dev/null 2>&1 \
  && grep -q '"noisy": \[\]' "$tmp/cert.json" && ok cert || bad cert
conform mutate CONTRACT.md --path "$PWD/.shapeware/bin" --fresh-home >"$tmp/mutate.log" 2>&1 && ! grep -q '^SURVIVED' "$tmp/mutate.log" && ok "mutate ($(tail -1 "$tmp/mutate.log"))" || bad mutate
exit $fail
