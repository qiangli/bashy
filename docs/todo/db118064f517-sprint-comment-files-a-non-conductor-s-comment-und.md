---
id: db118064f517
kind: bug
title: sprint comment files a non-conductor's comment under the conductor's name
seq: 3360
status: wontfix
priority: p2
labels:
    - sprint-tooling
reporter: claude-opus5.5
created: 2026-11-29T09:11:21.402583Z
sprint: 757
sprint_id: 3b19c509-5667-5d5b-9128-8d5b5683cc72
sprint_title: bashy dogfood fixes and one shaping workflow (consolidates 748, 751, 753, 755)
closed: 2026-12-04T07:11:55.116829Z
---

Found 2026-11-29. The operator's decision comment on Sprint 749 (09:00Z), posted by claude-opus5.5 with BASHY_AGENT=claude-opus5.5 and no --author, was recorded as author codex-85af6304, the lease holder at the time. An operator or reviewer decision then reads as the conductor's own.

Code inspected: yoke pkg/weave/weave_story.go newWeaveStoryCommentCmd resolves the author with weaveStoryConductorName(s, author). With no --author it returns s.Owner, then the live lease holder, and only then the caller's identity (weaveConductorIdentity), so any caller who is not the conductor is filed under the conductor. The --author flag help says "default $WEAVE_CONDUCTOR/$WEAVE_AGENT", which the code does not do. (The fallback was added so a conductor's comment is not filed as the literal "conductor"; keep that.)

Change: for sprint comment, use --author when given, else the caller's own identity (BASHY_AGENT / the resolved session identity), else today's conductor fallback. Make the flag help match. Check the other thread writers that call weaveStoryConductorName (checkpoint, note, decision) for the same mix-up; change only those a non-conductor can call.

Acceptance: unit tests: comment by a non-conductor with BASHY_AGENT set records that identity; comment by the lease holder with no identity set still records the holder; --author wins. Regression: existing weave_story comment/checkpoint tests.

## Sprint 757 outcome

The operator closed Sprint 757 after accepting the six P1 deliveries. This remaining P2/P3 story is closed as wontfix by the operator's scope decision. No implementation or delivery was accepted for this story.
