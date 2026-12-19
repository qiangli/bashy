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
Run the member journey in private native homes with local stand-ins. Optional STARTER_GATE_EVIDENCE retains the eight verdicts.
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

### container
Build from the locked Bashy base and run the seated DAG with Podman through Bashy OCI. Evidence is mounted to the host. Run on the Linux gate host with a complete umbrella clone and provisioned network access for tools and dependencies. Native preflight evidence is refused.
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
