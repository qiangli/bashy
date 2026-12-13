---
name: agent-framework
type: dag
default: build
---

# [microsoft/agent-framework](https://github.com/microsoft/agent-framework/tree/b9385bb774ec1d3a19d736606c38618cc4c75f21)

Copy this file to the pinned checkout root. Python core wheel and import.

## Tasks

### build
Python wheel in python/packages/core
Timeout: 5m

```bash
cd python/packages/core && uv build --python 3.12 --wheel
```

### run
Requires: build

```bash
cd python && uv run --no-project --python 3.12 --with dist/*.whl python -c "import agent_framework"
```
