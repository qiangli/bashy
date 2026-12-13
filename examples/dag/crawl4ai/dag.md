---
name: crawl4ai
type: dag
default: build
---

# [unclecode/crawl4ai](https://github.com/unclecode/crawl4ai/tree/4e4bab5d44a7557eb403f137ec589833368a3e38)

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
uv run --no-project --python 3.12 --with dist/*.whl python -c "import crawl4ai"
```
