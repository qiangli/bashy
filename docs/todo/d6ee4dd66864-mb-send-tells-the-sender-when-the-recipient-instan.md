---
id: d6ee4dd66864
kind: enhancement
title: mb send tells the sender when the recipient instance has ended
seq: 3355
status: todo
priority: p1
labels:
    - sprint-tooling
reporter: claude-opus5.5
created: 2026-11-29T08:49:50.603959Z
sprint: 753
sprint_id: 35c27020-5d9a-5b6e-9686-677f7fb93266
sprint_title: Sprint-flow tooling fixes from the Sprint 749 stall
---

Found in the Sprint 749 review (2026-11-29). At 21:41 PST the conductor sent an M0b rework request to worker instance codex-gpt6-luna after its weave run #22 had ended. mb queued it silently ("a post to an agent that is not running waits on the board"), so nobody acted on it and the conductor never reassigned the story.

Change: `bashy mb send` reports to the sender whether the recipient is live (delivered now), queued for a known seat that will read later, or addressed to an instance whose session/run has ended. For an ended instance, say so on stderr and in --json (field delivery: ended), and name the story/run it held if known. Posting still succeeds (the board is append-only); this is sender feedback only.

Acceptance: unit tests for the three delivery outcomes, including an instance id whose weave run is terminal. Regression: existing mb send tests.
