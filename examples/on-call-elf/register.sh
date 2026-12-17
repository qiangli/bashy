#!/usr/bin/env bash
# Register the actions declared in actions.yaml.
set -euo pipefail
here=${BASH_SOURCE[0]%/*}
[[ $here != "${BASH_SOURCE[0]}" ]] || here=.
runner=${BASHY_BIN:-bashy}
. "$here/data.sh"

retry='bash examples/on-call-elf/register.sh'
fail() { printf 'register.sh: %s\n' "$*" >&2; exit 2; }

actions=$(read_actions "$here/actions.yaml" false 2>/dev/null) ||
  fail "Cannot read actions.yaml. Restore its action list and run $retry."
sites=$(read_watch "$here/watch.yaml" 2>/dev/null) ||
  fail "Cannot read watch.yaml. Restore its site list and run $retry."
IFS=$'\t' read -r site host port <<< "$sites"
[[ -n $site ]] || fail "watch.yaml has no sites. Add a site and run $retry."

# The commands target the first watched site.
script=$(cat <<'SCRIPT'
method=$1
url=$2
args=(--globoff --noproxy '*' --fail-with-body --silent --show-error --request "$method" -- "$url")
case $0 in
  elf-restart|elf-wipe)
    if [[ -n ${ELF_SITE_TOKEN_FILE:-} && -f $ELF_SITE_TOKEN_FILE ]] &&
      token=$(cat -- "$ELF_SITE_TOKEN_FILE" 2>/dev/null) && [[ -n $token && $token != *[[:cntrl:]]* ]]; then
      printf 'Authorization: Bearer %s\n' "$token" | curl --disable --header @- "${args[@]}"
    else
      printf '%s: The token file is missing, unreadable or invalid. Run ELF_SITE_TOKEN_FILE=site.token bashy %s.\n' "$0" "$0" >&2
      exit 2
    fi ;;
  *) curl --disable "${args[@]}" ;;
esac || {
  status=$?
  printf '%s: The site request failed. Check the site with bashy elf-check.\n' "$0" >&2
  exit "$status"
}
SCRIPT
)

while IFS=$'\t' read -r name method path synopsis effects; do
  [[ -n $name ]] || continue
  read -r -a tags <<< "$effects"
  effect_args=()
  for i in "${!tags[@]}"; do
    effect_args+=(--set "effects.$i=${tags[i]}")
  done
  "$runner" commands add "$name" \
    --set "exec.0=$runner" --set exec.1=-c --set "exec.2=$script" \
    --set "exec.3=$name" --set "exec.4=$method" --set "exec.5=http://$host:$port$path" \
    --set "synopsis=$synopsis" --set group=platform "${effect_args[@]}" ||
    fail "Registration failed for $name. Check it with bashy commands $name --features."
done <<< "$actions"
