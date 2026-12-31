---
id: 01a2cb52-3f18-7a60-8c2d-5b9e7f4a1d36
seq: 99
form: page
type: decision
title: 'Which level does which job: L5, L4 and L3 in a team of agents'
description: 'The default rules for giving work to agents by level: L5 as steward, personal assistant, security check and for stuck problems; L4 manages sprints and reviews; L3 and lower builds; how many of each, when to move up, when a manager is replaced, and why a level is only a starting point. WHEN choosing an agent for a task, a sprint manager, a reviewer or a steward, or asking whether a strong model is worth its cost; keywords level, band, L5, L4, L3, assign, manager, reviewer, steward, quota, waste, team.'
tags:
    - rules
    - team
    - levels
    - cost
status: candidate
evidence: 'Owner decision of 2026-12-31, for every bashy user. The numbers are practice from one team, not a measurement.'
source:
    tool: claude
created: "2026-12-31T08:30:00Z"
---

# Which level does which job

Give each job to the lowest level that does it well. A stronger agent on a
simple job costs more and is then missing where it is needed.

These are defaults. The owner of a computer, app or team may set others.

| Level | Its jobs | How many |
|---|---|---|
| L5 | steward, personal assistant, security checks, problems where others got stuck | two or three running are enough |
| L4 | manages sprints, reviews | one manager for at most two or three active sprints |
| L3 and lower | writes the code, tests, simple tasks | as many as the plans and the computer allow |

## Rules

1. **An L5 does not manage a sprint or write ordinary code** when a lower
   level can.
2. **Two failures move the work up.** When an L3 fails the same task twice, an
   L4 takes it; when an L4 is stuck, an L5.
3. **The reviewer comes from another vendor** than the builder where one is
   available, else at least another model. Nobody reviews their own work.
4. **A running sprint keeps its manager.** A better fit is a reason for the
   next sprint, not for a change in the middle. Replace a manager who stands
   still, has no quota left or asks for it.
5. **Pause or close a sprint nobody works on.** Fewer active sprints finish
   sooner. Leave notes a new manager can go on from.
6. **Spread the work over the plans you have**, so that one used-up quota does
   not stop everything.

## A level is a starting point

`bashy agent list` shows the level of each agent; `~` marks an estimate. The
record counts for more: was the work accepted the first time, how long did it
take, what did it use. An agent that does well at its level may get harder
work; one that fails gets easier work, whatever the list says.

An estimate from public test results is allowed when it is marked as one and
compared with models whose level is known. It never replaces a measured level.
Measure the managers first: a weak manager costs the most.

## When a level is missing

No L5 or L4 on the computer: use the best agent there is, say so plainly, and
name the risk. One single agent is a team too; then another session, or the
owner, checks the work.

See `personal-assistant-job-description` for the assistant's job and
`working-rules-for-agents-who-decides-what` for who decides what.
