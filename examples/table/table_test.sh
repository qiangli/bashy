#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export BASHY_HOME="$tmp/home" BASHY_HINTS=off
runner=${BASHY_BIN:-bashy}

result=$("$runner" --bashsharp "$here/table.bsh" status)
[[ "$result" == *'table: not installed'* ]]
[[ "$result" == *'table: console stopped'* ]]
if "$runner" --bashsharp "$here/table.bsh" unexpected >"$tmp/usage.out" 2>&1; then
  echo 'unknown verb succeeded' >&2; exit 1
fi
grep -q 'table install|start|stop|status|update|source' "$tmp/usage.out"
if "$runner" --bashsharp "$here/table.bsh" source >"$tmp/source.out" 2>&1; then
  echo 'source succeeded without an install' >&2; exit 1
fi
(cd "$here" && GOWORK=off go test ./shape-adapter)
echo 'table command unit checks passed'

# Exercise the registered script's data dispatch with no fork, key or server.
export TABLE_URL=http://127.0.0.1:22750/table
unset TABLE_TOKEN
result=$("$runner" --bashsharp "$here/table.bsh" records set d1 T --where Status=open --set Status=done --dry-run --json)
printf '%s' "$result" | python3 -c 'import json,sys; x=json.load(sys.stdin); assert x["dryRun"] is True; assert [r["method"] for r in x["requests"]] == ["GET","PATCH"]; assert "Authorization" not in x'
if "$runner" --bashsharp "$here/table.bsh" docs list --json >"$tmp/denied.json"; then
  echo 'docs list succeeded without a local key' >&2; exit 1
fi
python3 -c 'import json,sys; assert json.load(open(sys.argv[1]))["code"] == "unauthenticated"' "$tmp/denied.json"
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s "$here" -p '*_test.py' -v
echo 'table data command checks passed'

# An installed table keeps its own adapter; update brings it to this release.
table() { "$runner" --bashsharp "$here/table.bsh" "$@"; }
pin=$(sed -n 's/^pin=//p' "$here/table.bsh")
install_with() { # an installed table whose adapter is FILE
  rm -rf "$tmp/home" "$tmp/user"
  export HOME="$tmp/user" BASHY_APPS_DIR="$tmp/home/registry/apps" BASHY_APPS_PATH=
  source=$BASHY_HOME/table/source
  mkdir -p "$HOME" "$source/shape-adapter" "$source/checks" "$BASHY_HOME/table/runtime/_build/stubs/app/server"
  cp "$here/shaped.json" "$here/contract.bsh" "$here/go.mod" "$source/"
  cp "$here/checks/table.bsh" "$source/checks/"
  cp "$here/shape-adapter/telemetry.go" "$here/shape-adapter/view.css" "$source/shape-adapter/"
  cp "$1" "$source/shape-adapter/main.go"
  echo "$pin" >"$source/.table-source-pin"
  echo community >"$source/grist-edition"
  echo built >"$BASHY_HOME/table/runtime/_build/stubs/app/server/server.js"
  "$runner" app add table --type shaped --source "$source" >/dev/null
  data=$BASHY_HOME/apps/table/requester
  mkdir -p "$data"
  echo rows >"$data/doc.grist"
}
for old in "$here"/testdata/adapter-*.go.txt; do
  install_with "$old"
  table update >"$tmp/update.out"
  test "$(wc -l <"$tmp/update.out")" -eq 1
  grep -q 'updated from this release' "$tmp/update.out"
  cmp "$here/shape-adapter/main.go" "$source/shape-adapter/main.go"
  test "$(cat "$data/doc.grist")" = rows
  table update | grep -q 'is current'
done
{ cat "$here/testdata/adapter-5d70ecda.go.txt"; echo '// ours'; } >"$tmp/ours.go"
install_with "$tmp/ours.go"
if table update >"$tmp/update.out" 2>&1; then echo 'a changed adapter was replaced' >&2; exit 1; fi
grep -q 'was changed here' "$tmp/update.out"
grep -q 'bashy table update --replace' "$tmp/update.out"
cmp "$tmp/ours.go" "$source/shape-adapter/main.go"
if test "$(uname -s)" = Linux; then
  if table start >"$tmp/start.out" 2>&1; then echo 'start ran a changed adapter' >&2; exit 1; fi
  grep -q 'bashy table update --replace' "$tmp/start.out"
fi
table update --replace --json | python3 -c 'import json,sys; assert json.load(sys.stdin)["replaced"] == ["base"]'
cmp "$here/shape-adapter/main.go" "$source/shape-adapter/main.go"
install_with "$here/shape-adapter/main.go"
table update | grep -q 'is current'
echo 'table update checks passed'
