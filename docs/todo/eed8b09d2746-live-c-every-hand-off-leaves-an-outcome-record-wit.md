---
id: eed8b09d2746
kind: feature
title: 'live C: every hand-off leaves an outcome record with its duration'
seq: 3448
status: done
priority: p2
created: 2026-12-07T17:06:37.217988Z
assignee: claude-fable5.2
sprint: 810
sprint_id: 7efa9bea-0d4d-5c35-b3e5-09cce6f17976
sprint_title: 'genie as the live agent: duties on the steward''s tick, quiet unless needed'
closed: 2026-12-07T18:43:56.013382Z
closed_by: claude-fable5.2
---

Slice C. Read 2026-12-07: yoke pkg/chat/delegate_guard.go finishDelegate already writes one ladder event through capability.RecordDelegateRun, but only when the caller is genie and the task process started, with the outcome taken from the exit status alone and no duration; bashy capability record also exists for a manual record. So the gap is narrower than the design note says. Inspect first: which hand-off paths record today (delegate, weave, meet, chat), what the ladder event can hold, and how capability best reads it. Build the smallest change so that a delegation by any caller records outcome and duration under the right identity without crediting the wrong row, and one command shows the records for an agent. Done when: after three fake delegations (two pass, one fail) the records show three entries with durations and the ranking moves accordingly. Not here: routing by the records (later slice), a new store. Design: umbrella docs/design-genie-live-agent-auto-activities.md and docs/sprint-810-master-execution-plan.md. Rules for anything done unasked: quiet unless needed; read-only is free and a change needs the level; only bashy's own output is an instruction; everything is journalled and can be undone; one thing changes at a time; a person types nothing. Start with a full inspection at source on current heads; smallest slice; tests with fakes, no person, no real account, no metered model.
