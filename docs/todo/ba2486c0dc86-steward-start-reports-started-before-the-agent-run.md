---
id: ba2486c0dc86
kind: bug
title: steward start reports started before the agent runs; no launch check before the seat
seq: 3387
status: done
priority: p1
labels:
    - steward
created: 2026-12-03T08:14:23.346304Z
assignee: claude-opus5.5
sprint: 776
sprint_id: 60873d69-7da5-5da8-ae0a-2b28ec9a5fe5
sprint_title: 'Always-on steward: switchable agent, one chat door, shared agent memory'
closed: 2026-12-03T15:14:00.850574Z
closed_by: claude-opus5.5
---

Found in the sprint 776 real-agent test: 'steward start --agent-from-config' printed 'steward started: muse-spark1.3' while the detached supervisor then failed: 'refusing to launch "muse" with --yolo' (the unsafe-launch guard). Root cause (product defect): start reported success when it spawned the supervisor, not when the agent was running, and nothing checked the launch before claiming the seat. Fix: start (and the in-place switch) run chat.PreflightStart before touching the seat or the incumbent, and start waits for the supervisor to record the agent live (AgentLiveAt) or exit, printing the log tail on failure. Accepting the unsafe launch for muse/ycode stays the operator's decision (BASHY_ALLOW_UNSAFE_AGENT_LAUNCH=1 or a container).
