---
name: financial-services
type: dag
default: build
---

# [anthropics/financial-services](https://github.com/anthropics/financial-services/tree/18162e3e891fc005e5e44523e392e73a1a202da8)

Copy this file to the pinned checkout root.

## Tasks

### build
Skill inventory (no compiler)
Timeout: 5m

```bash
git ls-files '*SKILL.md' | grep -q .
```

### run
Requires: build

```bash
git ls-files '*SKILL.md'
```
