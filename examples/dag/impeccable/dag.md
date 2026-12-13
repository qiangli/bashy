---
name: impeccable
type: dag
default: build
---

# [pbakaus/impeccable](https://github.com/pbakaus/impeccable/tree/6a5c946804d4429fbc04662917b5f1d1cd276be9)

Copy this file to the pinned checkout root.

## Tasks

### build
Bun skills
Timeout: 5m

```bash
bun install --frozen-lockfile && bun run build:skills
```

### run
Requires: build

```bash
ls dist
```
