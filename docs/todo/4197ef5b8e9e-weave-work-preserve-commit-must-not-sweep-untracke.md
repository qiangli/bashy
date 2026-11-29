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
sprint: 748
sprint_id: 2fb86f01-d726-51d7-b8ad-2c941bb03465
sprint_title: 'bashy: tooling fixes found in ClassGo sprint 743 (conform shards, weave, todo)'
---

Found in ClassGo sprint 743: when a run exits non-zero, weave's 'wip(weave #N): work preserved' commit added an untracked manager-only notes file that the brief told the worker never to commit; the manager had to rewrite the branch. Fix: preserve only tracked changes plus files under the run's scope, or honor an exclude list (e.g. *NOTES*.txt, a .weaveignore); never auto-commit files outside the story scope.
