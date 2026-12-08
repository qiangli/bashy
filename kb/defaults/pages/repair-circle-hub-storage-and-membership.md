---
id: 8f9a3d18-da8b-4d1b-9094-d85890f81362
seq: 58
form: page
type: runbook
title: Repair circle hub storage and recipient membership
description: Set and verify a circle's Git storage and repair a missing recipient membership in Bashy.
tags:
    - chat
    - meet
    - circle
    - storage
    - membership
status: candidate
created: "2026-12-04T00:00:00Z"
evidence: '2026-12-04: written with bashy 3cc6fddf (circle storage repairs exposed through bashy and MCP; its tests at that commit).'
---

Every member of this circle can read every message kept here. Every member of the circle has super admin access to the circle's messages. Include only people you would give that access to.

Anyone with repository write access can post in any room, name another member
as sender, and rewrite or delete history wherever provider permissions permit.
Each host keeps messages it already pulled. A room's roster is fixed on each
host when it first sees the room. Invites and removals do not travel in the
store. For a conversation that must stay between two parties, use
`bashy sphere chat` with both hosts online.

## Missing, inaccessible or unwritable storage

- For `hub-storage-not-configured`, use `bashy fix-hub-storage CIRCLE`. The
  agent checks for an existing address, asks the owner to choose one if
  needed, sets it, then verifies it. An approved address can be supplied as
  `--address HTTPS_URL`. Add `--create` to create a private GitHub repository
  owned by the authenticated GitHub account.
- For `hub-storage-unreachable`, use the `bashy profile storage verify`
  command in the error. `--address HTTPS_URL` checks the repository directly,
  `--write` verifies push access by pushing an empty commit, and
  `--file PATH` diagnoses a refused file without displaying its body. The
  result names the failing address, credential or share-list check. A
  provider can return the same status for a missing repository and a hidden
  one. Check both the address and credential in that case.
- `bashy profile storage set CIRCLE --address HTTPS_URL` verifies a push and
  a pull before recording the address on the owner’s card. Git uses the
  host’s configured credential helper. GitHub administration and its share
  list use `GH_TOKEN` or `GITHUB_TOKEN`. The set tool reports whether it
  enabled branch protection. For another HTTPS Git provider, inspect and
  manage access at that provider.
- Confirm that all circle members have access at the provider. For GitHub,
  use `bashy profile storage verify CIRCLE --reader LOGIN` for each expected
  login. The provider reports repository access. It has no knowledge of
  Bashy circle membership.
- The owner’s profile must allow members to see circle cards. Members run
  `bashy contacts sync` after the address is set. Open a circle-backed board
  using `bashy meet open --board --shared --circle CIRCLE --topic TOPIC`.
  Use `OWNER-PROFILE-ID/CIRCLE` for a circle you belong to. Existing rooms
  retain their original storage address. Inbox reports failed pulls while
  continuing to show local messages.

The corresponding MCP tools are `profile_storage_set` and
`profile_storage_verify`. They accept the same circle, address and options.

## Recipient membership

Use `bashy fix-recipient-membership RECIPIENT` to refresh and check the
recipient. Once the owner chooses the correct membership to invite, use
`bashy fix-recipient-membership RECIPIENT EMAIL CIRCLE`. The script runs
`contacts sync`, checks with `chat recipient`, and invokes `member invite`
only when the recipient is missing or the membership has ended. Delivery
can resume after the invitation is accepted and the refreshed check succeeds.
The existing MCP tools are `contacts_sync`, `chat_recipient` and `member_invite`.

The two repair scripts are installed by `bashy-defaults apply`.
