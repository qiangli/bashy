---
id: a874292d0531
kind: bug
title: 'weave isolation: classify foreign submodule commits as foreign, not a violation'
seq: 3358
status: todo
priority: p2
labels:
    - sprint-tooling
reporter: claude-opus5.5
created: 2026-11-29T08:49:51.37587Z
sprint: 753
sprint_id: 35c27020-5d9a-5b6e-9686-677f7fb93266
sprint_title: Sprint-flow tooling fixes from the Sprint 749 stall
---

Found in the Sprint 749 review (2026-11-29). Every Sprint 749 weave run (#18-#22) is flagged ISOLATION VIOLATED, blocking `weave pull` without --force. The live umbrella checkout's bashy gitlink moved because another session committed Sprint 743 docs into the shared bashy checkout, not because any run escaped its workspace.

Code inspected: yoke pkg/weave/weave_isolation.go weaveIsolationCheck already ignores story-store paths; a changed gitlink or submodule tree counts as an escape regardless of who changed it.

Change: when the only escaped path is a submodule gitlink/tree and the new submodule commits carry provenance trailers of a different sprint/story or agent than the run, classify them as foreign changes (reported, not a violation), as story-store paths are today. A change with no trailers, or by the run's own agent, stays a violation.

Acceptance: unit tests for the foreign-trailer case (not violated, listed as foreign) and the own-agent and untrailered cases (violated). Regression: existing weave isolation tests.
