---
name: scrapling
type: dag
default: build
---

# [D4Vinci/Scrapling](https://github.com/D4Vinci/Scrapling/tree/d36a41dcd85902b546d896a5497804ee33f1ff8f)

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
uv run --no-project --python 3.12 --with './[fetchers]' scrapling --help
```
