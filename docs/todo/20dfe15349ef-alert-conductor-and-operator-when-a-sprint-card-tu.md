---
id: 20dfe15349ef
kind: enhancement
title: Alert conductor and operator when a sprint card turns STAGNANT
seq: 3353
status: todo
priority: p1
labels:
    - sprint-tooling
reporter: claude-opus5.5
created: 2026-11-29T08:49:50.078726Z
sprint: 753
sprint_id: 35c27020-5d9a-5b6e-9686-677f7fb93266
sprint_title: Sprint-flow tooling fixes from the Sprint 749 stall
---

Found in the Sprint 749 review (2026-11-29). The interactive conductor started an M3 Linux lane job at 21:46 PST and was not woken when it finished; it next acted at 00:24 PST when the operator typed "status" (about 2.5 h idle, no worker or lane active). Worker mb posts do reach the conductor as turns; job completion does not.

Code inspected: yoke pkg/weave/weave_story_report.go prints "STAGNANT: primary metric did not move across two checkpoints" in `sprint show` only; the card's resources line showed 0 alerts. Nothing notifies the conductor or the operator.

Change: when a sprint card turns STAGNANT (existing computation, no new metric), post one alert to the conductor seat and the operator inbox (`bashy inbox`), deduplicated per stagnant interval, with the card's next story and the last checkpoint time. Reuse the existing alert/notify path; no new command.

Acceptance: a unit test drives two flat checkpoints and asserts one alert to conductor and operator, none on the third flat checkpoint, a new one after movement then stagnation. Regression: existing weave_story_report tests.
