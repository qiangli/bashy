---
name: docstore
type: dag
default: build
---

# [smartschat/docstore](https://github.com/smartschat/docstore/tree/313f729bb9e8b433b33743b3fc601bd4d3111988)

Copy this file to the pinned checkout root.

## Tasks

### build
Python wheel in backend
Timeout: 5m

```bash
cd backend && uv build --python 3.12 --wheel
```

### run
Requires: build

```bash
cd backend && uv run --no-project --python 3.12 --with dist/*.whl uvicorn app.main:app
```
