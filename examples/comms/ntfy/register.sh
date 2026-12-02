#!/usr/bin/env bash
set -euo pipefail
export BASHY_HINTS=off

native_path() {
  local p=${1//\\//} drive
  if [[ ${OS:-} == Windows_NT ]] || [[ $(uname -s 2>/dev/null || true) =~ ^(MINGW|MSYS|CYGWIN|Windows|.*_NT) ]]; then
    if [[ $p =~ ^/([a-zA-Z])/(.*)$ ]]; then
      drive=${BASH_REMATCH[1]}
      p="${drive^^}:/${BASH_REMATCH[2]}"
    fi
  fi
  printf '%s\n' "$p"
}

src_path=$(native_path "${BASH_SOURCE[0]}")
here=$(native_path "$(cd "$(dirname "$src_path")" && pwd)")
script_path="$here/ntfy.bsh"
runner=$(native_path "${BASHY_BIN:-bashy}")

force=0
name=ntfy
while (( $# )); do
  case $1 in
    --force) force=1; shift ;;
    -*) echo "Usage: register.sh [NAME] [--force]" >&2; exit 2 ;;
    *) name=$1; shift ;;
  esac
done

# Preserve existing third-party registrations under the same name unless --force is given.
if existing=$("$runner" commands show "$name" --json 2>/dev/null); then
  current_target=$(printf '%s\n' "$existing" | "$runner" -c 'jq -r ".exec[2] // empty"' 2>/dev/null || true)
  current_target=${current_target%$'\r'}
  if [[ -n $current_target ]]; then
    current_target=$(native_path "$current_target")
  fi
  if [[ $current_target != "$script_path" && $force != 1 ]]; then
    echo "register.sh: '$name' already has a registration; pass --force to replace it."
    exit 0
  fi
fi

guide=$("$runner" --bashsharp "$script_path" --skill)
"$runner" commands add "$name" --force \
  --set "exec.0=$runner" --set exec.1=--bashsharp --set "exec.2=$script_path" \
  --set synopsis='Two-way ntfy phone push route for bell alerts and quick actions' \
  --set "long=$guide" --set group=platform \
  --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net

tmp=$(native_path "$(mktemp -d)")
trap 'rm -rf "$tmp"' EXIT
printf '%s\n' "$guide" > "$tmp/SKILL.md"
"$runner" --bashsharp "$script_path" --contract > "$tmp/skill.dhnt"
"$runner" skill add "$tmp" --force

echo "Registered $name command and skill from $script_path."
