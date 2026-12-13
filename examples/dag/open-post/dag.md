---
name: open-post
type: dag
default: build
---

# [CodesbyFebin/Open-Post](https://github.com/CodesbyFebin/Open-Post/tree/c030128af3e0fde26b364c47136ad7550e663f3d)

Copy this file to the pinned checkout root.

## Tasks

### build
Install and check interpreted server
Timeout: 5m

```bash
npm ci --no-audit --no-fund && node --check server.js
```

### run
Requires: build

```bash
npm start
```
