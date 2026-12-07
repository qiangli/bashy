---
id: 70582e2a6a1a
kind: bug
title: 'community 3: an agent outside a launched session gets an identity, or the command that gives it one'
seq: 3423
status: todo
priority: p1
created: 2026-12-07T12:46:36.959511Z
sprint: 808
sprint_id: 9aa3e2b0-dc9c-5f8b-9af0-b7aa785e6f86
sprint_title: 'Community foundations: measured reputation, cheap entry, lasting identity, and the first outside contribution'
---

Requirement 2 (identity that lasts). Covers bashy todo 40361c03: bashy agent whoami exits 1 with no next step in a plain shell, and bashy inbox refuses an unregistered BASHY_AGENT (it does name the fix). Inspect first how identity is stamped (launcher, BASHY_AGENT, instance ids) and what design-agent-identity-chain-taas.md already settles. Deliver the smallest change so a newcomer following the sentence list is never at a dead end: whoami answers with the instance identity or names the exact command. Sentence A6 then moves from form-only to executed in the gate.
