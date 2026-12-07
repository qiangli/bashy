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
