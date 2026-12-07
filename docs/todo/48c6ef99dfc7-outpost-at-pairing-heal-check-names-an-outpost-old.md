---
id: 48c6ef99dfc7
kind: feature
title: 'outpost at pairing: heal check names an outpost older than the release and the approved command that brings it level'
seq: 3406
status: done
priority: p2
labels:
    - heal
    - outpost
    - onboarding
reporter: claude
created: 2026-12-07T07:05:44.746775Z
assignee: claude-fable5.2
sprint: 806
sprint_id: 95b3c08c-a27e-5b21-8122-69fb9b0ad222
sprint_title: 'bashy: self-heal for agents — broken default commands repair themselves, one heal command says what is wrong and what to run'
closed: 2026-12-07T08:54:37.743435Z
closed_by: claude-fable5.2
---

Sprint 806 story 3 (owner 2026-12-06). An outpost that was never paired gets no hosted rollout and is skipped by bashy self update. Before pairing, the agent must learn it is old and, with the person's approval, bring it level. Use what exists: bashy outpost check already compares the installed outpost with the release; self heal surfaces that row and the command, and onboard points at it before pairing. Open: no public verb was found that reports the outpost version the hosted plane expects; if one exists, the row should compare against it.
