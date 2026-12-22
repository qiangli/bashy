#!/usr/bin/env bash
# Register `bashy paypal` (Sprint 926 S3) and its skill. Writes declare
# spend: each is one item the owner approves before it is sent.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
runner=${BASHY_BIN:-bashy}
chmod +x "$here/paypal.bsh"
guide=$("$runner" --bashsharp "$here/paypal.bsh" --skill)
"$runner" commands add paypal --force \
  --set "exec.0=$runner" --set exec.1=--bashsharp --set "exec.2=$here/paypal.bsh" \
  --set synopsis='PayPal payouts from the owner account: pay a contributor once per approval, read a payout status' \
  --set "long=$guide" --set group=platform \
  --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net --set effects.4=spend
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
printf '%s\n' "$guide" > "$tmp/SKILL.md"
"$runner" skill add "$tmp" --force
echo 'Registered the paypal command and skill.'
