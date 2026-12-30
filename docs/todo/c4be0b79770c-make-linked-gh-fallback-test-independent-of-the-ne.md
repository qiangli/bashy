---
id: c4be0b79770c
kind: test
title: Make linked gh fallback test independent of the network
seq: 3553
status: todo
priority: p1
created: 2026-12-30T06:52:30.430678Z
sprint: 997
sprint_id: 198307fa-c116-54cd-8718-04b1a873bf51
sprint_title: Release v1.0.0-rc.64
---

TestOptionalExtAdaptersRootOverrides must verify linked fallback without calling GitHub or depending on API rate limits. Use an unpinned GH_VERSION and assert the fail-closed checksum diagnostic with a dead proxy; demonstrate that broken fallback makes the test fail.
