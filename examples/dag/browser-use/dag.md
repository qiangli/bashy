---
name: browser-use
type: dag
default: build
---

# [browser-use/browser-use](https://github.com/browser-use/browser-use/tree/b9e14693e63f32154d30ba1959d7f83ac35800ab)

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
uv run --no-project --python 3.12 --with dist/*.whl browser-use --help
```
