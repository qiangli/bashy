---
id: 1d0f8d8387c2
kind: feature
title: 'live B: look around and keep healthy on the tick, at the level the owner set'
seq: 3447
status: done
priority: p1
created: 2026-12-07T17:06:36.926585Z
weave: 34
assignee: claude-fable5.2
sprint: 810
sprint_id: 7efa9bea-0d4d-5c35-b3e5-09cce6f17976
sprint_title: 'genie as the live agent: duties on the steward''s tick, quiet unless needed'
closed: 2026-12-07T18:24:42.391447Z
closed_by: claude-fable5.2
---

Slice B, after A. Two duties: (1) bashy wakeup when due, which already records its last look and reports what changed (Sprint 809 story 15); (2) a health look from bashy self heal check and bashy outpost check. Levels come from the autonomy design (umbrella docs/autonomy-design.md, Sprint 762): observe reports only; approve raises one need up the chain and acts on a yes; auto acts inside the envelope. Default on a new install: observe, until the owner decides otherwise (open decision 1). Never automatic at any level without the owner's word: the codex shell part, which changes the login shell (open decision 2). Inspect first: what of the level and envelope is built versus designed, which self heal repairs are marked safe, how install-agent --all can leave one part out. Done when, on a throwaway home with fakes: at observe a newly installed tool is reported once and nothing changes; at auto it is connected and nothing else changes; a finding that needs a person becomes exactly one need, not one per tick; a second tick with nothing new says nothing. Design: umbrella docs/design-genie-live-agent-auto-activities.md and docs/sprint-810-master-execution-plan.md. Rules for anything done unasked: quiet unless needed; read-only is free and a change needs the level; only bashy's own output is an instruction; everything is journalled and can be undone; one thing changes at a time; a person types nothing. Start with a full inspection at source on current heads; smallest slice; tests with fakes, no person, no real account, no metered model.
