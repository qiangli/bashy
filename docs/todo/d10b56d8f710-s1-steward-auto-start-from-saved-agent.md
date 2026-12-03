---
id: d10b56d8f710
kind: feature
title: S1 steward auto-start from saved agent
seq: 3377
status: done
priority: p1
labels:
    - steward
created: 2026-12-03T01:19:22.440501Z
weave: 4
assignee: agy-gemini4-carbon
sprint: 776
sprint_id: 60873d69-7da5-5da8-ae0a-2b28ec9a5fe5
sprint_title: 'Always-on steward: switchable agent, one chat door, shared agent memory'
closed: 2026-12-03T02:55:59.944474Z
resolution: fixed
closed_by: agy-gemini4-carbon-d
---

Add yoke fleet baseline service unit steward.yaml (off by default, modeled on weave-conduct.yaml) running bashy steward start --supervise with the agent read from rooms.json steward.agent (PermanentRoomConfig.Agent); empty falls back to selectStewardAgent. Unit test config read + fallback. Spec: docs/plan-always-on-steward.md (umbrella).

Scope refinement (manager): bashy only - the yoke service unit steward.yaml is filed by the manager after this merges.
- `bashy steward start --agent-from-config`: read the steward entry's Agent via meet.ConfiguredPermanentRooms(); empty -> today's selectStewardAgent; an explicit --agent wins.
- `--foreground`: take the seat and run the supervisor in-process (the existing --supervise path) instead of spawning it, so a supervisor unit (supervisord) can own the process and restart it; exit releases cleanly like stop.
Tests: go test ./internal/agentos/ -run Steward (config read, fallback, explicit --agent precedence, foreground does not spawn).

Worker rules (manager, sprint 776): stay inside the named package(s); run only the targeted package tests listed (no repo-wide builds/tests on this host; disk is tight); commit trailers Sprint: #776 / Story: #<this seq> / Story-ID: <id> / Agent: <your binding>; push your branch; submit with the diff summary and test output.
