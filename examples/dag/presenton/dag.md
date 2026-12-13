---
name: presenton
type: dag
default: build
---

# [presenton/presenton](https://github.com/presenton/presenton/tree/2c232599d018644856303585061f749eedb3685d)

Copy this file to the pinned checkout root. FastAPI backend only.

## Tasks

### build
Python wheel in servers/fastapi
Timeout: 5m

```bash
cd servers/fastapi && uv build --python 3.11 --wheel
```

### run
Requires: build

```bash
cd servers/fastapi && uv run --python 3.11 python server.py --port 38604
```
