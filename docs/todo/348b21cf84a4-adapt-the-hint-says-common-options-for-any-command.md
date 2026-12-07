---
id: 348b21cf84a4
kind: bug
title: 'adapt: the hint says ''common options for any command'' but adapt refuses any command without an adapter record, and names no next step'
seq: 3415
status: done
priority: p1
created: 2026-12-07T11:45:48.687474Z
closed: 2026-12-07T20:26:47.320861Z
---

Found by the dhnt sentence gate (Sprint 807). The hint engine prints: that command does not support --json directly, try bashy adapt --json -- CMD (common options for any command). bashy adapt --json -- ls and -- echo hi exit 125 with 'adapt: no adapter matches command'; bashy adapt --json -- git status says 'adapter git-status does not support --json'. So the hint sends agents to a command that fails for most inputs, and the failure names no fix (errors-say-how-to-fix rule). Expected: the hint is given only when an adapter with that option matches, or names what to do otherwise; the adapt error names the next command (bashy adapter list, or how to add one). Sentence D2 was withdrawn from the dhnt list for this. Check: a test per case.
