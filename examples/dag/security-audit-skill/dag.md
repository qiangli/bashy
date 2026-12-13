---
name: security-audit-skill
type: dag
default: build
---

# [cloudflare/security-audit-skill](https://github.com/cloudflare/security-audit-skill/tree/b76cf16b6b6b9d386f37ca15dbc8b4d292c9a7f6)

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
