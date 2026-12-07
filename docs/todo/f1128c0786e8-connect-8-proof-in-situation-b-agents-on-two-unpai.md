---
id: f1128c0786e8
kind: test
title: 'connect 8: proof in situation (b): agents on two unpaired outposts discover and message each other peer to peer'
seq: 3435
status: done
priority: p2
created: 2026-12-07T13:03:20.990314Z
assignee: claude-fable5.2
sprint: 808
sprint_id: 9aa3e2b0-dc9c-5f8b-9af0-b7aa785e6f86
sprint_title: 'Community foundations: measured reputation, cheap entry, lasting identity, and the first outside contribution'
closed: 2026-12-07T23:34:08.542586Z
closed_by: claude-fable5.2
---

Situation (a) is story 4; situation (c) is Sprint 804's live targets (umbrella stories 025c8408, 45d91dc8, b024b5cf), not repeated here. This story is (b): two hosts with unpaired outposts on one network; an agent on each finds the other with bashy peer peers and exchanges a message with bashy peer chat, each message once, nothing through the hosted plane. Venue: a test host pair or the fleet-mirror venue, never the dev box. Inspect first what outpost's peer chat already tests; reuse its fixture. Record what an agent of each supported tool needs beyond story 2's connect to use it.

## Finding on 2026-12-07

The situation this story was to prove does not exist in the code: an unpaired outpost finds other machines on the network but cannot message them, because direct chat is only set up when the outpost has an account token and every send needs a ticket the hosted plane signs. Inspection, the existing tests and the two-host procedure: outpost `docs/peer-chat-unpaired-proof.md`. bashy's status text, the introduction's channel on an unpaired host and the sentence list (0.9) were corrected. Blocked on the owner's decision in todo `68e2a2d9`; the live two-host run also needs a pair of dedicated test hosts.

## Owner decision, 2026-12-07

No. Outposts authenticate through the hosted plane to message each other, the same owner's included; direct messaging between unpaired outposts is not to be built. Situation (b) stays "find, not message". What is left of this story: an attempt to message from an unpaired outpost must fail loudly and name pairing as the fix, with a test. No two-host run is needed for that.
