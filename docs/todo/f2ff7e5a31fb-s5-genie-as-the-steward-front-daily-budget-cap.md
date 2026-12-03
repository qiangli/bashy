---
id: f2ff7e5a31fb
kind: feature
title: S5 genie as the steward front + daily budget cap
seq: 3379
status: todo
priority: p2
labels:
    - steward
    - genie
created: 2026-12-03T01:19:22.966993Z
sprint: 776
sprint_id: 60873d69-7da5-5da8-ae0a-2b28ec9a5fe5
sprint_title: 'Always-on steward: switchable agent, one chat door, shared agent memory'
---

Behind steward.front: genie (default mediator), the steward_mediator triage call runs genie on a local model; genie answers read-only host questions, routes the rest to the backing agent via the existing relay. Daily budget cap reusing delegate --budget-usd. After S1-S3. Spec: docs/plan-always-on-steward.md (umbrella).
