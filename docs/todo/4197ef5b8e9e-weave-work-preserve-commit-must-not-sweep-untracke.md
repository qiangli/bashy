---
id: 4197ef5b8e9e
kind: bug
title: 'weave: work-preserve commit must not sweep untracked files the brief keeps untracked'
seq: 3350
status: done
priority: p1
labels:
    - weave
created: 2026-11-28T19:33:05.330261Z
assignee: codex-s757-manager
sprint: 757
sprint_id: 3b19c509-5667-5d5b-9128-8d5b5683cc72
sprint_title: bashy dogfood fixes and one shaping workflow (consolidates 748, 751, 753, 755)
closed: 2026-12-04T06:51:32.908243Z
closed_by: codex-s757-manager
---

Found in ClassGo sprint 743: when a run exits non-zero, weave's 'wip(weave #N): work preserved' commit added an untracked manager-only notes file that the brief told the worker never to commit; the manager had to rewrite the branch. Fix: preserve only tracked changes plus files under the run's scope, or honor an exclude list (e.g. *NOTES*.txt, a .weaveignore); never auto-commit files outside the story scope.

Required review correction on private Yoke 30aa41bc: runWeaveStart uses weavePreserveRunCommitAs on clean exits too. Restore established clean-exit auto-commit for unstaged new-only and mixed tracked+unstaged-new deliverables. Restrict tracked/staged filtering to failure/error/killed WIP. Test the real clean-exit path for both cases plus failed-run exclusions and forced salvage. Start in a private current-head Yoke worktree. Commit candidate locally before returning; no builds or foreign suites on dev host, no pins or pushes. Coordinator will arrange gate.

## Sprint 757 outcome

Accepted at Yoke 8caad09acd240f41398b94b28576cc942fc2ee4c, published through umbrella ce20e43bf. The approved Linux gate passed failed-run preservation, recursive submodule cleanup with excluded files preserved, preservation of worker-staged changes, forced salvage, and clean-exit auto-commit for both new-only and mixed changes.

Shared Yoke gate evidence SHA-256 `446a16a9b8ef1c5c5130b7f9512174ac137ef24f0f1367d367d25682c24b177d`.
