---
name: diffusers
type: dag
default: build
---

# [huggingface/diffusers](https://github.com/huggingface/diffusers/tree/c09288269fc9aa6902686dc29c38ef6af77c8d65)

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
uv run --no-project --python 3.12 --with dist/*.whl python -c "import diffusers"
```
