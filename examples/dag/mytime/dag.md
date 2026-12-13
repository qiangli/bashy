---
name: mytime
type: dag
default: build
---

# [aaronschiff/mytime](https://github.com/aaronschiff/mytime/tree/87b8f74e10bcacd95af892f58d4112f961f4f3ee)

Copy this file to the pinned checkout root.

## Tasks

### build
Install and compile Python app
Timeout: 5m

```bash
uv sync --frozen --python 3.12 && uv run python -m compileall -q mytime
```

### run
Requires: build

```bash
uv run uvicorn mytime.main:app
```
