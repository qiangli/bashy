---
name: starter-gate-e2e
description: Judge a pinned starter through circle chat, director dispatch and owner approval.
type: dag
default: native
---

## Tasks

### native
Run the native gate, four failing workflow mutations, and the starter isolation test.
Effects: read, write, exec, net
Band: none

```bash
STARTER_GATE_MODE=native "$BASHY" go test ./tests/starter-gate-e2e -run '^Test(Gate|Negatives|StarterNamesStayInData)$' -count=1 -v -timeout=40m
```

### container
Build from the locked Bashy base and run the same native DAG with Podman through Bashy OCI. Evidence is mounted to the host. Run on the Linux gate host with a complete umbrella clone and provisioned network access for tools and dependencies.
Effects: read, write, exec, net
Band: none

```bash
"$BASHY" go run ./tests/starter-gate-e2e/container
```
