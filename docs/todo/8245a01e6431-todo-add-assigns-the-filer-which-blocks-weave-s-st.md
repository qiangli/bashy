---
id: 8245a01e6431
kind: bug
title: todo add assigns the filer, which blocks weave's story claim
seq: 3352
status: todo
priority: p2
labels:
    - todo
    - weave
created: 2026-11-28T19:33:05.974123Z
sprint: 748
sprint_id: 2fb86f01-d726-51d7-b8ad-2c941bb03465
sprint_title: 'bashy: tooling fixes found in ClassGo sprint 743 (conform shards, weave, todo)'
---

Found in sprint 743: a sprint story filed with todo add came out 'assignee: <filer>', and weave start then refused the claim ('story held by <filer>'); needed sprint claim --force. Fix: leave new stories unassigned unless --owner is given, or let the sprint manager's launch take an unstarted story from its filer.
