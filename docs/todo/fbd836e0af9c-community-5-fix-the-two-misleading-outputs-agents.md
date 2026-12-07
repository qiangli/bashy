---
id: fbd836e0af9c
kind: bug
title: 'community 5: fix the two misleading outputs agents hit in Sprint 807 (adapt hint, commands rm warning)'
seq: 3425
status: done
priority: p2
created: 2026-12-07T12:46:37.554646Z
assignee: claude-fable5.2
sprint: 808
sprint_id: 9aa3e2b0-dc9c-5f8b-9af0-b7aa785e6f86
sprint_title: 'Community foundations: measured reputation, cheap entry, lasting identity, and the first outside contribution'
closed: 2026-12-07T20:26:46.303629Z
closed_by: claude-fable5.2
---

Requirement 5 (rules and messages the system gets right). Covers bashy todos 348b21cf (the hint promises 'bashy adapt ... for any command' but adapt refuses any command without an adapter record and names no next step) and 3a5bf835 (commands rm prints 'not retired; retire it before removal' after the removal is done; one band L3 agent undid its own work because of it). Inspect each at source, fix, one test per case. If adapt then covers the general case, propose restoring sentence D2 under a new number.
