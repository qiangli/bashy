---
id: 66b5172b542e
kind: bug
title: sprint instruct to a sprint with a live non-foreman conductor launches a second managed manager on the conductor's seat
seq: 3368
status: todo
priority: p1
labels:
    - sprint
created: 2026-11-30T22:10:04.075298Z
---

Seen 2026-11-30 22:08:26Z.
- **Situation:** Sprint 758 had a live conductor (claude-opus5.5, a Claude Code session) holding the lease, refreshed every 15 min by sprint take.
- **What happened:** the Sprint 766 manager (codex-gpt6-astra) delivered a coordination question with 'sprint instruct 758'. bashy launched 'foreman serve sprint-758-manager' plus a headless claude (--dangerously-skip-permissions, claude-opus-5-5) bound to the claude-opus5.5 seat. The live conductor's own 'mb send --as claude-opus5.5' was then refused: the seat was held by the foreman.
- **Fallout:** killed with kill -9 within ~1 min; it had made no changes. Evidence: ~/.bashy/foreman/sprint-758-manager/{history.jsonl,transitions,log}.
- **Expected:** when a live, non-foreman conductor holds the sprint lease, instruct (and mail to conductor:N) delivers to that conductor's mailbox and never launches a managed session or takes the seat. Launching should require no live lease holder, or an explicit --launch with an override reason.
- **Related usability gaps:**
  - a sender cannot reach a family name (codex-gpt6-astra matched 2 instances) without knowing the seat (conductor:766);
  - the 1024-byte cap forced a split reply.
