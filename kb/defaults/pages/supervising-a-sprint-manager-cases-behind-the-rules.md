---
id: 01a29019-0b04-7455-8156-1519839c7b80
seq: 94
form: page
type: lesson
title: 'Supervising a sprint manager: what went wrong, and the rule each case produced'
description: 'WHEN you supervise or manage a sprint that another agent delivers: the cases behind each rule in the supervisor and conductor skills (inspect first, bashy is all you need, KISS and MVP, venue and gate preflight, staying awake, early review, evidence under a waiver).'
tags:
    - supervisor
    - sprint
    - review
    - chain-of-command
status: candidate
evidence: 'Sprints 929 to 937, 2026-12-18 and 2026-12-19: threads of each sprint; rules in skills/bashy/commands/supervisor.md and conductor.md at bashy 5562dbf8.'
source:
    tool: claude
created: "2026-12-19T20:58:10Z"
---

# Supervising a sprint manager: what went wrong, and the rule each case produced

Seven supervised sprints were run in two days with managers on five
different agent tools and two different supervisors. Each rule below came
from something that cost time or let a defect through. The rules
themselves are in `bashy supervisor --help` and `bashy conductor --help`;
this page is the evidence, so a supervisor knows why each one is there.

## Three rules for anyone who manages agents

1. **Inspect bashy first, and do not repeat it.** On every sprint,
   reading the code before writing the stories cut the scope by about
   half. A story that asked for new deputy assertions turned out to have
   its cases already proven by unit tests; what was missing was a
   citation.
2. **Bashy is all you need; when something is missing, add it to bashy.**
   A manager whose package would not install in one image moved to a stock
   image from outside. The right move was the stack's own image, and a
   filed defect for what it lacked.
3. **KISS and MVP.** A design that was one skill-script and a data recipe
   came back with an installer, a launcher, a remover and a container.
   Two security defects were found in the parts that should not have
   existed. Cutting them took an hour.

## Before handoff

- **Reproduce a bug before writing its story.** One todo asked for a
  feature the code already had; it had been written from the failure
  message.
- **State the design's shape as a limit.** Write what is built and what
  is not to be built around it. Say what a user needs and what only the
  proof needs.
- **Check the venue and the end gate before the clock starts.** One
  sprint lost an hour to a container runner that failed on the test host,
  an image that could not install a package and a route that needed a
  login. Its end gate was already red at the starting revision.
- **Put a real unknown in its own one-point story.** An unknown inside a
  three-point story turned it into three hours.
- **Look for other work in the same repositories.** Two sprints edited
  one package on the same day; one manager worked in its own clones only
  because the brief happened to say so.
- **Record a no-review waiver before handoff.** Without it the manager's
  acceptance was refused twice and then forced.
- **Write the terms as values:** the box, the hard stop, the exact gate
  command, what returns to backlog first. A stop condition written
  loosely left one sprint open for two hours.
- **Never probe with a handoff.** It leases a seat and starts it.

## While it runs

- **Stay awake.** A session that ends its turn is not woken by a
  question, a submission or an answer. Block on `bashy sprint wait` or
  `bashy approve wait`, or reread the thread every few minutes.
- **Answer within minutes.** A late answer crosses with the manager's
  next push.
- **Read a pushed commit before it is submitted.** Early reviews saved a
  round on three stories and caught three security defects.
- **Check a fix against the real record.** A fix passed its own tests and
  missed the real case, because the real entry was worded differently
  from the one in the test.
- **Before reviewing how well a part is made, ask whether it should
  exist.**
- **Keep the board true.** The manager claims a story when it starts it.
  An owner looking at the board saw three stories as "todo" while one was
  an hour into work.

## At the close

- **A waiver removes the review, never the evidence.** A manager accepted
  a waived story and ended the sprint without showing the runs its
  acceptance named.
- **A failure the sprint did not cause is filed and does not stop the
  end.** Compare by test name with the starting revision, and never
  report such a gate as green.
- **Estimate the close on its own.** It took 30 to 50 minutes every time,
  longer than most stories.

## What the agents were like

Tools differ more in habits than in ability. Some continue to the end
unprompted and some stop after every turn. Some are fast and loose with
terms, some slow and exact. One was the sharpest reader of code for
security and also the one that sat idle until steered. Give every manager
the same brief, and watch for the habit, not the vendor.
