---
name: langflow
type: dag
default: build
---

# [langflow-ai/langflow](https://github.com/langflow-ai/langflow/tree/cd11f71272941a78ba40f7139026988d90a47eaf)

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
uv run --no-project --python 3.12 --with dist/*.whl langflow --help
```
