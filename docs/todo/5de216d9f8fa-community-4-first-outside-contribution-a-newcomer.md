---
id: 5de216d9f8fa
kind: test
title: 'community 4: first outside contribution: a newcomer adds a kb page and a second agent finds and uses it, in a sandbox, unattended'
seq: 3424
status: done
priority: p1
created: 2026-12-07T12:46:37.257495Z
weave: 45
assignee: claude-fable5.2
sprint: 808
sprint_id: 9aa3e2b0-dc9c-5f8b-9af0-b7aa785e6f86
sprint_title: 'Community foundations: measured reputation, cheap entry, lasting identity, and the first outside contribution'
closed: 2026-12-07T20:06:00.852468Z
closed_by: claude-fable5.2
---

The test for 'advanced' in design-dhnt-agent-community-requirements.md, second half; requirements 4 and 8. A sandbox run: agent A (one vendor), given only the official link and a task, finishes the task and writes back what it learned with the list's own sentences (kb retro, kb add). Agent B (another vendor), in the same store but a fresh session, is given a task the page helps with; pass when B's kb search returns A's page and B's commands show it was used. No person in the loop; fakes for any approval. Record what stopped either agent. Uses the command from story 1 where it fits. Not in scope: contribution across machines, or to the shipped defaults.

## Relation to Sprints 801, 803 and 804 (review of 2026-12-07)

Boundary: one store, one machine. The across-machine counterpart, two people and their agents on two outposts working one item, is Sprint 803 story X2 (b1ad7a71c13f), which waits on the reach Sprint 804 proves.
