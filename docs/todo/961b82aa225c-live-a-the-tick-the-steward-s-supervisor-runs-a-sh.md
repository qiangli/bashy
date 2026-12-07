---
id: 961b82aa225c
kind: feature
title: 'live A: the tick: the steward''s supervisor runs a short list of duties when each is due, one at a time'
seq: 3446
status: done
priority: p1
created: 2026-12-07T17:06:36.564407Z
assignee: claude-fable5.2
sprint: 810
sprint_id: 7efa9bea-0d4d-5c35-b3e5-09cce6f17976
sprint_title: 'genie as the live agent: duties on the steward''s tick, quiet unless needed'
closed: 2026-12-07T18:00:31.93018Z
closed_by: claude-fable5.2
---

Slice A. Read 2026-12-07: the supervisor loop is bashy internal/agentos/steward_supervise.go; it has tickers for heartbeat, liveness, control and messages, and message handling runs in its own goroutine so a slow step never stops the heartbeat. Nothing runs scheduled work. Build: a duty is a name, a command, an interval and its declared effects, kept as data; the supervisor checks the list on a tick and runs what is due, one after another, off the heartbeat path; each run is journalled with its exit status; a duty missed while the host slept runs once when it is next awake, not once per missed interval; a failing duty does not stop the others or the steward. The first list is empty of changing duties. Done when: with a fake clock two duties run in order, one not due is skipped, a missed one runs once, and a hung duty is stopped at its time limit while the heartbeat keeps going. Not here: any duty's own logic, a scheduler outside the steward, a UI. Design: umbrella docs/design-genie-live-agent-auto-activities.md and docs/sprint-810-master-execution-plan.md. Rules for anything done unasked: quiet unless needed; read-only is free and a change needs the level; only bashy's own output is an instruction; everything is journalled and can be undone; one thing changes at a time; a person types nothing. Start with a full inspection at source on current heads; smallest slice; tests with fakes, no person, no real account, no metered model.
