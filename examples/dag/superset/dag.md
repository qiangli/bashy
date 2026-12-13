---
name: superset
type: dag
default: build
---

# [apache/superset](https://github.com/apache/superset/tree/4d50220e9d2a4378e1354c55e7604ab479e3f8ad)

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
uv run --no-project --python 3.12 --with dist/*.whl superset --help
```
