---
name: starter-gate-e2e
description: Judge a pinned starter through circle chat, director dispatch and owner approval.
type: dag
default: native
---

## Tasks

### native
Run native preflight: build, pinned starter, circle setup, base and before-change contracts, director configuration, chat delivery, vacant-steward refusal, and starter isolation. Evidence explicitly lists seated workflow cases and all four mutations as NOT_RUN. A native PASS is not full workflow acceptance.
Effects: read, write, exec, net
Band: none

```bash
STARTER_GATE_MODE=native "$BASHY" go test ./tests/starter-gate-e2e -run '^Test(Gate|StarterNamesStayInData)$' -count=1 -v -timeout=40m
```

### native-members
Run the member journey in private native homes with local stand-ins. Optional STARTER_GATE_EVIDENCE retains the named verdicts.
Effects: read, write, exec, net
Band: none

```bash
STARTER_GATE_MEMBERS=1 STARTER_GATE_MODE=native BASHY_OFFLINE=1 GOPROXY=off "$BASHY" go test ./tests/starter-gate-e2e -run '^TestGate$' -count=1 -v -timeout=15m
```

### seated
Run one full workflow in an isolated OS scope. The container launcher runs this target in a fresh container for each of the seven established workflows and each recipe row/negative, then validates their evidence. This lane requires live steward setup and the production steward identity handoff; it must not be replaced by native preflight evidence.
Effects: read, write, exec, net
Band: none

```bash
STARTER_GATE_MODE=seated "$BASHY" go test ./tests/starter-gate-e2e -run '^Test(Gate|StarterNamesStayInData)$' -count=1 -v -timeout=40m
```

### preflight
Check that the umbrella workspace, sibling checkouts, and STARTER_GATE_EVIDENCE path needed by `container` are ready before launching containers.
Effects: read, exec
Band: none

```bash
set -eu
fail=0
if [ -z "${STARTER_GATE_EVIDENCE:-}" ]; then
  echo "FAIL: STARTER_GATE_EVIDENCE is unset; fix: set it to a fresh absolute file prefix whose parent directory is writable by the container user (e.g. mkdir -p /var/tmp/ev && chmod 0777 /var/tmp/ev && STARTER_GATE_EVIDENCE=/var/tmp/ev/all)" >&2
  fail=1
elif [ -e "$STARTER_GATE_EVIDENCE" ]; then
  echo "FAIL: STARTER_GATE_EVIDENCE=$STARTER_GATE_EVIDENCE already exists; fix: choose a fresh path that does not exist yet" >&2
  fail=1
fi
gowork=$(go env GOWORK 2>/dev/null || true)
if [ -z "$gowork" ] || [ "$gowork" = "off" ] || [ ! -f "$gowork" ]; then
  echo "FAIL: umbrella go.work is not active (GOWORK=${gowork:-empty}); fix: run from a complete umbrella checkout or set GOWORK=/path/to/umbrella/go.work" >&2
  fail=1
fi
root=$(cd .. && pwd)
for sib in yoke bash coreutils outpost agent-bench; do
  if [ ! -d "$root/$sib" ]; then
    echo "FAIL: sibling directory $root/$sib is missing; fix: run from a complete umbrella clone containing $sib" >&2
    fail=1
  fi
done
if [ ! -d "$root/agent-bench/packs" ] || ! find "$root/agent-bench/packs" -mindepth 2 -maxdepth 2 -name seats.yaml | grep -q .; then
  echo "FAIL: no agent-bench/packs/<pack>/seats.yaml found under $root; fix: check out the agent-bench sibling repo" >&2
  fail=1
fi
for repo in bashy yoke bash coreutils outpost; do
  if [ -d "$root/$repo" ] && ! git -C "$root/$repo" rev-parse --git-dir >/dev/null 2>&1; then
    echo "FAIL: $root/$repo is not a git repository (required by sourceGit); fix: use a git clone rather than a bare archive" >&2
    fail=1
  fi
done
if [ "$fail" -ne 0 ]; then
  echo "starter-gate-e2e preflight FAILED" >&2
  exit 1
fi
echo "ok: starter-gate-e2e preflight PASS"
```

### container
Build from the locked Bashy base and run the seated DAG with Podman through Bashy OCI. Evidence is mounted to the host. Run on the Linux gate host with a complete umbrella clone and provisioned network access for tools and dependencies. Native preflight evidence is refused.
Requires: preflight
Effects: read, write, exec, net
Band: none

```bash
"$BASHY" go run ./tests/starter-gate-e2e/container
```

### native-published
Exercise signed releases, independent records and consultations using only local stand-ins.
Effects: read, write, exec, net
Band: none

```bash
STARTER_GATE_RECIPE=published STARTER_GATE_MODE=native BASHY_OFFLINE=1 GOPROXY=off "$BASHY" go test ./tests/starter-gate-e2e -run '^TestGate$' -count=1 -v -timeout=20m
```
