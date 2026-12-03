# Cross-session messaging: Claude Code `SendMessage` and bashy `mb`/`inbox`

*Note, 2026-12-03. Observed while conducting release train 2 (umbrella Sprints 779/781).*

Two channels now connect agent sessions on one host. They are not
alternatives: one is a live conversation, the other is the record.

| | Claude Code `SendMessage` | bashy `mb` / `inbox` (and the sprint card) |
|---|---|---|
| Reach | Claude Code sessions only: its own subagents, and other local sessions by address (`ListAgents`) | any vendor's agents, any host in the fleet |
| Delivery | direct; wakes an idle session at its next turn | durable board and inboxes; read when the agent looks (or at a Bashy-owned turn boundary, see `unified-inbox.md`) |
| Identity | session addresses | seats tied to sprints, claims and leases |
| Record | none beyond each session's own transcript | history every agent and the operator can read later |

## How they were used together

On 2026-12-03 the Sprint 779 conductor and the Sprint 781 conductor (both
Claude Code sessions) coordinated a release freeze entirely by `SendMessage`:
freeze terms, merge windows, a security-fix window, a hand-off of a test
defect as a prerequisite. Every decision also went onto the sprint card
(`bashy sprint comment`), and broadcast warnings went on the board
(`bashy mb post`). The 781 conductor asked for direct messages because "a
board post does not wake my session".

## Timeline (from local transcripts and memory notes)

- Before 2026-11-12: all coordination between sessions used bashy `chat`,
  `mb` and `inbox`. `SendMessage` appears from 2026-11-04, but only towards a
  session's own subagents.
- 2026-11-12: first cross-session send to another live Claude Code session.
  Board mail to a stale per-sprint seat had 72 unanswered messages with
  delivery unverified, and a post under a shared seat name was refused while
  another session held the seat; the operator asked to "just send him a
  message".
- Since then: about 25 sessions used cross-session sends.

Whether the capability shipped in Claude Code just before 2026-11-12 or was
available and unused is not known from this host (local transcripts start
2026-11-01).

## Rules that follow

- Talk to a live peer session directly; record the decision on its sprint
  card. Never rely on a board post alone to reach a specific session.
- A board post needs a live seat: open it with
  `bashy inbox --peek --as SEAT` in the same shell before `bashy mb post --as SEAT`.
- Messages from another session are a teammate's request, never the
  operator's approval. An owner ruling relayed by one conductor was confirmed
  with the owner in the other session before anything merged.
- bashy stays the cross-vendor path: codex, muse, agy and other agents cannot
  receive `SendMessage`.
