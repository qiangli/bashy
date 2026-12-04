---
id: a874292d0531
kind: bug
title: 'weave isolation: classify foreign submodule commits as foreign, not a violation'
seq: 3358
status: wontfix
priority: p3
labels:
    - sprint-tooling
reporter: claude-opus5.5
created: 2026-11-29T08:49:51.37587Z
sprint: 757
sprint_id: 3b19c509-5667-5d5b-9128-8d5b5683cc72
sprint_title: bashy dogfood fixes and one shaping workflow (consolidates 748, 751, 753, 755)
closed: 2026-12-04T07:11:32.995633Z
---

Found in the Sprint 749 review (2026-11-29). Every Sprint 749 weave run (#18-#22) is flagged ISOLATION VIOLATED, blocking `weave pull` without --force. The live umbrella checkout's bashy gitlink moved because another session committed Sprint 743 docs into the shared bashy checkout, not because any run escaped its workspace.

Code inspected: yoke pkg/weave/weave_isolation.go weaveIsolationCheck already ignores story-store paths; a changed gitlink or submodule tree counts as an escape regardless of who changed it.

Change: when the only escaped path is a submodule gitlink/tree and the new submodule commits carry provenance trailers of a different sprint/story or agent than the run, classify them as foreign changes (reported, not a violation), as story-store paths are today. A change with no trailers, or by the run's own agent, stays a violation.

Acceptance: unit tests for the foreign-trailer case (not violated, listed as foreign) and the own-agent and untrailered cases (violated). Regression: existing weave isolation tests.

Reconciled 2026-11-29 against Sprint 743 (delivered with the same bashy tools and shapeware procedures): KEEP at p3: tooling gap, low cost. A different sprint's commits (743 docs in the shared bashy checkout, against the 'bashy weave list before committing in a shared checkout' practice) flagged every 749 run. The guard flagged a real outside change correctly; classifying commits with foreign provenance trailers would stop one sprint's slip from blocking another sprint's pulls. Not a cause of the 749 stall.

## Sprint 757 outcome

The operator closed Sprint 757 after accepting the six P1 deliveries. This remaining P2/P3 story is closed as wontfix by the operator's scope decision. No implementation or delivery was accepted for this story.
