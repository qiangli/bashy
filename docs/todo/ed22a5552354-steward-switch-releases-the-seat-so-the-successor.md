---
id: ed22a5552354
kind: bug
title: steward switch releases the seat, so the successor cannot start without a fresh attended claim
seq: 3385
status: done
priority: p1
labels:
    - steward
created: 2026-12-03T07:48:23.063248Z
assignee: claude-opus5.5
sprint: 776
sprint_id: 60873d69-7da5-5da8-ae0a-2b28ec9a5fe5
sprint_title: 'Always-on steward: switchable agent, one chat door, shared agent memory'
closed: 2026-12-03T15:14:29.354625Z
closed_by: claude-opus5.5
---

Found in the sprint 776 real-agent test. 'switch to muse' in the private chat ran 'bashy steward switch muse-spark1.3'. The stop path released the seat (the supervisor releases on stop unless --keep-seat). The successor start then needed a fresh ATTENDED claim, which a switch started from chat cannot provide, so the switch failed and left the host with no steward until someone claimed again. Recovery in the test: the operator (via the agent) re-claimed epoch 3 and ran steward start --agent-from-config, which picked muse from the saved setting; muse resumed and answered from the private chat history. A fix touches the seat's authority rules (episode-bound seat, no unattended acquisition), so it needs an operator decision first. Options: (a) switch swaps the backing agent INSIDE the running supervisor, keeping its seat and episode (smallest, no authority change); (b) keep-seat on stop plus an episode handover the seat accepts; (c) leave it and document that switch needs an attended claim.
