---
name: rasa
type: dag
default: build
---

# [RasaHQ/rasa](https://github.com/RasaHQ/rasa/tree/60a3cff9c08183760355b07bd60f5223d8916d6b)

Copy this file to the pinned checkout root.

## Tasks

### build
Python wheel
Timeout: 5m

```bash
uv build --python 3.10 --wheel
```

### run
Requires: build

```bash
uv run --no-project --python 3.10 --with dist/*.whl rasa --help
```
