---
name: frigate
type: dag
default: build
---

# [blakeblackshear/frigate](https://github.com/blakeblackshear/frigate/tree/23a7965f189c717a2ab52d9a004d33588a648a52)

Copy this file to the pinned checkout root.

## Tasks

### build
Web build in web
Timeout: 5m

```bash
cd web && npm ci --no-audit --no-fund && npm run build
```

### run
Requires: build

```bash
cd web && npm run preview
```
