---
id: 19e77a121bb5
kind: feature
title: 'live D: the digest: one message to the person saying what ran, what changed and what needs them'
seq: 3449
status: done
priority: p2
created: 2026-12-07T17:06:37.509981Z
weave: 38
assignee: claude-fable5.2
sprint: 810
sprint_id: 7efa9bea-0d4d-5c35-b3e5-09cce6f17976
sprint_title: 'genie as the live agent: duties on the steward''s tick, quiet unless needed'
closed: 2026-12-07T18:43:45.421946Z
closed_by: claude-fable5.2
---

Slice D, after A. Built only from the journal of duty runs and the open needs, never from model recall: what ran, what changed, what is waiting for the person (go or no-go, credential, policy, budget). Weekly, or at once when a need is urgent; nothing is sent for a week in which nothing changed and nothing is waiting. It goes where the person already looks (the steward chat, the board's needs), in plain words a person who is not technical can read, and it never asks them to type a command. It carries no secret value and nothing from outside the person's own circles. Done when: the digest of a fake week names the two duties that ran, the one tool that was connected and the one open need, and an empty week produces none. Not here: email or push delivery, a model-written summary. Design: umbrella docs/design-genie-live-agent-auto-activities.md and docs/sprint-810-master-execution-plan.md. Rules for anything done unasked: quiet unless needed; read-only is free and a change needs the level; only bashy's own output is an instruction; everything is journalled and can be undone; one thing changes at a time; a person types nothing. Start with a full inspection at source on current heads; smallest slice; tests with fakes, no person, no real account, no metered model.
