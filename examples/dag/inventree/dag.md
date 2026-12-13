---
name: inventree
type: dag
default: build
---

# [inventree/InvenTree](https://github.com/inventree/InvenTree/tree/d3b7dc997c4824c50cc194ee17ae18ed4df34ae8)

Copy this file to the pinned checkout root. Frontend preview only on port 38603.

## Tasks

### build
Web frontend
Timeout: 5m

```bash
cd src/frontend && yarn install --frozen-lockfile && yarn build
```

### run
Requires: build

```bash
cd src/frontend && yarn preview --host 127.0.0.1 --port 38603
```
