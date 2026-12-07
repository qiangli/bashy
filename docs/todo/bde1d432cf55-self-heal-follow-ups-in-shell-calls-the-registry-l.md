---
id: bde1d432cf55
kind: task
title: 'self-heal follow-ups: in-shell calls, the registry leak, a pin-relative script path, a test for the script'
seq: 3407
status: todo
priority: p2
labels:
    - heal
reporter: claude
created: 2026-12-07T08:54:44.548653Z
---

Left open by Sprint 806 (umbrella docs/sprint-806-master-execution-plan.md):
1. healRegisteredScript runs only in runRegisteredFrontDoor. A registered command called from inside a shell script goes through the in-shell handler and is not healed.
2. Trace what registered default commands from a temporary BASHY_HOME into the real registry on 2026-11-12 (two tmp.* directories), and isolate it.
3. Record a default's script relative to the release source and resolve it at run time, so a moved home cannot leave a dead path.
4. examples/self-heal/self-heal.bsh has no automated test: add one with a fake bashy, as examples/defaults does. Cover the rows, next_step, and that fix without flags never replaces a binary.
5. The release-source row reports only presence. When the source is at a different commit from the binary, bashy prints the cause and the src upgrade command on each adapter call; the row should carry the same command.
