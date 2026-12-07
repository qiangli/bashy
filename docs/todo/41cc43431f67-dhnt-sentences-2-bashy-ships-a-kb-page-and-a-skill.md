---
id: 41cc43431f67
kind: doc
title: 'dhnt sentences 2: bashy ships a kb page and a skill line that point every agent to the official list'
seq: 3410
status: done
priority: p1
created: 2026-12-07T11:24:37.059277Z
assignee: claude-fable5.2
sprint: 807
sprint_id: edee0a51-c252-505e-b769-8e682a39e4a2
sprint_title: 'dhnt sentences: a fixed set of sentences and words that agents of every vendor use with people and with each other'
closed: 2026-12-07T12:41:44.55939Z
closed_by: claude-fable5.2
---

A page in kb/defaults (reaches every user) with the official link, the ten-sentence short form and where the full list and word meanings are; the bashy skill opens with the link. The shipped copy names the version of the list it was taken from, for agents with no network. Follow the kb/defaults add recipe (remove journal.jsonl, restore index line 44). Check: bashy kb search 'sentences' finds it from a stock install; adapter and kb drift tests pass.
