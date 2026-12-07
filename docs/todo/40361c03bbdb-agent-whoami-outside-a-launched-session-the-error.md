---
id: 40361c03bbdb
kind: bug
title: 'agent whoami: outside a launched session the error names no fix'
seq: 3416
status: todo
priority: p2
created: 2026-12-07T11:45:48.887894Z
---

Found by the dhnt sentence gate (Sprint 807). In a plain shell bashy agent whoami exits 1 with 'agent identity unavailable: no launcher-stamped agent identity' and no next step. Sentence A6 of the dhnt list teaches this command to agents of every vendor; one that was not started through bashy gets a dead end. Expected: the error names the command or setting that gives the session an identity. The gate checks A6 for form only until then.
