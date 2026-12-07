---
id: acbeb055b50f
kind: bug
title: 'TestSkillHelpGoldens/mcp is red at head: the mcp skill-help golden no longer matches'
seq: 3397
status: todo
priority: p2
labels:
    - test
created: 2026-12-07T06:09:20.043527Z
---

Seen 2026-12-06 at bashy 34ac045f while changing docs only: 'go test ./internal/agentos -run TestSkillHelpGoldens' fails in the mcp case ('skill golden mcp changed') with and without the docs change, so the cause is an earlier change to the mcp command's help that did not refresh internal/agentos/testdata/skillhelp/mcp.skill. Not bisected. Fix: find that commit, confirm the new help is intended, then refresh the golden with BASHY_UPDATE_SKILL_GOLDEN=1.
