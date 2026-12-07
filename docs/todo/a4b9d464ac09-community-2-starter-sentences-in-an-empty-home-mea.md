---
id: a4b9d464ac09
kind: bug
title: 'community 2: starter sentences in an empty home: measure time and download, find the cause, set a budget'
seq: 3422
status: todo
priority: p1
created: 2026-12-07T12:46:36.656986Z
sprint: 808
sprint_id: 9aa3e2b0-dc9c-5f8b-9af0-b7aa785e6f86
sprint_title: 'Community foundations: measured reputation, cheap entry, lasting identity, and the first outside contribution'
---

Requirement 7 (cheap entry). Covers bashy todo 7100d31b: in Sprint 807 a first command in an empty home fetched the release source (120 MB) and Go modules and build cache (over 3 GB) with a dev build. Root cause first: which command triggers the fetch and the compile, and whether a release build does the same; classify product, test or environment. Then state a budget for the ten starter sentences (seconds and bytes) in an empty home with a release build, and a test or gate lane that fails when it is exceeded. Fix where the cause lives. Venue: a test host, not the dev box, for the release-build measurement.

## Relation to Sprints 801, 803 and 804 (review of 2026-12-07)

Boundary: this story is bashy's own starter commands in an empty home. A person's assistant being set up (install-agent --all in a fresh home) is Sprint 801 stories M3 (77268b53b1d9) and G3 (85bfbf8fd13d); both now carry the caution to keep the Go cache settings in an isolated home, and both will show the same download if they do not. A finding here should be posted on those two stories.
