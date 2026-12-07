---
id: 0796b5d074da
kind: spike
title: 'connect 3: collaborate: how a message reaches a running session, per tool (turn hook or stated fallback) for agy, muse and opencode'
seq: 3430
status: assigned
priority: p1
created: 2026-12-07T12:59:12.810364Z
weave: 32
assignee: agy-gemini4-carbon
sprint: 809
sprint_id: 26f045c7-76e7-5005-87c6-c130df37150b
sprint_title: 'Discover, connect, collaborate: one view and one step for every agent tool on a host'
---

The inbox turn hook exists for claude and codex only; install-agent reports hooks 'not supported' for agy, muse and opencode, so a message sent to one of those waits until the agent happens to run bashy inbox. Spike, per tool, at source and in the tool's current documentation: does it offer a session-start or per-turn hook, a plugin point, or a rules file that is read every turn. Deliver: one data row per tool in the parts table (hook kind, or the fallback and its limit), a hook writer where the tool has a real hook point, and the --check text saying which it is. No vendor branch in Go beyond the writers table pattern. Sprint 801 stories M3 and G3 prove the MCP and skill parts for muse and agy with real executables; this story is only the inbox channel.
