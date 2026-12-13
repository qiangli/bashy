---
name: agent-reach
type: dag
default: build
---

# [Panniantong/Agent-Reach](https://github.com/Panniantong/Agent-Reach/tree/3bf3f00078d32d023b3ee150906e7cd006312e8a)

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
uv run --no-project --python 3.12 --with dist/*.whl agent-reach --help
```
