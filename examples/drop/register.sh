#!/usr/bin/env bash
set -euo pipefail
export BASHY_HINTS=off
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
runner=${BASHY_BIN:-bashy}
guide=$("$runner" --bashsharp "$here/drop.bsh" --skill)
"$runner" commands add drop --force \
  --set "exec.0=$runner" --set exec.1=--bashsharp --set "exec.2=$here/drop.bsh" \
  --set synopsis='LAN file transfer: serve a folder behind a token URL; send, get and list from another machine or a browser' \
  --set "long=$guide" --set group=platform \
  --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net \
  --set args.positionals.0.name=action \
  --set args.positionals.0.enum.0=serve --set args.positionals.0.enum.1=send \
  --set args.positionals.0.enum.2=get --set args.positionals.0.enum.3=list \
  --set args.positionals.0.enum.4=stop --set args.positionals.0.enum.5=test
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
printf '%s\n' "$guide" > "$tmp/SKILL.md"
"$runner" skill add "$tmp" --force
echo 'Registered drop: one Bash# body, command and executable skill.'
