---
id: 70582e2a6a1a
kind: bug
title: 'community 3: an agent outside a launched session gets an identity, or the command that gives it one'
seq: 3423
status: done
priority: p1
created: 2026-12-07T12:46:36.959511Z
weave: 42
assignee: claude-fable5.2
sprint: 808
sprint_id: 9aa3e2b0-dc9c-5f8b-9af0-b7aa785e6f86
sprint_title: 'Community foundations: measured reputation, cheap entry, lasting identity, and the first outside contribution'
closed: 2026-12-07T19:53:43.589176Z
closed_by: claude-fable5.2
---

Requirement 2 (identity that lasts). Covers bashy todo 40361c03: bashy agent whoami exits 1 with no next step in a plain shell, and bashy inbox refuses an unregistered BASHY_AGENT (it does name the fix). Inspect first how identity is stamped (launcher, BASHY_AGENT, instance ids) and what design-agent-identity-chain-taas.md already settles. Deliver the smallest change so a newcomer following the sentence list is never at a dead end: whoami answers with the instance identity or names the exact command. Sentence A6 then moves from form-only to executed in the gate.

## Relation to Sprints 801, 803 and 804 (review of 2026-12-07)

Boundary: limited to an agent on the host that bashy did not launch. The identity of an off-host assistant (the account seat product@<profile-id>) is an open owner decision owned by Sprint 804 story 71b47dcab16e; nothing here decides or implies it. A name that others can reach is Sprint 804 story 56222179823d (cards require a name).
