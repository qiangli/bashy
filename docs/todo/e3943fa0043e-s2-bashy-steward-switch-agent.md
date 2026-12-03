---
id: e3943fa0043e
kind: feature
title: S2 bashy steward switch AGENT
seq: 3378
status: done
priority: p1
labels:
    - steward
created: 2026-12-03T01:19:22.706889Z
weave: 6
assignee: muse-wonder
sprint: 776
sprint_id: 60873d69-7da5-5da8-ae0a-2b28ec9a5fe5
sprint_title: 'Always-on steward: switchable agent, one chat door, shared agent memory'
closed: 2026-12-03T03:01:35.821298Z
resolution: fixed
closed_by: muse-wonder-f
---

New verb: validate AGENT via Catalog.Binding, save to rooms.json steward.agent, reuse stopStewardSession (handoff note) + startStewardSession, post the switch to the steward room. Tests: unknown agent refused, note handed over, setting persisted. Spec: docs/plan-always-on-steward.md (umbrella).

After S1 (reuses its config read). Save via the rooms.json override for the steward entry (Agent field; keep DisallowUnknownFields-compatible). Tests: go test ./internal/agentos/ -run Steward.

Worker rules (manager, sprint 776): stay inside the named package(s); run only the targeted package tests listed (no repo-wide builds/tests on this host; disk is tight); commit trailers Sprint: #776 / Story: #<this seq> / Story-ID: <id> / Agent: <your binding>; push your branch; submit with the diff summary and test output.
