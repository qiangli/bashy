---
id: 31424eae521a
kind: feature
title: 'outpost: a public verb that reports the outpost version the hosted plane expects'
seq: 3408
status: todo
priority: p2
labels:
    - outpost
    - heal
reporter: claude
created: 2026-12-07T08:54:44.7654Z
---

Sprint 806 story 48c6ef99dfc7 needs it. Today bashy outpost check compares the installed outpost with the latest public release. The owner's rule (2026-12-06) is that outpost versions follow the hosted plane for compatibility, so before pairing the agent should compare with the version the hosted plane expects and fetch or build exactly that one. No public CLI or MCP call returning that version was found in bashy, yoke or outpost. If one exists, wire it into the outpost row of bashy self heal and into bashy outpost check; if not, define it on the public wire contract. Owner said one exists: confirm its name.
