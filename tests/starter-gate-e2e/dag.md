---
name: starter-gate-e2e
description: Judge a pinned starter through circle chat, director dispatch and owner approval.
type: dag
default: native
---

## Tasks

### native
Run the native gate, both failing workflow mutations, and the starter isolation test.
Effects: read, write, exec, net
Band: none

```bash
STARTER_GATE_MODE=native "$BASHY" go test ./tests/starter-gate-e2e -run '^Test(Gate|Negatives|StarterNamesStayInData)$' -count=1 -v -timeout=40m
```
