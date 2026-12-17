#!/bin/sh
set -eu

here=${0%/*}/..
check='sh examples/on-call-elf/checks/policy.sh'
fail() { printf 'policy check: %s\n' "$*" >&2; exit 1; }

work=$(mktemp -d "${TMPDIR:-/tmp}/elf-policy.XXXXXX" 2>/dev/null) ||
  fail "Cannot create a temporary folder. Run TMPDIR=. $check."
trap 'rm -- "$work/policy.yaml" "$work/error" 2>/dev/null || true; rmdir -- "$work"' EXIT
policy() { bashy --bashsharp "$here/policy.bsh" "$@"; }

match() {
  fixture=$1
  shift
  policy "$@" > "$work/policy.yaml" || fail "Policy generation failed. Run $check."
  diff -u "$here/testdata/$fixture" "$work/policy.yaml" ||
    fail "Policy differs from $fixture. Inspect it with bashy --bashsharp examples/on-call-elf/policy.bsh $*."
}
match policy.default.yaml
match policy.restart-approved.yaml --approved elf-restart
match policy.steward.yaml --binary /usr/bin/curl --read-only /app --read-only /opt --read-only /home/node

status=0
policy --approved elf-wipe > "$work/policy.yaml" 2> "$work/error" || status=$?
inspect='bashy --bashsharp examples/on-call-elf/policy.bsh --approved elf-wipe'
[ "$status" -eq 2 ] || fail "Wipe approval exited $status instead of 2. Run $inspect."
[ ! -s "$work/policy.yaml" ] || fail "Wipe approval wrote policy text. Run $inspect."
grep -q 'elf-wipe.*destroy' "$work/error" || fail "Wipe approval gave no reason. Run $inspect."
printf '%s\n' 'PASS default policy, approved restart, steward read-only paths and blocked wipe'
