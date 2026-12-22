#!/usr/bin/env bash
# Register `bashy freelancer` (Sprint 926 S2) and its skill. Writes declare
# spend: each is one item the owner approves before it is sent.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
runner=${BASHY_BIN:-bashy}
chmod +x "$here/freelancer.bsh"
guide=$("$runner" --bashsharp "$here/freelancer.bsh" --skill)
"$runner" commands add freelancer --force \
  --set "exec.0=$runner" --set exec.1=--bashsharp --set "exec.2=$here/freelancer.bsh" \
  --set synopsis='Freelancer.com client side: post a job with a budget range, read bids, award, fund and release milestones (each write approved by the owner)' \
  --set "long=$guide" --set group=platform \
  --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net --set effects.4=spend
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
printf '%s\n' "$guide" > "$tmp/SKILL.md"
"$runner" skill add "$tmp" --force
echo 'Registered the freelancer command and skill.'
