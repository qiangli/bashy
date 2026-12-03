---
id: bbc9855c8b31
kind: feature
title: M3 inject the role brief at steward start/switch and sprint take/start
seq: 3381
status: done
priority: p1
labels:
    - memory
    - steward
created: 2026-12-03T02:20:33.728039Z
weave: 7
assignee: agy-gemini4-carbon
sprint: 776
sprint_id: 60873d69-7da5-5da8-ae0a-2b28ec9a5fe5
sprint_title: 'Always-on steward: switchable agent, one chat door, shared agent memory'
closed: 2026-12-03T03:36:02.639509Z
resolution: fixed
closed_by: agy-gemini4-carbon-g
---

After M1 and S2. steward start/switch: prepend agentmem.Brief(role:steward) in stewardBootstrapBrief (replacing the separate handoff-note injection, keep its content via the HandoffSource); steward wrap-up handoff sets Role=role:steward and records the id in the key's index. sprint take/start (and the first turn of a sprint-assigned manager): prepend Brief(role:conductor:N) with the card continuity as SprintContinuity; sprint handoff/checkpoint update the index. Tests: brief present in the bootstrap text; handoff updates the index. Design: docs/design-agent-shared-memory.md (umbrella, operator-approved 2026-12-02).

Worker rules (manager, sprint 776): stay inside the named package(s); run only the targeted package tests listed (no repo-wide builds/tests on this host; disk is tight); commit trailers Sprint: #776 / Story: #<this seq> / Story-ID: <id> / Agent: <your binding>; push your branch; submit with the diff summary and test output.
