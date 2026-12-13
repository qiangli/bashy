---
name: open-notebook
type: dag
default: build
---

# [lfnovo/open-notebook](https://github.com/lfnovo/open-notebook/tree/214788ab66734d9e17d30a3a6c851472eaf0b382)

Copy this file to the pinned checkout root. API package only.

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
uv run --no-project --python 3.12 --with dist/*.whl python -c "import open_notebook"
```
