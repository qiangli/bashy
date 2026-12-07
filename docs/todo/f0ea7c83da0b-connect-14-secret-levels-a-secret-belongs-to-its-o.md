---
id: f0ea7c83da0b
kind: task
title: 'connect 14: secret levels: a secret belongs to its owner; a steward-level secret never reaches a worker agent''s session feature p1'
seq: 3442
status: assigned
created: 2026-12-07T13:40:55.086759Z
weave: 35
assignee: codex-gpt6.2-astra
sprint: 809
sprint_id: 26f045c7-76e7-5005-87c6-c130df37150b
sprint_title: 'Discover, connect, collaborate: one view and one step for every agent tool on a host'
---

Owner 2026-12-07: roles can carry a level of access bashy supports natively, starting with credentials; simple rule: attach the owner to a secret and let only that owner's agents reach it, so another owner's agent in the same circle cannot get it by accident; example levels: top secret for the steward only, secret for any agent of the owner. Keep it simple at first. Design: umbrella docs/design-circle-boundaries-for-agents.md, section 'Secrets: who may hold which'. A short read: the vault is per account and read with that account's token, so it is owner-scoped at the source; on a host any session of the owner that runs bashy secret env gets every value, with no levels. Inspect first, at source: how secret env, secret exec and the launch path project values into a session, how a session's role in the chain is known at that point, and what a member admitted to a host can reach (Sprint 801 story T2). First slice: two levels only, owner (default) and steward, as a mark on the secret; projection refuses a steward-level secret to a session that is not the steward or the person, with the cause and the next step; a test with fakes for worker, steward and another owner's agent. Not in the slice: more levels, bands as a key, rotation tooling.
