#!/bin/sh
# Sprint 203 gate: run the agentic-boundary contract fixture on a bashy binary
# (default: the one on PATH — the INSTALLED binary) and diff stdout+stderr
# against the pinned transcript. Exit 0 = pass.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
bashy=${1:-bashy}
status=0
out=$("$bashy" --bashpp "$here/agentic-boundary.bpp" 2>&1) || status=$?
# The fixture provokes one refusal on purpose: the script must end with 126 and
# say so in its last line, which is not part of the transcript.
last=$(printf '%s\n' "$out" | tail -n 1)
case "$status:$last" in
"126:bashy: NOT COMPLETE: "*) out=$(printf '%s\n' "$out" | sed '$d') ;;
*) echo "contracts: FAIL ($bashy): a refused script ended with $status: $last" >&2; exit 1 ;;
esac
if [ "$out" = "$(cat "$here/agentic-boundary.expected")" ]; then
    echo "contracts: PASS ($bashy)"
else
    echo "contracts: FAIL ($bashy)" >&2
    printf '%s\n' "$out" | diff -u "$here/agentic-boundary.expected" - >&2 || true
    exit 1
fi
