---
id: bd5958150c7a
kind: bug
title: 'skills tests fail on main: TestCommandDocsAvailable and TestDeskSkillDocumentedVerbsValid'
seq: 3418
status: todo
priority: p2
created: 2026-12-07T11:45:49.309547Z
---

Seen 2026-12-07 on bashy main at 3dccaa34 and with the SKILL.md change of Sprint 807 reverted, so not caused by it. TestCommandDocsAvailable: CommandNames() has names the wanted list lacks (the list in the test is stale). TestDeskSkillDocumentedVerbsValid: 'main module does not contain package github.com/qiangli/bashy/examples/desk/chart' (examples/desk is its own module). Root cause not investigated; venue was the dev box inside the umbrella workspace.
