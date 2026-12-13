---
name: pipecat
type: dag
default: build
---

# [pipecat-ai/pipecat](https://github.com/pipecat-ai/pipecat/tree/86d7841f87c5c36d7a3605af8118a55b9117bea5)

Copy this file to the pinned checkout root.

## Tasks

### build
Python wheel
Timeout: 5m

```bash
uv build --python 3.12 --wheel
```

### run
Requires: build

```bash
uv run --no-project --python 3.12 --with './[cli]' pipecat --help
```
