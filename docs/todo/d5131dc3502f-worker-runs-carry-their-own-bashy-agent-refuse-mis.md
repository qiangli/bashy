---
id: d5131dc3502f
kind: bug
title: Worker runs carry their own BASHY_AGENT; refuse mismatched Agent trailers inside a run
seq: 3359
status: todo
priority: p2
labels:
    - sprint-tooling
reporter: claude-opus5.5
created: 2026-11-29T08:49:51.632258Z
sprint: 753
sprint_id: 35c27020-5d9a-5b6e-9686-677f7fb93266
sprint_title: Sprint-flow tooling fixes from the Sprint 749 stall
---

Found in the Sprint 749 review (2026-11-29). Worker codex-gpt6-luna's M0b commits (yoke cb199aea, 9c55c4e5, 41f00415) carry Agent: codex-85af6304, the conductor's identity, although the story assignee was codex-gpt6-luna. The conductor caught it by hand at review. Likely cause, not verified: the conductor's BASHY_AGENT reached the worker's environment.

Code inspected: yoke pkg/weave/sprint_commit_attribution.go compares the story assignee with the found identity but only warns unless BASHY_SPRINT_ENFORCE=must.

Change: first verify the cause (how weave assign builds the worker environment). If BASHY_AGENT leaks, set it to the worker's own identity in the run environment. Then, for commits made inside a weave run workspace, refuse a mismatched Agent trailer (the run's identity is known), keeping the existing logged override.

Acceptance: unit tests: a worker run environment carries its own BASHY_AGENT; a mismatched Agent trailer in a run workspace is refused with the override named; outside a run the current warn behaviour is unchanged. Regression: weave_commit_identity tests.
