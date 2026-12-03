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

Scope refinement (manager, 2026-12-02):
- Setting: rooms.json has no free-form fields (DisallowUnknownFields), so read the front from env BASHY_STEWARD_FRONT=genie|mediator (default mediator) plus a `steward start --front` flag; do not change the rooms.json schema.
- Budget: BASHY_STEWARD_DAILY_USD (default 0 = no cap); when the day's spend on relayed turns reaches it, genie answers 'budget reached' and queues the message for the next day instead of relaying. Reuse the delegate budget accounting if it fits; otherwise a per-day counter file under the steward's dir.
- genie runs on a local model (GENIE_MODEL_ID); if no local model is available, fall back to the mediator path and log why.
- Tests: go test ./internal/agentos/ -run 'Steward|Mediator'. No real model calls in tests (fake the genie call).

Worker rules (manager, sprint 776): stay inside the named package(s); run only the targeted package tests listed (no repo-wide builds/tests on this host; disk is tight); commit trailers Sprint: #776 / Story: #<this seq> / Story-ID: f2ff7e5a31fb / Agent: <your binding>; push your branch; submit with the diff summary and test output.

