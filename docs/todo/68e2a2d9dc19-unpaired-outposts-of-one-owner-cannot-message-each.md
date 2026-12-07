---
id: 68e2a2d9dc19
kind: feature
title: 'unpaired outposts of one owner cannot message each other: direct chat needs a ticket the hosted plane signs; decide whether situation (b) should carry messages feature p1'
seq: 3453
status: done
priority: p1
created: 2026-12-07T19:27:18.10431Z
closed: 2026-12-07T22:53:37.627165Z
---

Found by Sprint 809 story 8 (f1128c0786e8), 2026-12-07; inspection in outpost docs/peer-chat-unpaired-proof.md (outpost 83b984bd). The owner's three situations were: (a) no outpost, (b) an unpaired outpost over the sphere, peer to peer, (c) paired with the hosted plane and satellites. In today's code (b) gives discovery only: an unpaired outpost browses the LAN and lists other outposts (bashy peer peers list), but the mesh that carries direct chat is built only when an access token is present, and every send first asks the hosted plane for a signed chat ticket that the receiver verifies against membership. So two unpaired outposts cannot exchange a message, and neither can two paired ones without the hosted plane answering. bashy's status view said otherwise and was corrected (bashy dba61b2e, sentence list 0.9). OWNER DECISION: should outposts of the same owner on one network be able to message each other with no hosted plane? If yes, it needs a trust basis that does not come from the hosted plane: for example a one-time local pairing between two outposts (a short code shown on one and typed on the other, or the SSH host keys the LAN inventory already verifies), a locally signed ticket bound to that trust, and the same receiver checks (identity, rate limit, one received row per message id). It must not weaken the paired path: a locally issued ticket is honoured only between outposts that were paired to each other locally, never as a substitute for membership in a circle. If no, situation (b) stays 'find, not message', and the docs and the illustration of the journey should say that pairing is what makes messaging between machines possible. The live two-host procedure for whichever answer is in the outpost document, section 'Two-host procedure'; it needs a pair of dedicated test hosts on one network, never the dev box.

## Owner decision, 2026-12-07

No: outposts must authenticate through the hosted plane to message each other. Closed as by design. The remaining check (the refusal names pairing as the fix) is on story f1128c0786e8.
