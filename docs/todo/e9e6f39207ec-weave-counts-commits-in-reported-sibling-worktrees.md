---
id: e9e6f39207ec
kind: bug
title: weave counts commits in reported sibling worktrees; clean-base resume without the prior diff
seq: 3357
status: wontfix
priority: p2
labels:
    - sprint-tooling
reporter: claude-opus5.5
created: 2026-11-29T08:49:51.119326Z
sprint: 753
sprint_id: 35c27020-5d9a-5b6e-9686-677f7fb93266
sprint_title: Sprint-flow tooling fixes from the Sprint 749 stall
closed: 2026-11-29T08:55:33.814829Z
---

Found in the Sprint 749 review (2026-11-29). Weave run states misled the conductor and the reviewer:
- #21 (M3 recovery) shows no-op with 0 commits although it produced commit 77d1f077, because the worker committed in a sibling worktree outside its weave workspace (as its brief told it to).
- #22 (M0b) shows failed although the worker delivered clean committed candidates in two worktrees.
- #18 (agy, 40-minute cap) ended with uncommitted edits; the recovery brief then copied that whole diff into the next run, carrying its over-wide scope forward.

Change: weave records commits a run makes in worktrees it created or reported (branch names in the result) and counts them in status/salvage; terminal state words distinguish "ended with delivered commits" from a real failure. Salvage/resume gets an option to start from a clean base with the prior run's notes and result as context but not its diff.

Acceptance: unit tests for a run that commits in a reported sibling worktree (status shows the commits, state not no-op) and for clean-base resume (workspace has the notes, not the diff). Regression: weave status/salvage tests.

Reconciled 2026-11-29 against Sprint 743 (delivered with the same bashy tools and shapeware procedures): WONTFIX: manager cause. Sprint 743's workers committed inside their weave workspaces, and weave merged runs #33-#37 cleanly even after agy interrupted them. The 749 briefs told workers to commit in sibling worktrees outside the workspace, which is why #21 showed no-op; the over-wide M0b scope came from the conductor's recovery brief, not from weave.
