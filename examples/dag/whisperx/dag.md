---
name: whisperx
type: dag
default: build
---

# [m-bain/whisperX](https://github.com/m-bain/whisperX/tree/8d8e43bf3698dd1df4b011c0f1a8dd1d468ae365)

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
uv run --no-project --python 3.12 --with dist/*.whl whisperx --help
```
