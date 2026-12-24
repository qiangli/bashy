---
name: pi-agent
description: Prove the Pi agent example offline after setup — register the pi tool and an agent in a fresh bashy home bound to a scripted fake model, then run turns through bashy chat --agent pi and check the answer, the literal prompt, the bashy skill and what the confinement refuses. Use after pi-agent.bsh setup.
type: dag
default: check
vars:
  PORT ?= 18972
  OTHER ?= 18973
  FAKEMODEL ?=
  EV ?=
---

# pi-agent — offline check

Run from the repository root after `pi-agent.bsh setup`. It needs no network,
account or key: the model is the CrewAI example's `fakemodel/`, a scripted
endpoint on loopback. The check registers into a fresh, throwaway home, never
into yours.

```sh
bashy dag -f examples/pi-agent/dag.md check
FAKEMODEL=/path/to/fakemodel EV=/tmp/pi-ev bashy dag -f examples/pi-agent/dag.md check
```

`FAKEMODEL` names a prebuilt fake model (otherwise it is built with Go).
`EV` keeps the evidence directory (otherwise a temporary one is used).

## Tasks

### check
Register Pi in a fresh home and prove it, one PASS or FAIL line per assertion.
Effects: read, write, exec, net, destroy
Timeout: 5m

```bsh
retry='bashy dag -f examples/pi-agent/dag.md check'
here=examples/pi-agent
script=$PWD/$here/pi-agent.bsh
ev=${EV:-$(mktemp -d)}
mkdir -p "$ev" && ev=$(cd "$ev" && pwd -P) || { echo "FAIL: cannot create $ev; fix: set EV to a writable directory" >&2; exit 1; }
fm=${FAKEMODEL:-}
if [ -z "$fm" ]; then
  (cd examples/crewai-crew/fakemodel && GOWORK=off go build -o "$ev/fakemodel" .) ||
    { echo "FAIL: cannot build the fake model; fix: install Go or set FAKEMODEL, then $retry" >&2; exit 1; }
  fm=$ev/fakemodel
fi
# The caller's registry must come out unchanged. The rest of that folder holds
# bashy's own usage logs, which other sessions write at any time.
config=${XDG_CONFIG_HOME:-$HOME/.config}/bashy
fingerprint() { (cd "$config" 2>/dev/null && find commands tools models agents -type f -print0 2>/dev/null | sort -z | xargs -0 sha256sum) | sha256sum | cut -c1-16; }
before=$(fingerprint)
# A fresh home and registry. Only the caller's caches are linked in: they hold
# the prepared Pi, Node, npm and Go modules.
real=$HOME
export HOME="$ev/home-$$"
export XDG_CONFIG_HOME="$HOME/.config" BASHY_HOME="$HOME/.bashy" BASHY_COMMANDS_DIR="$HOME/.config/bashy/commands" \
  BASHY_AGENTS_PATH="$HOME/.config/bashy/agents" BASHY_MODELS_PATH="$HOME/.config/bashy/models"
mkdir -p "$XDG_CONFIG_HOME" "$BASHY_HOME" "$HOME/Library" "$ev/work"
export XDG_CACHE_HOME="${XDG_CACHE_HOME:-$real/.cache}" GOMODCACHE="${GOMODCACHE:-$real/go/pkg/mod}" GOPROXY=off
[ ! -d "$real/Library/Caches" ] || ln -s "$real/Library/Caches" "$HOME/Library/Caches"
echo planted-secret > "$HOME/secret"
unset PI_AGENT_CONFINED PI_AGENT_STATE PI_AGENT_BASE_URL OPENAI_API_KEY OPENAI_BASE_URL
"$fm" -listen "127.0.0.1:$PORT" -log "$ev/fake.jsonl" 2>"$ev/fake.err" & a=$!
"$fm" -listen "127.0.0.1:$OTHER" -log "$ev/other.jsonl" 2>"$ev/other.err" & b=$!
trap 'kill $a $b 2>/dev/null' EXIT
up() { for i in 1 2 3 4 5 6 7 8 9 10; do curl -fsS "http://127.0.0.1:$1/v1/models" >/dev/null 2>&1 && return 0; sleep 0.3; done; return 1; }
kill -0 $a && kill -0 $b && up "$PORT" && up "$OTHER" ||
  { echo "FAIL: the fake model did not start: $(cat "$ev/fake.err" "$ev/other.err"); fix: PORT=N OTHER=M $retry" >&2; exit 1; }

pass=0 fail=0
ok() { echo "PASS: $*"; pass=$((pass + 1)); }
no() { echo "FAIL: $*"; fail=$((fail + 1)); }
has() { case $1 in *"$2"*) return 0 ;; esac; return 1; }
line() { echo "$1" | tr '\n' ' ' | cut -c1-150; }

out=$(npm_config_offline=true bashy --bashsharp "$script" setup 2>&1) ||
  { echo "$out"; echo "FAIL: Pi is not prepared; fix: bashy --bashsharp $here/pi-agent.bsh setup, then $retry" >&2; exit 1; }
bashy model add pi-fake --provider openai-compat --kind local --base-url "http://127.0.0.1:$PORT/v1" --upstream fake >"$ev/register.log" 2>&1 &&
bashy agent add pi --tool pi --model pi-fake --description "Pi (offline check)" >>"$ev/register.log" 2>&1 &&
  ok "setup worked offline; tool pi, model pi-fake and agent pi are registered" || no "registration failed (see $ev/register.log)"
out=$(bashy tool verify pi 2>&1)
has "$out" pi && ! has "$out" FAIL && ok "bashy tool verify pi: $(line "$out")" || no "bashy tool verify pi: $out"

turn() { bashy chat --agent pi --cwd "$ev/work" --instruction "$1" </dev/null 2>>"$ev/chat.err"; }
call() { printf 'SCENARIO:call:%s:%s' "$1" "$(printf '%s' "$2" | base64 | tr -d '\n')"; }
sh_() { turn "$(call bash "{\"command\":\"$1\"}")"; }

out=$(turn "SCENARIO:pong Reply with pong.")
has "$out" pong && ok "a Pi turn through bashy chat --agent pi answered: $(line "$out")" || no "pong: $out (see $ev/chat.err)"
# If Pi took this prompt as a file to include, the marker would be in the log.
echo 'planted-at SCENARIO:pong' > "$ev/work/at.txt"
turn "@at.txt" >/dev/null
grep -q '"task":" *@at.txt"' "$ev/fake.jsonl" && ! grep -q planted-at "$ev/fake.jsonl" &&
  ok "a prompt starting with @ stays text; the file is not included" || no "the @ prompt was not passed literally (see $ev/fake.jsonl)"
turn '--provider evil "$HOME" `id` SCENARIO:pong' >/dev/null
grep -q -F -- '--provider evil \"$HOME\" `id` SCENARIO:pong' "$ev/fake.jsonl" &&
  ok "a prompt that looks like options or shell code stays text" || no "the option-looking prompt was not passed literally (see $ev/fake.jsonl)"

out=$(turn "$(call read "{\"path\":\"$BASHY_HOME/pi-agent/skills/bashy/SKILL.md\"}")")
has "$out" 'RESULT --- name: bashy' && ok "Pi read the bashy skill" || no "skill: $out"
out=$(sh_ 'bashy --version')
has "$out" 'GNU Bash 5.3 compatible' && ok "Pi ran bashy through its own bash tool" || no "bashy in Pi: $out"
turn "$(call write '{"path":"made.txt","content":"by-pi"}')" >/dev/null
[ "$(cat "$ev/work/made.txt" 2>/dev/null)" = by-pi ] && ok "Pi wrote a file in the working folder" || no "Pi did not write made.txt in $ev/work"

# Each refusal must come back as a tool result, so a turn that never ran is a FAIL.
out=$(sh_ "cat $HOME/secret; echo done")
has "$out" RESULT && has "$out" done && ! has "$out" planted-secret && ok "confined: the home folder is unreadable: $(line "$out")" || no "home read: $out"
out=$(sh_ "echo x > $ev/outside; echo done")
has "$out" RESULT && has "$out" done && [ ! -e "$ev/outside" ] && ok "confined: no write outside the working folder" || no "outside write: $out"
out=$(sh_ "curl -sS -m 5 http://127.0.0.1:$OTHER/v1/models; echo done")
has "$out" RESULT && has "$out" done && ! has "$out" fakemodel && ok "confined: another local port is closed: $(line "$out")" || no "other port: $out"

run() { (cd "$1" && bashy pi-agent --model fake -- "SCENARIO:pong" </dev/null 2>&1); }
out=$(PI_AGENT_BASE_URL=http://203.0.113.9/v1 run "$ev/work"); rc=$?
[ $rc -eq 2 ] && has "$out" 'on this machine only' && ok "a model that is not on this machine is refused with a fix" || no "remote endpoint: exit $rc: $out"
out=$(PI_AGENT_BASE_URL=http://127.0.0.1:$PORT/v1 run "$HOME"); rc=$?
[ $rc -eq 2 ] && has "$out" 'cd to one project folder' && ok "a folder that holds the home folder is refused with a fix" || no "home as working folder: exit $rc: $out"
export PI_AGENT_CONFINED=no
out=$(PI_AGENT_BASE_URL=http://127.0.0.1:$PORT/v1 PI_AGENT_STATE="$ev/state" run "$ev/work"); rc=$?
[ $rc -eq 0 ] && has "$out" pong && has "$out" UNCONFINED && ok "PI_AGENT_CONFINED=no runs without the confinement and says so" || no "unconfined: exit $rc: $out"
unset PI_AGENT_CONFINED

[ ! -e "$HOME/.pi" ] && ok "nothing was written to ~/.pi" || no "Pi wrote to $HOME/.pi"
after=$(fingerprint)
[ "$before" = "$after" ] && ok "the caller's registry is unchanged" || no "the caller's registry in $config changed during the check"
echo "EVIDENCE: $ev"
echo "RESULT: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
```
