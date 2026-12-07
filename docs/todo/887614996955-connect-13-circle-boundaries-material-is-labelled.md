---
id: "887614996955"
kind: task
title: 'connect 13: circle boundaries: material is labelled with its audience and a send that would carry it outside is blocked feature p1'
seq: 3441
status: todo
created: 2026-12-07T13:19:46.094736Z
sprint: 809
sprint_id: 26f045c7-76e7-5005-87c6-c130df37150b
sprint_title: 'Discover, connect, collaborate: one view and one step for every agent tool on a host'
---

Owner 2026-12-07: like people, agents obey the hard boundaries of circles; a message is blocked if it contains material not intended for its recipients. Design note: umbrella docs/design-circle-boundaries-for-agents.md. A short read found reach enforced (recipient-not-in-circle, held posts, contacts scope allow and deny, access tiers) and flow not enforced: nothing labels material with the circle it is meant for or checks an outgoing message against one. Start with a full inspection at source of every send point and every store's scope, and record it here before code. First slice: (1) an audience label on room posts and kb pages, taken from the scope they already have; unlabelled means owner only; (2) one guard function at chat send and room post; (3) layer 2, a message that attaches, links or quotes labelled material is blocked unless the destination is inside its audience; (4) layer 3, for a circle marked hard: a session that read its material may send only to that circle or its own owner; (5) the block names the material, its circle, the destination and the next command; (6) release by the owner through an approval bound to the exact message, logged. Tests on fakes: allowed, blocked by reference, blocked by the session rule, released by approval, agent cannot release for itself. Waits on the owner's decisions listed in the note (hard circles, hold or block, the host board, default audiences). Not in the slice: verbatim matching and a model judge (layers 4 and 5), which catch but do not guarantee.

## Added 2026-12-07 (owner): blocks are reported to the chain of command

Every block raises an alert up the chain of command (manager, steward, person) through the existing notification path (bashy notify; bashy team chain for the route): sender, destination, the rule that blocked, the material by reference only, and whether a release was requested. The alert never carries the blocked content. Repeated blocks by one agent collapse into one alert with a count. Inspect bashy notify and its routes before choosing how it is raised. Add to the tests: a block produces exactly one alert to the first link of the chain, without the content; a second identical block updates the count.

## Added 2026-12-07 (owner): the supervisor takes the remedial action

The blocked agent does not choose the remedy. The next link up its chain of command does, with existing verbs: steer the agent (bashy chat steer), narrow its contact scope (bashy contacts scope deny), stop its session, or escalate; the action taken is recorded with the alert, and an alert nobody acts on moves up one step like an approval request. Releasing material across a boundary stays with the person unless they delegated the access risk (bashy approve delegate --allow-risk). In the first slice: the alert carries the list of remedial commands for the supervisor, and a test shows that the blocked agent's own attempt to release or to widen its scope is refused. Inspect how approval hops and steward escalation time out before building the hand-up.
