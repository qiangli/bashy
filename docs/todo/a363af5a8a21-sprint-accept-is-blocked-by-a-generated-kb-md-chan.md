---
id: a363af5a8a21
kind: bug
title: sprint accept is blocked by a generated KB.md change in a finished run's workspace, and weave abandon --force leaves that workspace alone bug p2
seq: 3451
status: todo
priority: p2
created: 2026-12-07T18:00:49.367532Z
---

Seen 2026-12-07 as Sprint 809/810 manager on runs bashy#30, #31 and #33 (muse and two codex workers). Each run's work was committed, graded and merged, yet sprint accept refused: workspace has 1 uncommitted/untracked file(s), commit, salvage, or bashy weave abandon N --force. The one file was KB.md with a one-line generated change the worker did not make on purpose. weave abandon N --force then prompts on stdin and, answered yes, reports: left alone: workspace dirty, untracked, or unreadable, so the fix the error names does not work. Reverting KB.md by hand in the workspace unblocked accept. Not root-caused: what rewrites KB.md in a workspace, and why --force does not force. Expected: a generated file does not count as unsaved work, and the named fix works without a prompt for an agent.
