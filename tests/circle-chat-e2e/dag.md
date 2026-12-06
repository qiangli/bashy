---
name: circle-chat-e2e
description: Exercise circle chat over a disposable Git store with fake owners.
type: dag
default: test-circle-chat-e2e
---

## Tasks

### test-circle-chat-e2e

Run the circle repair cases, Git-store chat and meet matrix, desktop MCP stdio case,
and two-host relay check on two isolated Linux Podman networks.

Effects: exec, net, read, write

```bash
CIRCLE_CHAT_MODE=podman command go test ./tests/circle-chat-e2e -run '^TestGate$' -count=1 -v -timeout=20m
```

### native

Run the same cases in isolated local homes with a loopback control plane.

Effects: exec, net, read, write

```bash
CIRCLE_CHAT_MODE=native command go test ./tests/circle-chat-e2e -run '^TestGate$' -count=1 -v -timeout=20m
```

### vendor-smoke

Run three headless vendor bindings in isolated homes when CIRCLE_CHAT_VENDORS is set.

Effects: exec, net, read, write

```bash
CIRCLE_CHAT_MODE=vendors command go test ./tests/circle-chat-e2e -run '^TestGate$' -count=1 -v -timeout=20m
```
