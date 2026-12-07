---
id: abaf2485f7da
kind: feature
title: 'connect 9: self-registration: an agent tool connects itself to bashy and takes an identity, with one consent from its person'
seq: 3436
status: done
priority: p1
created: 2026-12-07T13:09:12.262462Z
assignee: claude-fable5.2
sprint: 809
sprint_id: 26f045c7-76e7-5005-87c6-c130df37150b
sprint_title: 'Discover, connect, collaborate: one view and one step for every agent tool on a host'
closed: 2026-12-07T17:46:04.335349Z
closed_by: claude-fable5.2
---

Journey step 1 (owner's illustration, 2026-12-07; plan docs/sprint-809-master-execution-plan.md): claude is installed and registers itself with bashy. Today the person runs install-agent; the agent has no stated path to do it for its own tool. Deliver the path as sentences an agent runs itself: see what it is and what is missing (install-agent status, story 1), ask the person once (the list's go or no-go form), connect its own tool (bashy install-agent TOOL --all --yes after the approval), take a registered identity (bashy agent add, or what Sprint 808 story 3, bashy todo 70582e2a6a1a, settles), and confirm with --check. The bashy skill and README agent section say this in order. No new mechanism; a test with a fake tool and a fake approval runs the sequence unattended.
