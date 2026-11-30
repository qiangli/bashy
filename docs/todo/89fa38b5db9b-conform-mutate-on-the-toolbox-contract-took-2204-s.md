---
id: 89fa38b5db9b
kind: bug
title: conform mutate on the toolbox contract took 2204 s, slower than the fix it verifies
seq: 3366
status: todo
priority: p2
labels:
    - conform
created: 2026-11-30T18:54:17.256213Z
---

Sprint 756: conform mutate over examples/toolbox CONTRACT.md (20 assertions, 73 mutants) ran 2204 s on the gate lane; the fix cycle is minutes. Shard or parallelise mutants (rule: verification must not take longer than the fix).
