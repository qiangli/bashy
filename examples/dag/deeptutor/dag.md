---
name: deeptutor
type: dag
default: build
---

# [HKUDS/DeepTutor](https://github.com/HKUDS/DeepTutor/tree/1961fbe95a16f03c9e0b79834c4b9344454e42a0)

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
uv run --no-project --python 3.12 --with dist/*.whl deeptutor --help
```
