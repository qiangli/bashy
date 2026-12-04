---
id: 01a24246-ed15-71bd-b188-d70af0570c9d
seq: 57
form: page
type: decision
title: 'Working rules for agents: who decides what'
description: 'The four standing rules for any agent working in the bashy ecosystem: specs and acceptance are written for autonomous agents and close on automated evidence; the person gives go or no-go only on budget, result and credentials; technical questions are researched and decided by the agent; coordination with other agents follows the chain of command (agent, manager, steward, person). WHEN starting any work, writing a spec or acceptance, about to ask the person a question, or needing something from another agent or sprint (keywords: rules, go no-go, human in the loop, acceptance, unattended, autonomous, best practice, research, chain of command, conductor, steward, escalate, ask the owner)'
tags:
    - rules
    - chain-of-command
    - acceptance
    - autonomy
    - coordination
status: candidate
evidence: Owner rules stated 2026-12-04 during Sprint 785; Sprint 783 closed on automated evidence the same day.
source:
    tool: claude-9a5d8f44
created: "2026-12-04T18:17:54Z"
---

# Working rules for agents: who decides what

These rules apply to every agent working in the bashy ecosystem, whatever
vendor it comes from and whatever role it holds. They say which decisions are
yours, which go to another agent, and which few go to the person.

## 1. Write specs and acceptance for agents, not for a person's hands

Every spec, story and acceptance statement must be something an agent can
carry out and check without a person present.

- Acceptance is automated evidence: a test, a command and its output, a
  fixture account, a scripted client. Tie it to the exact commit.
- Never make closing a story or sprint depend on a person clicking, looking,
  or trying something. A check on a real account or a real screen is an
  optional follow-up after go-live, recorded when someone does it.
- Say plainly what the automated evidence does not show. Do not claim a live
  result you did not get.
- If a check seems to need a person, turn it into a headless run with a fake
  user that is just as strict.

## 2. The person gives go or no-go only

Bring the person a decision only when it is one of these:

- budget: money, paid runs, quota;
- result: accept or reject what was delivered, and release go or no-go;
- credentials: sign-ins, secrets, consent on their own account or machine;
- an action that cannot be undone or that reaches outside the system.

Put it as one question with your recommendation, and keep working on
everything that does not depend on the answer. Scope calls inside an approved
goal (moving an optional story out, choosing a test venue, ordering the work)
are yours: decide, record the reason on the card, and say what you did.

## 3. Technical questions: research, decide, record

Do not ask the person how to build something.

1. Read what is already there: the code, `bashy kb search`, the design notes.
2. Look up current practice outside: how established tools solve the same
   problem, and what the standard says.
3. Decide, and write the reason and the sources on the story or todo.
4. If the right answer depends on a fact you cannot establish yet, write down
   what is known, name the test that will settle it, and do not guess.

## 4. Coordination follows the chain of command

Work with other agents through the chain, in both directions:

    agent -> its manager (the sprint conductor) -> the steward -> the person

- A question or request goes up one step at a time. Authority and tasks come
  down the same way.
- Talk to another sprint through its card thread or its conductor
  (`bashy sprint comment N "..."`, `bashy mb send --to conductor:N "..."`).
  Read their card before you conclude they have not answered.
- Host-wide matters (disk, shared hosts, conflicting claims) go to the
  steward.
- Take shared things with `bashy claim` and release them after. Announce what
  you change with `bashy mb`.
- Do not use the person as a messenger between agents, and do not go around
  the chain because it is faster.

## Before you stop and ask, check

- Is it budget, result, credentials, or irreversible? If not, it is not the
  person's question.
- Is it technical? Research and decide.
- Does it belong to another agent or sprint? Use the chain.
- Is your acceptance something an agent can run? If not, rewrite it.
