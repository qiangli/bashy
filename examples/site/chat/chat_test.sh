#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export BASHY_HOME="$tmp/home"
export BASHY_HINTS=off
runner=${BASHY_BIN:-bashy}

result=$("$runner" --bashsharp "$here/chat.bsh" status demo)
[[ $result == *'site: demo not installed'* ]]
[[ $result == *'site: demo stopped'* ]]

if "$runner" --bashsharp "$here/chat.bsh" new --template static demo >"$tmp/template.out" 2>&1; then
  echo 'unsupported template succeeded' >&2
  exit 1
fi
grep -q -- '--template chat' "$tmp/template.out"

if "$runner" --bashsharp "$here/chat.bsh" new --template chat 'Bad Name' >"$tmp/name.out" 2>&1; then
  echo 'invalid name succeeded' >&2
  exit 1
fi
grep -q 'NAME must begin with a letter' "$tmp/name.out"

"$runner" --bashsharp "$here/chat.bsh" --help | grep -q 'OPENAI_COMPATIBLE_BASE_URL'
"$runner" --bashsharp "$here/chat.bsh" --help | grep -q 'export'

# Dispatch via site.bsh parent wrapper
result_parent=$("$runner" --bashsharp "$here/../site.bsh" status demo)
[[ $result_parent == *'site: demo not installed'* ]]

if "$runner" --bashsharp "$here/../site.bsh" export demo "$tmp/out" >"$tmp/export.out" 2>&1; then
  echo 'export uninstalled succeeded' >&2
  exit 1
fi
grep -q 'run site new --template chat demo first' "$tmp/export.out"

echo 'site command unit checks passed'

# The request check and stop, with a small stand-in for the built site.
command -v node >/dev/null && command -v npm >/dev/null || { echo 'site request checks skipped: they need node and npm'; exit 0; }
export SITE_STATE_DIR="$tmp/state" OPENAI_COMPATIBLE_BASE_URL=http://127.0.0.1:9
site() { "$runner" --bashsharp "$here/chat.bsh" "$@"; }
trap 'site stop demo >/dev/null 2>&1 || true; rm -rf "$tmp"' EXIT
port=$(node -e "const s=require('net').createServer();s.listen(0,'127.0.0.1',()=>{console.log(s.address().port);s.close()})")
source=$SITE_STATE_DIR/instances/demo/source
mkdir -p "$source/node_modules/.bin" "$source/.next"
sed -n 's/^pin=//p' "$here/chat.bsh" >"$source/.site-source-pin"
echo "$port" >"$source/.site-port"
echo built >"$source/.next/BUILD_ID"
echo '{}' >"$source/shaped.json"
cat >"$source/node_modules/.bin/next" <<'SERVER'
#!/usr/bin/env node
const s = require('http').createServer((q, r) => r.end('ok'));
s.on('upgrade', (q, k) => k.end('HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n'));
s.listen(+process.argv[process.argv.indexOf('--port') + 1], '127.0.0.1');
SERVER
chmod +x "$source/node_modules/.bin/next"

echo '{"scripts":{"start":"next start"}}' >"$source/package.json"
site start demo | grep -q "running at http://127.0.0.1:$port"
site status demo | grep -q "demo running at"
expect() { # CODE LABEL CURL-ARGS...
  local got
  got=$(curl -s -o /dev/null --max-time 5 --noproxy '*' -w '%{http_code}' "${@:3}" "http://127.0.0.1:$port/" || true)
  [[ $got == "$1" ]] || { echo "$2: got $got, want $1" >&2; exit 1; }
}
own="http://127.0.0.1:$port"
socket=(-H 'Connection: Upgrade' -H 'Upgrade: websocket' -H 'Sec-WebSocket-Version: 13' -H 'Sec-WebSocket-Key: AAAAAAAAAAAAAAAAAAAAAA==')
expect 200 'own page'
expect 200 'own page by name' -H "Host: localhost:$port"
expect 200 'own write' -H "Origin: $own" -d x
expect 200 'write from a command' -d x
expect 101 'own socket' "${socket[@]}" -H "Origin: $own"
expect 403 'another name' -H "Host: other.example:$port"
expect 403 'write from another page' -H 'Origin: https://other.example' -H 'Content-Type: text/plain' -d x
expect 403 'socket from another page' "${socket[@]}" -H 'Origin: https://other.example'
expect 403 'socket from another port' "${socket[@]}" -H 'Origin: http://127.0.0.1:1'
site stop demo | grep -q 'stopped demo'
sleep 0.5
expect 000 'after stop'
site status demo | grep -q 'demo stopped'

# A start command that does not load the check is stopped and says what to set.
echo '{"scripts":{"start":"env -u NODE_OPTIONS next start"}}' >"$source/package.json"
if site start demo >"$tmp/start.out" 2>&1; then echo 'a site without the check was started' >&2; exit 1; fi
grep -q '"start": "next start"' "$tmp/start.out"
sleep 0.5
expect 000 'after a refused start'
echo 'site request checks passed'
