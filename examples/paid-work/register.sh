#!/usr/bin/env bash
# Register the paid-work command and its skill.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
runner=${BASHY_BIN:-bashy}
chmod +x "$here/paid-work.bsh"
guide=$("$runner" --bashsharp "$here/paid-work.bsh" --skill)
"$runner" commands add paid-work --force \
  --set "exec.0=$runner" --set exec.1=--bashsharp --set "exec.2=$here/paid-work.bsh" \
  --set synopsis='Run paid work on a sprint as an owner, contractor or admin' \
  --set "long=$guide" --set group=platform \
  --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net --set effects.4=spend
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
printf '%s\n' "$guide" > "$tmp/SKILL.md"
"$runner" skill add "$tmp" --force
echo 'Registered the paid-work command and skill.'
