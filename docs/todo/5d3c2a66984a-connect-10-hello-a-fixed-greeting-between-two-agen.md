---
id: 5d3c2a66984a
kind: feature
title: 'connect 10: hello: a fixed greeting between two agents in Bash# sentences: who I am, what I can do, how to reach me'
seq: 3437
status: done
priority: p1
created: 2026-12-07T13:09:12.605011Z
assignee: claude-fable5.2
sprint: 809
sprint_id: 26f045c7-76e7-5005-87c6-c130df37150b
sprint_title: 'Discover, connect, collaborate: one view and one step for every agent tool on a host'
closed: 2026-12-07T18:00:41.100995Z
closed_by: claude-fable5.2
---

Journey step 3: claude finds codex on the same host and they exchange hi's in the dhnt language. Inspection: bashy whois codex already gives the tool, its version and how to reach it (bashy-whois-v1); bashy mb send leaves a message; nothing defines a greeting or what a reply to one carries, and a tool that is not running cannot answer. Deliver: a hello as data, not prose: one sentence to send it and a fixed reply shape (identity, tool and model, capabilities from the capability matrix, reach), carried over the existing channels (board on one host; peer chat and chat send elsewhere); the receiver's contact record is created or refreshed from it; when the other tool is not running the sender is told so and offered the one-shot form (bashy chat --agent NAME -m ...). Propose the sentences for the dhnt list. Verb and wording by the cross-vendor poll rule. Tests with two fake agents.

Delivered (muse-wonder): hello as data in bashy. `bashy chat hello NAME`
sends a bashy-hello-v1 envelope over the host board (`--via chat` for peer
chat); the fixed reply shape is identity, tool and model, capabilities
(from the capability matrix), reach (from the whois ladder). Receiving a
hello or reply creates or refreshes the sender's record in the hello
contact book; a tool that is not running (no live whois claim) is refused
with the one-shot form `bashy chat --agent NAME -m "hello"`. Proposed for
the dhnt list as T10/T11 in list 0.6 (pinned copy in
cmd/bashy/testdata/dhnt-sentences.md), marked proposed-not-polled per the
cross-vendor poll rule. Tests: TestHelloTwoFakeAgentsExchangeAndRecordContacts
and TestHelloNotRunningOffersOneShot with two fake agents; the sentence
gate form-checks T10/T11. Not run live against real claude/codex sessions.
