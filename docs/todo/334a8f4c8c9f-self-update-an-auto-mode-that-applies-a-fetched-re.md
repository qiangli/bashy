---
id: 334a8f4c8c9f
kind: feature
title: 'self update: an auto mode that applies a fetched release at the next start, with rollback'
seq: 3402
status: todo
priority: p3
labels:
    - update
reporter: claude
created: 2026-12-07T06:46:30.303262Z
---

Follow-up to Sprint 805 (e31d087f1041), which ships off|notify|fetch only. Not built on one request: weigh first. Design inputs (umbrella docs/sprint-805-master-execution-plan.md): stage in the release cache (fetch mode already does), swap at the next start rather than mid-session, keep the previous file and roll back if the new one fails to start, expire a staged release after a week, and handle Windows where a loaded executable cannot be replaced in place. Never covers outpost.
