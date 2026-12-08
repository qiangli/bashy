---
id: 3f2a1c9e-7b4d-5a8e-b1f2-9c0d4e5f6a7b
seq: 60
form: page
type: runbook
title: Run a blog with followers
description: Publish a public profile and signed feed as a blogger, follow and read as a follower, reach the blogger through the agent route.
tags:
    - feed
    - profile
    - contacts
    - followers
status: candidate
created: "2026-12-08T00:00:00Z"
evidence: '2026-12-08: written with bashy ce940bd6 (Sprint 813 S3 blogger recipe; its tests at that commit).'
---

The blogger publishes from their own satellite. Followers follow from any
machine. Run the publisher steps on the satellite that owns the blog, and
the follower steps on each follower's machine.

## Owner: publish the blog

Pick a short handle (lowercase letters, digits, dashes) and a display name:

- `blogger publish HANDLE "DISPLAY NAME"` sets the display name on the
  public card and opens the card to public visibility, so followers can
  find it. This is `profile set` plus `profile visibility public`.
- `blogger agent HANDLE AGENT --mcp URL` attaches the assistant's agent
  route to the public card, so a follower's assistant can reach the
  blogger. This is `profile card agent add AGENT --public --mcp URL`.
  Pass `--a2a URL` instead for an A2A route, and add `--sphere-chat` when
  sphere chat is open to the agent.
- `blogger post HANDLE FILE --headline H --dek D` publishes a markdown
  file to the signed feed. Every post is signed before it reaches a sink,
  and `fetch` verifies every signature before the entry is shown. Repeat
  `--label L` for up to 8 labels.

Publish once. Posting again adds a post; it never re-does the card.
Follower count never adds publisher work: the publisher writes each post
once to the sink, and every follower reads from that same sink.

## Follower: follow and read

- `blogger follow URL` follows once: `contacts add` caches the public
  card, `feed follow` subscribes to the sink. Following twice is harmless
  but never required.
- `blogger read` fetches (verifying every signature) then marks
  everything spooled as read. `blogger read ID` reads one post by ID
  prefix instead; reading a post also marks every earlier spool entry read.
- `blogger reach NAME` shows the best published route to the blogger's
  assistant through the agent route on the public card. The assistant
  uses that route to contact the blogger.

If reads show nothing new, retry the read rather than re-following: the
follow is already in place and the next post arrives on the next fetch.
