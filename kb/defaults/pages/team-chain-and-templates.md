---
id: 526f9d55-36eb-41ba-849e-73809029ffa5
seq: 60
form: page
type: runbook
title: 'Team chain and templates: find your chain, graft roles, reuse them'
description: 'Find your chain of command with bashy team chain or bashy inspect context, send blocking questions with bashy approve request, and reuse role sets with bashy team apply/save/templates (shipped starter webapp) — WHEN blocked on a question, building a sprint team, or looking for who you report to (keywords: team, chain of command, conductor, steward, approve request, templates, webapp, architect)'
tags:
    - team
    - chain-of-command
    - templates
status: candidate
evidence: '2026-12-04: design docs/design-team-chain-of-command.md sections 4 and 5; yoke pkg/team templates and chain; bashy inspect context chain section.'
source:
    tool: claude
created: "2026-12-05T04:22:15Z"
updated: "2026-12-05T04:22:15Z"
---

# Team chain and templates

Find your chain: `bashy inspect context` (the `chain` section) or
`bashy team chain [--from ROLE]` — your path to the owner, with holder and
liveness per link.

A blocking question goes to `bashy approve request`, not to the console: it reaches the first link of your chain that can answer.

## Who is your boss

Every agent has a boss in this order:
1. On a sprint: the sprint's manager (or an explicitly assigned boss).
2. Outside a sprint: the running agent that gave you the work.
3. Neither (including a session opened by the owner without a sprint): the running steward.
4. No running steward: the running personal assistant.
5. Nobody above runs: the owner (as one aggregate notice for unwatched agents, never one per agent).

No agent is its own boss and there are no cycles (the steward reports to the assistant, the assistant to the owner). Permission and sign-in questions always reach the owner.

Reuse a set of roles (YAML templates):

    bashy team templates
    bashy team apply webapp --scope sprint:N
    bashy team save NAME --scope sprint:N
    bashy team show --scope sprint:N

The shipped starter `webapp` adds architect, ux-designer and code-reviewer
under `conductor:N` with point budgets totalled by `team show`. The
conductor of sprint N may apply to sprint N only.
