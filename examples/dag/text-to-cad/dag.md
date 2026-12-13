---
name: text-to-cad
type: dag
default: build
---

# [earthtojake/text-to-cad](https://github.com/earthtojake/text-to-cad/tree/644b13f8a41a7acc72084fa234176a861577904b)

Copy this file to the pinned checkout root.

## Tasks

### build
Web build
Timeout: 5m

```bash
npm ci --no-audit --no-fund && npm run build:packages && npm run build -w apps/web
```

### run
Requires: build

```bash
npm run dev -w apps/web
```
