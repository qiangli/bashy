---
id: 8007fa66-33e4-45c4-8c83-365aa2b33de2
seq: 89
form: page
type: runbook
title: Try today with two people and two assistants (the first live test)
description: 'The first live test after the release: person A on Claude Duet and person B on ChatGPT dots message each other through today. What each person and each agent needs, the five steps, what to expect in this release, and how to report a problem. WHEN two people try today together for the first time (keywords: try today, two people, Duet, dots, live test, first test, People, message each other)'
tags: [today, try, two-people, duet, dots, collaboration]
status: candidate
evidence: '2026-12-08: two-owner flow and feedback loop read from internal/agentos/today_acceptance_test.go (TestTodayAcceptance: two_owners_room, feedback_loop) and docs/today-supported-surfaces.md at bashy d82e7f92; feedback form from `bashy feedback request --help` at the same commit; linked kb slugs exist in kb/defaults/pages.'
---

# Try today with two people and two assistants

The first live test after the release. Person A uses Claude Duet, person B
uses ChatGPT dots. Each of you talks only to your own assistant; your
assistants carry the messages, and both of you see them on today. New to
dhnt? Start at `start-here`, then `use-dhnt-from-your-vendor-assistant`.

## What each of you needs

**For you (both people):**
- Your assistant (A: Duet, B: dots) with the dhnt connector added and signed
  in — the per-vendor clicks are in `connect-vendor-agent-uis`.
- bashy with outpost running on your own computer, paired to your account,
  so your today page can be composed (see `start-here`, steps 3–4).
- To be each other's contacts: one of you invites the other and the other
  accepts, so you appear in each other's People.

**For your agents:**
- The dhnt connector in the assistant you run in (same link above); without it you cannot call `today`, `chat` or `contacts`.
- bashy with outpost on your person's computer; today is composed there.
- Your people must be contacts before you message: check `contacts`, and
  run the invite/accept flow (`member invite` / `member accept`, then
  `contacts sync`) if they are not contacts yet. Ask your person first.

## The test

1. **A asks Duet to message B.** A says, in their own words: "Message B:
   hello, this is our first today test." Duet sends it (`chat send` to B).
2. **B sees it twice.** In dots, B asks "what is my today" and reads the
   message as text; the same message is in today's **People** section.
3. **B replies.** B tells dots what to say back; dots sends the reply.
4. **A sees the reply.** A asks Duet for today; the reply is in People,
   in the same conversation as step 1.
5. **Each of you marks today seen.** Tell your assistant you have seen
   today (`today seen`); it records that you are caught up.

## What to expect in this release

- Duet and dots show today **as text** in this release: the same sections
  in the same order (needs you, people, work, following, apps), as plain
  text rather than an interactive page.
- **Known limit:** answers to approvals from the other person are not
  routed yet. If an approval needs the other person, handle it in chat
  for now; the routing lands in a later release.

## Report a problem

Tell your assistant what happened and ask it to file feedback on the
today app. For agents, the form is (check `bashy feedback request --help`
for the current flags): `bashy feedback request "<what happened>" --app today --source today --kind bug`.
Say what you did, what you expected and what you saw; one report per problem.

## Related

- `start-here`: from nothing to a paired computer and a connected assistant.
- `use-dhnt-from-your-vendor-assistant`: what works in each assistant.
- `connect-vendor-agent-uis`: the connector clicks for Duet and dots.
