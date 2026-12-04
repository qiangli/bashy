---
id: 8245a01e6431
kind: bug
title: todo add assigns the filer, which blocks weave's story claim
seq: 3352
status: wontfix
priority: p2
labels:
    - todo
    - weave
created: 2026-11-28T19:33:05.974123Z
sprint: 757
sprint_id: 3b19c509-5667-5d5b-9128-8d5b5683cc72
sprint_title: bashy dogfood fixes and one shaping workflow (consolidates 748, 751, 753, 755)
closed: 2026-12-04T07:11:19.724049Z
---

Found in sprint 743: a sprint story filed with todo add came out 'assignee: <filer>', and weave start then refused the claim ('story held by <filer>'); needed sprint claim --force. Fix: leave new stories unassigned unless --owner is given, or let the sprint manager's launch take an unstarted story from its filer.

## Sprint 757 outcome

The operator closed Sprint 757 after accepting the six P1 deliveries. This remaining P2/P3 story is closed as wontfix by the operator's scope decision. No implementation or delivery was accepted for this story.
