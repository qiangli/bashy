---
name: open-seo
type: dag
default: build
---

# [every-app/open-seo](https://github.com/every-app/open-seo/tree/e00d5d6a1d06842a056f7cb75c858d6cc7c7c6e9)

Copy this file to the pinned checkout root.

## Tasks

### build
Web build
Timeout: 5m

```bash
pnpm install --frozen-lockfile && pnpm build
```

### run
Requires: build

```bash
pnpm dev --host 127.0.0.1
```
