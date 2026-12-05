---
name: riverside-gate-e2e
description: Exercise the Riverside Bikes gate lane with director, approvals and shaping steps.
type: dag
default: test-riverside-gate-e2e
---

## Tasks

### test-riverside-gate-e2e

Run the gate on two isolated Linux Podman networks (manager runs after this run).

Effects: exec, net, read, write

```bash
RIVERSIDE_GATE_MODE=podman RIVERSIDE_GATE_EVIDENCE=$PWD/riverside-gate-evidence.json command go test ./tests/riverside-gate-e2e -run '^TestGate$' -count=1 -v -timeout=20m
```

### native

Run the gate in isolated local homes with a loopback control plane.

Effects: exec, net, read, write

```bash
RIVERSIDE_GATE_MODE=native RIVERSIDE_GATE_EVIDENCE=$PWD/riverside-gate-evidence.json command go test ./tests/riverside-gate-e2e -run '^TestGate$' -count=1 -v -timeout=20m
```
