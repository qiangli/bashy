---
name: docling
type: dag
default: build
---

# [docling-project/docling](https://github.com/docling-project/docling/tree/8020a63ab69d73335a8f2d50ff5a58f24eca3fb4)

Copy this file to the pinned checkout root. Docling slim wheel and CLI help.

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
uv run --no-project --python 3.12 --with './[cli]' docling --help
```
