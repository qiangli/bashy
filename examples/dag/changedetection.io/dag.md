---
name: changedetection-io
type: dag
default: build
---

# [dgtlmoon/changedetection.io](https://github.com/dgtlmoon/changedetection.io/tree/daaacc4b6937697b475b41c57494e61207ab599c)

Copy this file to the pinned checkout root. Local file-backed dashboard on port 38602 with watches paused.

## Tasks

### build
Python wheel
Timeout: 5m

```bash
uv build --python 3.11 --wheel
```

### run
Requires: build

```bash
uv run --no-project --python 3.11 --with dist/*.whl changedetection.io -h 127.0.0.1 -p 38602 -C -d .watch-data -P true
```
