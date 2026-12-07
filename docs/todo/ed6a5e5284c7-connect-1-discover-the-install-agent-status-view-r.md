---
id: ed6a5e5284c7
kind: bug
title: 'connect 1: discover: the install-agent status view reports every part per tool and names the next command'
seq: 3428
status: done
priority: p1
created: 2026-12-07T12:59:12.221176Z
assignee: claude-fable5.2
sprint: 809
sprint_id: 26f045c7-76e7-5005-87c6-c130df37150b
sprint_title: 'Discover, connect, collaborate: one view and one step for every agent tool on a host'
closed: 2026-12-07T17:46:00.946472Z
closed_by: claude-fable5.2
---

Inspection 2026-12-07 (bashy 5605ce43, dev box): bashy install-agent with no tool prints 'wired + check OK' for claude, opencode, agy, muse and codex, and --json says wired:true, while install-agent TOOL --all --check reports mcp missing for all five and hooks missing for claude and codex. 'wired' means the shell part only, so an agent reading the status concludes everything is connected. Deliver: each status row carries parts (shell, mcp, hooks, skill: wired, missing or not supported), connected (every supported part wired) and next (the command that connects it); the envelope carries next_step. Additive to bashy-install-agent-v1: name, installed and wired keep their meaning. The text view shows the parts and the connect command. Tests in an isolated home with fake tools. Not here: sign-in state (bashy agent workers has it; story 5).
