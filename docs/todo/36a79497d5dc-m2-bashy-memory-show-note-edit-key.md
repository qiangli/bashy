---
id: 36a79497d5dc
kind: feature
title: M2 bashy memory show|note|edit KEY
seq: 3380
status: done
priority: p2
labels:
    - memory
created: 2026-12-03T02:20:33.455851Z
weave: 5
assignee: muse-wonder
sprint: 776
sprint_id: 60873d69-7da5-5da8-ae0a-2b28ec9a5fe5
sprint_title: 'Always-on steward: switchable agent, one chat door, shared agent memory'
closed: 2026-12-03T02:54:29.242316Z
resolution: fixed
closed_by: muse-wonder-e
---

After M1 (needs the yoke pin with pkg/agentmem). Thin verb over agentmem: show prints Brief(key) (--notes for notes only, --json); note KEY TEXT appends (holder or owner; ErrNotesFull -> clear message to rewrite with edit); edit KEY opens $EDITOR on notes.md (or --file). Register like other agentos verbs; tests for argument handling and the full-notes message. Design: docs/design-agent-shared-memory.md (umbrella, operator-approved 2026-12-02).

Worker rules (manager, sprint 776): stay inside the named package(s); run only the targeted package tests listed (no repo-wide builds/tests on this host; disk is tight); commit trailers Sprint: #776 / Story: #<this seq> / Story-ID: <id> / Agent: <your binding>; push your branch; submit with the diff summary and test output.
