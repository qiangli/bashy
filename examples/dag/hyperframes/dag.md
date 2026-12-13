---
name: hyperframes
type: dag
default: build
---

# [heygen-com/hyperframes](https://github.com/heygen-com/hyperframes/tree/1b784ddbcde2aeed4fe1073dcff12844b772d3e7)

Copy this file to the pinned checkout root.

## Tasks

### build
Bun build
Timeout: 5m

```bash
bun install --frozen-lockfile && bun run build
```

### run
Requires: build

```bash
bun packages/cli/bin/hyperframes.mjs --help
```
