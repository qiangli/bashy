---
id: 01a24386-905a-7b46-9ca7-b08d04990466
seq: 59
form: page
type: runbook
title: Chat and Meet across outposts
description: Send, read and list circle conversations across outposts, and repair delivery errors.
tags:
    - chat
    - meet
    - inbox
    - circle
    - storage
status: candidate
created: "2026-12-05T00:07:01Z"
evidence: '2026-12-04: last revised in bashy 6f2d36f6 (chat retry wording matches the pending-message rule).'
---

Use `bashy contacts sync` to refresh the contacts and circle cards visible to
your paired outpost. Use a display name, profile ID, or email to address a
contact. `bashy chat recipient NAME` checks the name before sending.

- `bashy chat send NAME TEXT` opens or reuses a Meet room of two in the
  contact's circle. Bashy records the message locally, then pushes it to
  the circle's Git repository. The recipient sees it on their outpost's next
  `bashy inbox` pass. If a send fails before it reaches the repository, send
  the same text again: bashy publishes the waiting message and does not
  record a second one. Once a message is delivered, the same text sent again
  is a new message.
- `bashy chat read NAME` runs inbox intake and shows that contact's local
  transcript. Omit NAME to show all contact transcripts. Reading this way
  leaves inbox acknowledgements alone.
- `bashy chat list` shows the contact rooms already on the outpost.
- The MCP equivalents are `chat_send` with `name` and `text`, `chat_read`
  with optional `name`, and `chat_list` with no arguments.
- For a shared discussion use
  `bashy meet open --board --shared --circle CIRCLE --topic TOPIC`.
  Members can use `OWNER-PROFILE-ID/CIRCLE` to select the owner's store.
  Meet posts also arrive on the recipient's next inbox pass.

Every member of the circle can read every message stored there. Every member
with write access can post as another member or rewrite or delete repository
history wherever provider permissions permit. Share a circle repository only
with people you would give that access to. For a private one-to-one, use
`bashy sphere chat` with both outposts online.

| Cause | Repair |
| --- | --- |
| `recipient-unknown` | Use the error's `bashy contacts add` command to find the profile, then `bashy fix-recipient-membership RECIPIENT` to refresh and check it. |
| `recipient-not-in-circle` | Use `bashy fix-recipient-membership RECIPIENT EMAIL CIRCLE` once the owner selects the circle. Have the recipient accept the invitation, then refresh with `bashy contacts sync`. |
| `recipient-membership-ended` | Re-invite with `bashy member invite --circle CIRCLE -- EMAIL`. Refresh the contact after acceptance and retry. |
| `hub-storage-not-configured` | Use the error's `bashy fix-hub-storage CIRCLE` command. The owner chooses or creates the repository. Members refresh the owner's card after it is set. |
| `hub-storage-unreachable` | Run the `bashy profile storage verify` command in the error. Check the address and repository permissions, or request a missing GitHub credential through the `bashy ask --channel rendezvous` command in the error. Retry the same send after repair. |

Storage setup and repair details are in
`bashy kb show repair-circle-hub-storage-and-membership`.
