---
id: a954c5227b52
kind: refactor
title: sprint memory reads weave queue.json directly; use an exported weave card accessor
seq: 3383
status: todo
priority: p3
labels:
    - memory
created: 2026-12-03T03:36:20.774843Z
---

Sprint 776 M3 (bashy cd575f86) internal/agentos/sprint_memory.go decodes the sprint store's queue.json to get a card's uuid/continuity/contact because pkg/weave exports no accessor. Add weave.SprintCard(id)/(uuid) in yoke and switch sprintMemorySources + lookupSprintCardForMemory to it, so a weave schema change cannot silently empty role briefs.
