---
id: 151b744f4afa
kind: bug
title: steward stop kills the agent before it is asked for its handoff note
seq: 3386
status: done
priority: p1
labels:
    - steward
created: 2026-12-03T08:14:21.843746Z
assignee: claude-opus5.5
sprint: 776
sprint_id: 60873d69-7da5-5da8-ae0a-2b28ec9a5fe5
sprint_title: 'Always-on steward: switchable agent, one chat door, shared agent memory'
closed: 2026-12-03T15:13:57.526338Z
closed_by: claude-opus5.5
---

Found in the sprint 776 real-agent test: stopping codex left only the mechanical note. Session log: 'agentpty: terminating subagent tree ... signal terminated forwarded from wrapper', then 'the agent was already gone — nothing to ask'. Root cause (product defect): stopStewardSession sends SIGTERM to the supervisor's process GROUP, and the agent is in that group; the in-process agentpty also forwards SIGTERM to the agent tree. So the agent died before the wrap-up asked it. On Windows a stop was a hard kill. Fix: a graceful stop goes through a control request file the supervisor polls (all OSes), so the wrap-up runs with the agent alive; the signal remains only as a fallback for a supervisor that does not pick the request up.
