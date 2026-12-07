---
id: e3f6d4c0c27b
kind: enhancement
title: 'connect 5: one view: sign-in state and identity beside the parts, and a self heal row for agent tools'
seq: 3432
status: done
priority: p2
created: 2026-12-07T12:59:13.383421Z
assignee: claude-fable5.2
sprint: 809
sprint_id: 26f045c7-76e7-5005-87c6-c130df37150b
sprint_title: 'Discover, connect, collaborate: one view and one step for every agent tool on a host'
closed: 2026-12-07T18:00:23.008722Z
closed_by: claude-fable5.2
---

After story 1 the status view shows parts; sign-in state is a separate command (bashy agent workers, which lists four of the five tools: opencode is absent) and the identity a session would act under is a third (bashy agent whoami). Deliver: an opt-in flag on the status view that adds sign-in state per tool from the existing worker probe (it can take seconds, so not by default), opencode added to the worker table or its absence explained, and one row in bashy self heal check: 'agent tools: N installed, M not fully connected', next = the connect command.
