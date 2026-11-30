---
id: fbc146d0539f
kind: bug
title: bashy gh search repos --json is refused (--json unsupported for gh)
seq: 3362
status: todo
priority: p3
labels:
    - gh
created: 2026-11-30T04:55:22.862789Z
---

Found 2026-11-29 by the Sprint 756 F3 builder: bashy gh search repos QUERY --json FIELDS fails with '--json unsupported for gh', although gh itself supports --json there; the toolbox uses bashy gh api search/repositories instead. Expected: bashy passes gh's own --json through for gh subcommands that support it. Not on a sprint.
