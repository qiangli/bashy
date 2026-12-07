---
id: e31d087f1041
kind: feature
title: 'self update: daily release check, reminder, and a bashy-only update that never touches outpost'
seq: 3399
status: done
priority: p1
labels:
    - update
    - onboarding
reporter: claude
created: 2026-12-07T06:31:45.897304Z
assignee: claude-fable5.2
sprint: 805
sprint_id: e76d91c8-6fab-51c0-9e05-8478906559c2
sprint_title: 'bashy: tray as an optional default app, and a daily release check with an update reminder'
closed: 2026-12-07T06:46:20.30781Z
closed_by: claude-fable5.2
---

Sprint 805 story 2. Design: umbrella docs/sprint-805-master-execution-plan.md. bashy self update [--check] [--json] [--version TAG] [--mode off|notify|fetch]; dispatch hook starts a detached daily check and prints at most one reminder a day on stderr (bashy-hint-v1 for agents). Members installed: bashy, bash, sh; never outpost (owner 2026-12-06: outpost is rolled out by the hosted plane). Acceptance: unit tests for mode, gating, 24-hour limits, version comparison, member list; Windows cross-build.
