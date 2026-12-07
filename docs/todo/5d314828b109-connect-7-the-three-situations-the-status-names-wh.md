---
id: 5d314828b109
kind: feature
title: 'connect 7: the three situations: the status names which one this host is in and what discover and message mean there'
seq: 3434
status: done
priority: p1
created: 2026-12-07T13:03:20.682949Z
assignee: claude-fable5.2
sprint: 809
sprint_id: 26f045c7-76e7-5005-87c6-c130df37150b
sprint_title: 'Discover, connect, collaborate: one view and one step for every agent tool on a host'
closed: 2026-12-07T17:46:03.223983Z
closed_by: claude-fable5.2
---

Owner 2026-12-07: discover, connect and collaborate must hold in three situations: (a) no outpost, (b) an unpaired outpost, peer to peer over the sphere, (c) an outpost paired with the hosted plane and satellites. Inspection: (a) is served by the host's own verbs (bashy agent list, whois, mb, inbox, claim); (b) by bashy peer peers and bashy peer chat, which pass through to outpost; (c) by contacts, bashy chat recipient, chat send and meet through the hub. Nothing tells an agent which situation it is in or which of these applies; bashy outpost check --json already knows whether outpost is installed and paired. Deliver: the status view (story 1) gains one line and one JSON field naming the situation (none, peer, paired) with, for each of 'find agents elsewhere' and 'message one', the command that works here or the step that unlocks it; a cross-machine command used in situation (a) fails with that step named. Data, not a new mechanism. Tests with a fake outpost check.
