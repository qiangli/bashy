---
id: 7609d730bab9
kind: task
title: 'steward stop: the note request reached codex garbled, so no handoff note was written'
seq: 3388
status: done
priority: p1
created: 2026-12-03T15:25:54.700081Z
closed: 2026-12-03T15:27:06.129181Z
---

Seen 2026-12-03 on the dev box (steward codex-gpt6-astra, epoch 4). steward stop asked for the note at 15:23:00Z; the agent replied in 7 s 'I haven't run a handoff ... Which handoff command does ...' and bashy wrote the MECHANICAL fallback note.

Root cause (from the codex session transcript): chat.Session.Say prepends the pending coordination inbox (bus.PreparePrepend) to every steer. The STAND DOWN instruction (~1.1 KB, multi-line) went in behind a ~600-byte '## Coordination input' block; codex's input box received the block plus only the tail of the instruction ('...sts.  Do NOT release the seat ... Reply when the handoff command has run.'), so it never saw the handoff command. The 00:37 switch, with no pending mail, got a real note.

Fix (adhoc): if no note landed after the first ask, ask once more with a short single-line instruction (the inbox was committed by the first Say, so the retry goes in clean), and log that it did. Follow-up worth considering in yoke: let a host send a steer without the inbox preamble, and find why codex drops the middle of a long typed multi-line steer.
