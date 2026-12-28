---
name: sprint
description: Create and track unassigned Bashy sprints, start managed delivery, or direct an active sprint. Use for /sprint and sprint requests.
---

# Sprint

Translate the user's request into Bashy sprint commands. This skill is the
agent-facing `/sprint` adapter; do not build or invoke a second prompt parser.

For every story touching yoke `pkg/bus`, `pkg/principal` or the bashy
front door (including adapters), include the agent-identity judge in
the story checks. On a claimed gate lane, from the bashy checkout run
`cd shapeware/agent-identity`, then `bashy dag -f dag.md source`,
`bashy dag -f dag.md build` and `bashy dag -f dag.md test` against the
candidate pins. Record the revisions and all assertion results with
the submission. A failed or inconclusive assertion blocks acceptance.

## Select a sprint

Every sprint follows the same lifecycle, authorization and acceptance rules.
No maintenance number or fixed maintenance UUID is reserved. Use a sprint
number for a specific card or `last` for the most recently created card.
Commands also accept `--sprint N` or `--sprint last` instead of the sprint
operand. Do not combine the flag and operand. Omitting selection uses the
same last card; it never creates one implicitly.
An empty board requires creating a sprint before selecting it.

Repository todos use the selected sprint: `todo add "fix something" --sprint N`
or `--sprint last`. Use `--no-sprint` for an unlinked todo. Personal todos remain
unlinked by default. `todo edit ID --sprint 0` unlinks an existing item.

Read the card and story, coordinate with its manager, and move backlog/done to
doing before claiming. Filing a story does not reopen a sprint or appoint a
manager. Normal story scope, evidence and commit trailers still apply.

```text
bashy sprint show last
bashy todo add "fix something" --sprint last --note "Problem, behavior, verification"
bashy sprint claim last STORY_ID --owner YOUR_REGISTERED_AGENT
bashy sprint submit last STORY_ID --as YOUR_REGISTERED_AGENT -m "delivery evidence"
bashy sprint accept last STORY_ID -m "manager verification"
```

## What the person says, and the seat it gives you

Two short instructions name a seat. Each is complete; the person does not
have to say more.

| The person says | You are | Do |
|---|---|---|
| "Take sprint N." | its manager | follow `bashy conductor --help`: take the lease, deliver the stories, submit each with its evidence |
| "Supervise sprint N." | its supervisor | follow `bashy supervisor --help`: review, hand off, watch, judge, report |

"Supervise sprint N" may add the manager ("with a codex manager") and the
box ("in two hours"). What it leaves out, you decide and record on the
thread. You never deliver the stories yourself in the supervisor's seat.

## Backlog and manager selection

- Creating a sprint, documenting its scope and filing backlog stories need no
  manager. Leave the seat open unless requested. Do not prompt for a roster
  choice or turn a preference into an appointment.
- The A/O/C team can change. Hosts and owners may have different agents,
  models and permissions. Record capability needs on the portable card.
  Resolve staffing against the executing owner's current authorized roster
  on the target host when starting managed delivery.
- Never choose a default manager or guess an identity.
- For a start requiring a named manager, verify any requested name with
  `bashy agent list`. If the authorized assignment is still ambiguous,
  ask the user to choose before mutating ownership. Preserve an active owner.

## Create a backlog sprint

Create the card with `bashy sprint add "Title"` (or add `--json` for structured
output). Bashy allocates and returns the next available number; do not supply
a number or a `next` selector. Use that returned ID for the plan and lifecycle
commands below. Sprint 9999 is historical and has no special maintenance role.

Stop here after filing the requested tracking records unless delivery was requested.

## Start managed delivery

Before taking or starting the seat, inspect the affected code, read every linked
story, and write or update the master execution plan. Record both orientation
facts on the card; Bashy refuses `take` and `start` when either is absent:

Before assigning work to a shared test host, droplet, device, or account, take
its host-local advisory hold with `bashy claim NAME --intent TEXT`; release it
when done and never force another holder off without contacting them.

For workplace coordination, follow `bashy skill show collaborate`.

```text
bashy sprint edit ID --primary-goal "ONE OUTCOME" --spec docs/sprint-ID-master-execution-plan.md
```

Then run:

```text
bashy sprint start ID --owner NAME --instruction TEXT
```

Pass the complete user instruction as one argument, preserving its bytes. Do
not interpolate it into shell source. A successful response must name the
sprint, owner, managed session, and Meet contact.

## Direct an active sprint

Inspect it with `bashy sprint show ID`. Preserve its current owner, then run:

```text
bashy sprint instruct ID --instruction TEXT
```

Do not supply or change an owner on this path. The command must reuse the
current owner's managed session.

Sprint stories use one fail-closed path: `sprint claim`, then `sprint submit`
with delivery evidence, then the current manager runs `sprint accept` with the
verification it independently checked. Generic `todo done` never closes a
sprint story.

## Claim, workspace, and grade retention lifecycle

- **Announce vs lease:** `sprint claim` records an `announce` claim
  (`story:<sprint>/<id>`, no TTL) alongside the story's `assignee`; resource and
  project holds (`bashy claim NAME [--story SPRINT/STORY]`) use TTL-backed
  `lease` mode (or child-scoped `attached` mode with `-- cmd`). Workers launched
  via `weave start` export `WEAVE_STORY` so any `bashy claim` inside the run
  is linked to that story automatically.
- **Delete by default (`--retain` opt-in):** `sprint grade` deletes its temporary
  checkout immediately after recording the grade event unless
  `--retain --retain-reason "<why>"` is passed. Weave terminal transitions
  (`weave pull`, `weave abandon`, and empty `no-op` exits) likewise delete run
  workspaces by default unless `--retain --retain-reason "<why>"` is set.
- **Close reclaims everything:** `sprint accept`, `todo done`, `wontfix`, moving
  a story off a sprint (`todo edit ID --sprint 0|OTHER`), and `sprint end` all
  call one guarded reclaim path (in both in-process and standalone
  `yoke/{sprint,todo,weave}` adapters): they release every `story` claim on the
  story (any holder) plus every lease/project claim naming that story, end
  `--retain` retention, delete settled weave workspaces and grade checkouts, and
  append `reclaim` audit events on `bashy events` with the closing verb as
  reason. Workspaces holding dirty files or unique commits not in the base
  branch or `refs/salvage/*` are **refused, never deleted**.
- **Manager workspace:** a manager that does story work itself runs
  `bashy sprint workspace N --repo PATH` (one `--repo` per repository) for a
  full clone at the origin tip under the sprint's own directory, and works
  there instead of the shared checkout. Nothing is created unless asked.
  `sprint end` removes a clone that is clean, has no stash and is fully on
  origin; anything else is kept and named, never deleted.
- **Backfill:** `bashy claim prune --stories-closed` (dry-run default; `--apply`
  to execute) clears stale claims and settled run/grade copies left behind by
  already-closed or provably missing stories.

Dispatch runs in lanes: `bashy sprint assign` starts one weave run per story in
its own isolated workspace, and the manager reviews each submission — accept,
or `bashy sprint reject ID STORY -m "feedback"`, which records the decision and
returns the story to doing with its assignee. For an operator-started,
steerable session outside the sprint lanes, `bashy <tool>` opens one directly;
it joins the same room, so `bashy chat sessions` and `bashy chat steer` reach it.

Turn-end contract: every manager turn ends with a dispatched action or a
blocking `bashy sprint await` — one typed event (submission, run
submitted/failed/stalled, manager mail) with a suggested verb — never a
promise to check later.

**The workflow in one page** is in the kb page
`working-rules-for-agents-who-decides-what`: the chain of command, who is
who, and the ten steps from prepare to close. Follow it for every piece of
work you plan, dispatch, review, accept or close.

## Built-in driver (`bashy sprint drive`)

`bashy sprint drive` runs the conductor loop over the existing sprint, weave
and mod verbs with no question between steps:

```text
bashy sprint drive ID --owner NAME [--repo DIR]
bashy sprint drive status [ID] [--stall-after 30m] [--json]
bashy sprint drive queue --owner NAME [--lanes 1]
```

Per story in priority order, it prepares the story, renders a templated brief
(`--brief-template` or `BASHY_SPRINT_BRIEF_TEMPLATE`), dispatches one worker in its own isolated
workspace and branch (`sprint assign`), checks claim and a changed file at 5
minutes (`--check-after 5m`, else walks `nudge` -> `step in` -> `replace`), runs
touched-package tests (`sprint grade`, honoring `BASHY_FLOW_ALLOW_TESTS`,
`--test-host`, and `--lane`), starts a time-limited cross-vendor review
(`sprint review --exclude-tool`) and waits for the reviewer's own verdict,
then merges + accepts + syncs
consumer pins + pushes on approve, or sends back once on changes requested and
replaces the worker on a second rejection. At close it runs the sprint's
automated acceptance once (`sprint end --gate`) and prints `stories closed per hour`
and `oldest unreviewed submission`. Resuming an interrupted run reconstructs all
state from the sprint card without repeating a merged story.

## Closing a sprint

A sprint closes when its stories are done. Its acceptance is automated
end-to-end tests of what its own stories deliver; when they pass, the
manager ends the sprint. A check that needs a person (a real account, a
real phone, the person trying it) is never sprint acceptance: add it as a
row to the standing UAT sprint, the only sprint that stays open for
people, and only when no automated test can stand in: a person's use
comes after deploy and is redone by shaping, never a gate before it. A whole-use-case test is an automated row in the shared harness,
and each failing step is a story on the sprint that owns it (kb page
`working-rules-for-agents-who-decides-what`, rule 1).

A defect found after delivery is fixed forward: a small fix on top as its
own story. Work is not reverted or withdrawn for a defect; a short
downtime of a regular app or internal tool is acceptable. The exceptions
are harm that cannot be undone and an outage of a system its owner marked
critical, when taking the change back is the faster way to stop it.

## Operator quick map

| Operator intent | Command |
|---|---|
| Status | `bashy sprint show ID` (flow numbers: `bashy sprint drive status [ID]`) |
| Drive backlog to done | `bashy sprint drive ID --owner NAME` (queue: `bashy sprint drive queue --lanes N`) |
| Nudge / redirect | `bashy sprint instruct ID --instruction TEXT` |
| Standing rule or pre-approval | `bashy sprint directive add ID "RULE" [--preapprove RULE]` |
| Change scope | `bashy sprint edit ID …` plus `bashy todo add/edit --sprint ID` (unlink with `--sprint 0`); `sprint retriage` is deferred and does not exist yet |
| Take over the seat | `bashy sprint take ID --owner NAME --force --watch`, then record the operator approval as a sprint comment (`bashy sprint comment ID "…" --kind decision`) |

Directives are appended to every manager payload and weave brief, so a rule
recorded once reaches every lane.

Stop and report the command error if launch or instruction delivery fails. Do
not claim that work was dispatched unless Bashy confirms it.

For manager fast-loop practices (native repro of platform failures, hermetic tests,
parallel pre-flight, producer-before-consumer pin bumps) see the conductor skill.
