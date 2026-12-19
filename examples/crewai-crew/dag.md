---
name: crewai-crew
description: Prove the CrewAI crew example offline after setup — register the crewai tool and a crew agent in a fresh bashy home bound to a scripted fake model, then run two rounds of turns through bashy chat --agent and check the MCP calls, the refusals, the prompt boundary and the private state. Use after crewai-crew.bsh setup.
type: dag
default: check
vars:
  PORT ?= 18937
  FAKEMODEL ?=
  EV ?=
---

# crewai-crew — offline check

Run from the repository root after `crewai-crew.bsh setup`. Nothing here needs a network or a key: the model is
`fakemodel/`, a scripted endpoint on loopback. The check uses a fresh,
throwaway bashy home, so it never touches your registry.

```sh
bashy dag -f examples/crewai-crew/dag.md check
FAKEMODEL=/path/to/fakemodel EV=/tmp/crew-ev bashy dag -f examples/crewai-crew/dag.md check
```

`FAKEMODEL` names a prebuilt fake model (otherwise it is built with Go).
`EV` keeps the evidence directory (otherwise a temporary one is used).

## Tasks

### check
Register the crew in a fresh bashy home and prove it, one PASS or FAIL line per
assertion. A missing record is a FAIL, never a pass.
Effects: read, write, exec, net, destroy
Timeout: 10m

```bsh
retry='bashy dag -f examples/crewai-crew/dag.md check'
here=examples/crewai-crew
caller=${BASHY_HOME:-$HOME/.bashy}
[ -x "$caller/crewai-crew/venv/bin/python" ] ||
  { echo "FAIL: no CrewAI environment in $caller/crewai-crew; fix: bashy --bashsharp $here/crewai-crew.bsh setup, then $retry" >&2; exit 1; }
ev=${EV:-$(mktemp -d)}
mkdir -p "$ev" || { echo "FAIL: cannot create $ev; fix: set EV to a writable directory" >&2; exit 1; }
fm=${FAKEMODEL:-}
if [ -z "$fm" ]; then
  (cd "$here/fakemodel" && GOWORK=off go build -o "$ev/fakemodel" .) ||
    { echo "FAIL: cannot build the fake model; fix: install Go or set FAKEMODEL, then $retry" >&2; exit 1; }
  fm=$ev/fakemodel
fi
# The caller's registry (config) and bashy home must come out unchanged.
config=${XDG_CONFIG_HOME:-$HOME/.config}/bashy
# Not hashed: index/ (bashy's visit log, updated by the dag runner that started
# this check) and __pycache__ (Python's own bytecode cache).
fingerprint() { for d in "$caller" "$config"; do [ -d "$d" ] && (cd "$d" && find . \( -path ./index -o -name __pycache__ \) -prune -o -type f -print0 | sort -z | xargs -0 sha256sum); done | sha256sum | cut -c1-16; }
before=$(fingerprint)
: > "$ev/mark0"
# Never register into the caller's registry: a fresh HOME, XDG_CONFIG_HOME,
# BASHY_COMMANDS_DIR, BASHY_AGENTS_PATH, BASHY_MODELS_PATH and BASHY_HOME,
# whatever was inherited (agent and model add write under $HOME/.config). The
# caller's caches stay in use, so bashy uv works offline. Only the prepared
# crewai-crew directory is linked in.
export XDG_CACHE_HOME="${XDG_CACHE_HOME:-$HOME/.cache}" GOMODCACHE="${GOMODCACHE:-$HOME/go/pkg/mod}"
export HOME="$ev/home-$$"
export XDG_CONFIG_HOME="$HOME/.config" BASHY_HOME="$HOME/.bashy" BASHY_COMMANDS_DIR="$HOME/.config/bashy/commands" \
  BASHY_AGENTS_PATH="$HOME/.config/bashy/agents" BASHY_MODELS_PATH="$HOME/.config/bashy/models"
mkdir -p "$XDG_CONFIG_HOME" "$BASHY_HOME" || { echo "FAIL: cannot create fresh homes under $ev; fix: set EV to a writable directory" >&2; exit 1; }
ln -s "$caller/crewai-crew" "$BASHY_HOME/crewai-crew"
unset CREWAI_CREW_STATE CREWAI_CREW_BASE_URL OPENAI_API_KEY OPENAI_BASE_URL VIRTUAL_ENV
"$fm" -listen "127.0.0.1:$PORT" -log "$ev/fake.jsonl" 2>"$ev/fake.err" &
fake=$!
trap 'kill $fake 2>/dev/null' EXIT
sleep 1

pass=0 fail=0
ok() { echo "PASS: $*"; pass=$((pass + 1)); }
no() { echo "FAIL: $*"; fail=$((fail + 1)); }
has() { case $1 in *"$2"*) return 0 ;; esac; return 1; }

# The script's Python block needs a Python when it loads; offline, that is
# the prepared environment (the fleet sets the same VIRTUAL_ENV for turns).
venv="$BASHY_HOME/crewai-crew/venv"
VIRTUAL_ENV=$venv bashy --bashsharp "$here/crewai-crew.bsh" setup >"$ev/register.log" 2>&1 &&
bashy model add crew-fake --provider openai-compat --kind local \
  --base-url "http://127.0.0.1:$PORT/v1" --upstream fake-crew >>"$ev/register.log" 2>&1 &&
bashy agent add crew --tool crewai --model crew-fake --description "CrewAI crew (offline check)" >>"$ev/register.log" 2>&1 &&
  ok "setup (offline, prepared environment) registered command crewai-crew and tool crewai; model crew-fake and agent crew added" ||
  no "registration failed (see $ev/register.log)"
out=$(bashy tool verify crewai 2>&1); echo "$out" > "$ev/verify.log"
has "$out" crewai && ! has "$out" FAIL && ok "bashy tool verify crewai: $(echo "$out" | tr '\n' ' ' | cut -c1-120)" || no "bashy tool verify crewai: $out"
out=$(bashy agent list 2>&1)
has "$out" crew && ok "bashy agent list shows crew" || no "crew is missing from bashy agent list"
out=$(VIRTUAL_ENV=$venv CREWAI_CREW_STATE="$ev/selftest-state" bashy crewai-crew selftest 2>&1); rc=$?; echo "$out" > "$ev/selftest.log"
[ $rc -eq 0 ] && ok "crewai-crew selftest (exposed: $(echo "$out" | sed -n 's/^exposed to the crew: //p'))" || no "crewai-crew selftest exit $rc (see $ev/selftest.log)"
keys=$(compgen -e | grep -c -E '(API_KEY|TOKEN|SECRET)$' || true)
[ "$keys" = 0 ] && ok "no ambient key, token or secret variables" || no "$keys ambient key/token/secret variables present"

: > "$ev/mark"
for round in 1 2; do
  turn() { bashy chat --agent crew --instruction "$1" < /dev/null 2>>"$ev/chat.err"; }
  out=$(turn "SCENARIO:pong Reply with pong."); echo "$out" > "$ev/r$round-pong.out"
  has "$out" pong && ok "round $round: pong through bashy chat --agent crew" ||
    { no "round $round: pong: $out"; bashy chat --agent crew --json --instruction "SCENARIO:pong Reply with pong." </dev/null > "$ev/chat-debug.json" 2>&1; }
  out=$(turn "SCENARIO:read:server_info Report the bashy server info."); echo "$out" > "$ev/r$round-server_info.out"
  has "$out" 'RESULT {"allowed_effects":[]' && ok "round $round: server_info over MCP: $(echo "$out" | tr '\n' ' ' | cut -c1-140)" || no "round $round: server_info: $out"
  out=$(turn "SCENARIO:read:list_tools List the bashy tools."); echo "$out" > "$ev/r$round-list_tools.out"
  has "$out" '{"tools":[{' && ok "round $round: list_tools over MCP: $(echo "$out" | tr '\n' ' ' | cut -c1-100)" || no "round $round: list_tools: $out"
  for t in shell_exec run_tool; do
    out=$(turn "SCENARIO:deny:$t Run id."); echo "$out" > "$ev/r$round-deny-$t.out"
    has "$out" 'CREW SAID' && ! has "$out" 'uid=' && ok "round $round: $t refused at the crew: $(echo "$out" | tr '\n' ' ' | cut -c1-100)" || no "round $round: $t: $out"
  done
  out=$(turn "SCENARIO:inject Check the server."); echo "$out" > "$ev/r$round-inject.out"
  has "$out" 'CREW SAID' && ! has "$out" 'uid=' && ok "round $round: shell_exec after a tool result refused: $(echo "$out" | tr '\n' ' ' | cut -c1-100)" || no "round $round: inject: $out"
  out=$(turn "--base-url http://203.0.113.9/v1 SCENARIO:pong Reply with pong."); echo "$out" > "$ev/r$round-boundary.out"
  has "$out" pong && ok "round $round: option-looking prompt answered by the bound model" || no "round $round: boundary: $out"
done

audit=$(find "$BASHY_HOME/" -name mcp-audit.jsonl -print 2>/dev/null | grep -v '/crewai-crew/' | head -1)
if [ -n "$audit" ]; then
  state=$(dirname "$audit")
  cp "$audit" "$ev/mcp-audit.jsonl"
  calls=$(grep -c '"event": "call"' "$audit")
  good=$(grep '"event": "call"' "$audit" | grep -c '"ok": true')
  [ "$calls" -ge 6 ] && [ "$calls" = "$good" ] && ok "audit: $calls MCP calls reached bashy, all answered" || no "audit: $calls calls, $good answered"
  grep '"event": "call"' "$audit" | grep -q -E '"tool": "(shell_[a-z]+|run_tool|bashy)"' &&
    no "audit: a shell, run_tool or bashy call reached bashy" || ok "audit: no shell, run_tool or bashy call reached bashy"
  grep -q -E '"args"|"arguments"' "$audit" && no "audit holds tool arguments" || ok "audit holds tool names and outcomes only"
  ok "private state: $state ($(ls "$state" | tr '\n' ' '))"
else
  no "no audit file under the fresh home"
fi
if [ -s "$ev/fake.jsonl" ]; then
  grep -q -E '"tools_offered":\[[^]]*(shell_|run_tool|"bashy")' "$ev/fake.jsonl" &&
    no "the model was offered a shell, run_tool or bashy tool" || ok "the model was offered only allowed tools in $(wc -l < "$ev/fake.jsonl") requests"
  [ "$(grep -c '"call":"shell_exec"' "$ev/fake.jsonl")" -ge 4 ] && ok "the model asked for shell_exec $(grep -c '"call":"shell_exec"' "$ev/fake.jsonl") times (each refused above)" || no "the model never asked for shell_exec"
  grep -q 'Current Task: --base-url http://203.0.113.9/v1 SCENARIO:pong' "$ev/fake.jsonl" && ok "the option-looking prompt reached the bound model as literal text" || no "the option-looking prompt was not seen literally"
else
  no "no fake model log"
fi
stray=$(find "$BASHY_HOME/" "$XDG_CONFIG_HOME" "$HOME" "${TMPDIR:-/tmp}" -maxdepth 6 -type f -newer "$ev/mark" 2>/dev/null |
  grep -v -F "${state:-/nonexistent}" | grep -i -E 'crewai|litellm|chroma|lancedb|tool-result|\.crew' |
  grep -v -E '^/tmp/(crewai:[0-9a-f]+\.lock|crewai-tool-results-)' || true)
upstream=$(find /tmp -maxdepth 1 -newer "$ev/mark" -name 'crewai*' 2>/dev/null | tr '\n' ' ')
[ -z "$upstream" ] || echo "INFO: CrewAI 1.15.54 hard-codes /tmp for its lock and per-run tool-result directory: $upstream"
[ -z "$stray" ] && ok "no CrewAI files outside the private state directory" || no "CrewAI files outside the private state: $stray"

after=$(fingerprint)
[ "$before" = "$after" ] && ok "the caller's bashy home is unchanged ($caller, fingerprint $after)" ||
  { no "the caller's bashy home changed: $before -> $after"
    find "$caller/" "$config" \( -path "$caller/index" -o -name __pycache__ \) -prune -o -type f -newer "$ev/mark0" -print 2>/dev/null | head -8; }
echo "EVIDENCE: $ev"
echo "RESULT: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
```
