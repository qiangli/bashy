---
id: cd1d006d2461
kind: feature
title: 'connect 2: connect: install-agent --all with no tool connects every installed tool after one confirmation'
seq: 3429
status: done
priority: p1
created: 2026-12-07T12:59:12.524268Z
assignee: claude-fable5.2
sprint: 809
sprint_id: 26f045c7-76e7-5005-87c6-c130df37150b
sprint_title: 'Discover, connect, collaborate: one view and one step for every agent tool on a host'
closed: 2026-12-07T17:46:02.008548Z
closed_by: claude-fable5.2
---

Today --all needs a tool name, so connecting a host is five commands and five confirmations. Deliver: bashy install-agent --all (no tool) lists the changes for every installed tool that has a missing supported part, asks once, then runs the existing per-tool --all for each; --dry-run prints the list only; --check reports every installed tool and exits 1 when any supported part is missing; --yes skips the prompt. A tool that is not installed is skipped and said so. --uninstall with no tool is refused with the per-tool command named (removal stays one tool at a time). Reuses dispatchInstallAgentAll and its state file; no new writer. Tests with fake tools on PATH in an isolated home. Caution kept from the existing code: codex's shell part changes the login shell; the confirmation list says so.
