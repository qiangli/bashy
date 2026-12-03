---
id: f2ff7e5a31fb
kind: feature
title: S5 genie as the steward front + daily budget cap
seq: 3379
status: done
priority: p2
labels:
    - steward
    - genie
created: 2026-12-03T01:19:22.966993Z
weave: 9
assignee: muse-wonder
sprint: 776
sprint_id: 60873d69-7da5-5da8-ae0a-2b28ec9a5fe5
sprint_title: 'Always-on steward: switchable agent, one chat door, shared agent memory'
closed: 2026-12-03T03:48:26.411205Z
resolution: fixed
closed_by: muse-wonder-i
---

Behind steward.front: genie (default mediator), the steward_mediator triage call runs genie on a local model; genie answers read-only host questions, routes the rest to the backing agent via the existing relay. Daily budget cap reusing delegate --budget-usd. After S1-S3. Spec: docs/plan-always-on-steward.md (umbrella).

Scope refinement (manager, 2026-12-02):
- Setting: rooms.json has no free-form fields (DisallowUnknownFields), so read the front from env BASHY_STEWARD_FRONT=genie|mediator (default mediator) plus a `steward start --front` flag; do not change the rooms.json schema.
- Budget: BASHY_STEWARD_DAILY_USD (default 0 = no cap); when the day's spend on relayed turns reaches it, genie answers 'budget reached' and queues the message for the next day instead of relaying. Reuse the delegate budget accounting if it fits; otherwise a per-day counter file under the steward's dir.
- genie runs on a local model (GENIE_MODEL_ID); if no local model is available, fall back to the mediator path and log why.
- Tests: go test ./internal/agentos/ -run 'Steward|Mediator'. No real model calls in tests (fake the genie call).

Worker rules (manager, sprint 776): stay inside the named package(s); run only the targeted package tests listed (no repo-wide builds/tests on this host; disk is tight); commit trailers Sprint: #776 / Story: #<this seq> / Story-ID: f2ff7e5a31fb / Agent: <your binding>; push your branch; submit with the diff summary and test output.

claude-opus5.5 rejected story f2ff7e5a: Review of df9ef1e5 (manager). Blocking: (1) genie's ANSWER and the 'budget reached' notice go only to errW (supervisor stderr), then watch.commit() marks the messages handled. The sender never sees the reply and the message is silently swallowed. Deliver every answer/notice to where the message came from: post to the steward meet room (meet.Post as steward switch does) and, for seat/bus messages, reply to the sender principal on the bus. Only commit after delivery succeeded; on delivery failure, fall through to the relay. Add tests: answered message produces a delivered reply (fake the post/reply seams) and is not committed when delivery fails. (2) The cap is USD but each relay is charged a constant 0.01: if chat/delegate results expose the real cost use it; otherwise say in --help and the env doc that the cap counts relays at a fixed estimate. Keep everything else; tests stay go test ./internal/agentos/ -run 'Steward|Mediator'.

Rework (manager review 2026-12-02, first attempt df9ef1e5 on branch s776-s5-genie-wip): start by merging origin/s776-s5-genie-wip into your branch, then fix:
1. BLOCKING: genie's ANSWER and the 'budget reached' notice only go to errW, then watch.commit() marks the messages handled, so the sender never sees a reply. Deliver every answer/notice: post to the steward meet room (meet.Post("steward","steward",text), as steward_switch.go does) and, for SEAT/bus messages, reply to the sender principal on the bus. Make both delivery paths package-level func vars. Commit only after delivery succeeded; on failure fall through to the normal relay.
2. The cap is USD but each relay costs a fixed 0.01: use real cost if the chat result exposes it, otherwise document in --help and the env doc comment that the cap counts relays at a fixed estimate.
Tests: answered message -> delivered reply (fakes); failed delivery -> not committed, batch relays.
