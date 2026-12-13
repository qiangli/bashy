#!/bin/sh
# Usage: sh starter.sh uptime-kuma NEW_DIRECTORY
set -eu
[ "$#" = 2 ] || { echo "Usage: $0 example new-directory" >&2; exit 2; }
case "$1" in ''|.*|*[!a-z0-9.-]*) exit 2 ;; esac
dag=$(dirname "$0")/$1/dag.md
url=$(sed -n 's|^# .*[(]https://github.com/\([A-Za-z0-9_./-]*\)/tree/\([0-9a-f]\{40\}\)[)]$|\1 \2|p' "$dag")
[ -n "$url" ] || { echo "No pinned source for $1" >&2; exit 1; }
mkdir -- "$2"
git clone --depth 1 --revision="${url##* }" -- "https://github.com/${url% *}.git" "$2"
test ! -e "$2/dag.md" && test ! -L "$2/dag.md" || exit 1
cp "$dag" "$2/dag.md"
