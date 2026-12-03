---
id: d10b56d8f710
kind: feature
title: S1 steward auto-start from saved agent
seq: 3377
status: todo
priority: p1
labels:
    - steward
created: 2026-12-03T01:19:22.440501Z
sprint: 776
sprint_id: 60873d69-7da5-5da8-ae0a-2b28ec9a5fe5
sprint_title: 'Always-on steward: switchable agent, one chat door, shared agent memory'
---

Add yoke fleet baseline service unit steward.yaml (off by default, modeled on weave-conduct.yaml) running bashy steward start --supervise with the agent read from rooms.json steward.agent (PermanentRoomConfig.Agent); empty falls back to selectStewardAgent. Unit test config read + fallback. Spec: docs/plan-always-on-steward.md (umbrella).
