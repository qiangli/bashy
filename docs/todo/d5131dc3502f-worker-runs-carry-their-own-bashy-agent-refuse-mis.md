---
id: d5131dc3502f
kind: bug
title: Worker runs carry their own BASHY_AGENT; refuse mismatched Agent trailers inside a run
seq: 3359
status: wontfix
priority: p2
labels:
    - sprint-tooling
reporter: claude-opus5.5
created: 2026-11-29T08:49:51.632258Z
sprint: 757
sprint_id: 3b19c509-5667-5d5b-9128-8d5b5683cc72
sprint_title: bashy dogfood fixes and one shaping workflow (consolidates 748, 751, 753, 755)
closed: 2026-12-04T07:11:44.105651Z
---

Found in the Sprint 749 review (2026-11-29). Worker codex-gpt6-luna's M0b commits (yoke cb199aea, 9c55c4e5, 41f00415) carry Agent: codex-85af6304, the conductor's identity, although the story assignee was codex-gpt6-luna. The conductor caught it by hand at review. Likely cause, not verified: the conductor's BASHY_AGENT reached the worker's environment.

Code inspected: yoke pkg/weave/sprint_commit_attribution.go compares the story assignee with the found identity but only warns unless BASHY_SPRINT_ENFORCE=must.

Change: first verify the cause (how weave assign builds the worker environment). If BASHY_AGENT leaks, set it to the worker's own identity in the run environment. Then, for commits made inside a weave run workspace, refuse a mismatched Agent trailer (the run's identity is known), keeping the existing logged override.

Acceptance: unit tests: a worker run environment carries its own BASHY_AGENT; a mismatched Agent trailer in a run workspace is refused with the override named; outside a run the current warn behaviour is unchanged. Regression: weave_commit_identity tests.

Reconciled 2026-11-29 against Sprint 743 (delivered with the same bashy tools and shapeware procedures): KEEP: tooling gap, seen across managers. Sprint 743 shows the same class under different managers: commit attribution warnings for 'found identity unknown' (19:35-19:36 PST 11-28) and 'agy+2' (20:31 and 20:45 PST), and the weave merge commits 1c37a29, 5957625, 5edc382, 1f097d9 and 16bb7dc carry no Agent trailer. Add to scope: weave pull's own merge commit carries the run's Agent trailer.

## Consolidated 2026-11-29 (Sprint 757): absorbs 1aeb5766b2c1 (Sprint 751)

The same defect class was filed from Sprint 750. Added to scope, root cause first for each:
- `sprint assign --agent <binding>` registered the story holder as a different name than the binding (a conductor seat), so `sprint submit --as <binding>` was refused.
- Workers of one vendor wrote Agent trailers naming other seats or another vendor's tool; codex and claude workers wrote correct ones.
- `sprint assign --agent <clone>` resolved to its busy parent and was refused as double-booked.

Added acceptance: after `sprint assign --agent B`, the story holder is B, the run environment carries B, and `sprint submit --as B` is accepted (unit test). The clone-to-parent case gets a recorded cause and either a fix or a clear refusal message naming the parent.

## Sprint 757 outcome

The operator closed Sprint 757 after accepting the six P1 deliveries. This remaining P2/P3 story is closed as wontfix by the operator's scope decision. No implementation or delivery was accepted for this story.
