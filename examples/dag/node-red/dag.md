---
name: node-red
type: dag
default: build
---

# [node-red/node-red](https://github.com/node-red/node-red/tree/192187747d34042c9405b30bf093bca0c03706f1)

Copy this file to the pinned checkout root.

## Tasks

### build
Web build
Timeout: 5m

```bash
npm ci --no-audit --no-fund && npm run build
```

### run
Requires: build

```bash
npm start -- --help
```
