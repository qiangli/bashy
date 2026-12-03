---
id: e3943fa0043e
kind: feature
title: S2 bashy steward switch AGENT
seq: 3378
status: todo
priority: p1
labels:
    - steward
created: 2026-12-03T01:19:22.706889Z
sprint: 776
sprint_id: 60873d69-7da5-5da8-ae0a-2b28ec9a5fe5
sprint_title: 'Always-on steward: switchable agent, one chat door, shared agent memory'
---

New verb: validate AGENT via Catalog.Binding, save to rooms.json steward.agent, reuse stopStewardSession (handoff note) + startStewardSession, post the switch to the steward room. Tests: unknown agent refused, note handed over, setting persisted. Spec: docs/plan-always-on-steward.md (umbrella).
