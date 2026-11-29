---
id: d8f367eee915
kind: enhancement
title: Notify the sprint conductor when a story's weave run or lane job finishes
seq: 3354
status: wontfix
priority: p1
labels:
    - sprint-tooling
reporter: claude-opus5.5
created: 2026-11-29T08:49:50.33712Z
sprint: 753
sprint_id: 35c27020-5d9a-5b6e-9686-677f7fb93266
sprint_title: Sprint-flow tooling fixes from the Sprint 749 stall
closed: 2026-11-29T08:55:32.03217Z
---

Found in the Sprint 749 review (2026-11-29). The conductor's lane job (a background shell job in its own session) finished with results nobody read for about 2.5 h. A weave run reaching a terminal state (submitted, failed, abandoned, no-op) also did not reach the conductor as a message: run #22 ended and the conductor then sent rework to it.

Change: when a weave run that belongs to a sprint story reaches a terminal state, post one mb message to the sprint's conductor seat naming run, story, state, unmerged commits and the result file. Cover the lane-job case by documenting (kb runbook) that lane jobs run through a command whose exit posts the same kind of message, reusing whatever completion notifier exists; do not add a new verb if one fits (bashy shape first).

Acceptance: unit test: a run moving to each terminal state posts exactly one message to the conductor seat on the card; no message when the run has no sprint story. Regression: weave reaper and lifecycle tests.

Reconciled 2026-11-29 against Sprint 743 (delivered with the same bashy tools and shapeware procedures): WONTFIX: manager cause. weave wait already blocks until runs reach a terminal state, and worker posts reached the 749 conductor as turns. The lane job was the conductor's own background shell job in its agent harness, not a bashy job. The 743 conductor collected all five interrupted agy runs and finished them without any extra signal.
