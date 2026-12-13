---
name: knowledge-work-plugins
type: dag
default: build
---

# [anthropics/knowledge-work-plugins](https://github.com/anthropics/knowledge-work-plugins/tree/ac1fedc80c3113d3e2dee55b7c5a17ff887d0c25)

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
