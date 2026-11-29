---
id: 4197ef5b8e9e
kind: bug
title: 'weave: work-preserve commit must not sweep untracked files the brief keeps untracked'
seq: 3350
status: todo
priority: p1
labels:
    - weave
created: 2026-11-28T19:33:05.330261Z
sprint: 757
sprint_id: 3b19c509-5667-5d5b-9128-8d5b5683cc72
sprint_title: bashy dogfood fixes and one shaping workflow (consolidates 748, 751, 753, 755)
---

Found in ClassGo sprint 743: when a run exits non-zero, weave's 'wip(weave #N): work preserved' commit added an untracked manager-only notes file that the brief told the worker never to commit; the manager had to rewrite the branch. Fix: preserve only tracked changes plus files under the run's scope, or honor an exclude list (e.g. *NOTES*.txt, a .weaveignore); never auto-commit files outside the story scope.
