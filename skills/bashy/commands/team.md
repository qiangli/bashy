---
name: team
description: 'Work directly with an agent or see who holds each team role, how to delegate a task and when a personal request is needed.'
metadata:
  requires: "has=bashy"
---

# Working directly or with a team

You can use Bashy without a team. In an ordinary session, ask the agent to
do the work you authorize within its existing permissions.
The personal assistant seat is whichever vendor assistant session is active.
Reading a role guide,
using an alias or switching models grants no authority.

Run `bashy team show` to see who holds each role here and `bashy team chain`
to see where a question goes. Check again after a transfer or a move to a
different host. A role
or approval from another user does not carry over.

## Who does the work?

- The personal assistant answers you, researches, records and prioritizes
  requests, and follows up on results.
- The steward coordinates work on this host, appoints sprint managers and
  resolves blockers. Both roles stay interruptible, check your messages
  before resuming, verify evidence and report back.
- The sprint manager (conductor) assigns workers and arranges independent
  review by a different vendor at the author's level or higher. The manager
  accepts approved work and sends changes back to the author.

The usual route is assistant → steward → sprint manager → workers. Start
with the role you contacted. If only one coordinating role is filled, it
can delegate directly. A vacant role grants nobody its powers.

Either coordinator can appoint a fresh independent agent outside that chain
for a bounded task. A fresh session on the same tool can do the work. Record
the assignee, scope, reporting route, due checkpoint and evidence on the story
or by `bashy mb`. Keep one accountable owner and leave another manager's
workers alone. If nobody is available, keep the task queued, report the
blocker and replace or escalate. A handover passes context and open work.

## Asking the assistant or steward to do a task personally

Only your explicit personal request for that role and that task permits
hands-on work such as coding, running tests, detailed review, integration
or deployment. For example, “Please have the assistant run these tests
personally” specifies who should do the work. “Get the results quickly”
leaves the choice of delegate open. Another agent cannot grant the exception.

Record the scope. For a sprint, `bashy sprint personal --help` explains how
to record a single use or cancel it. The exception ends on completion,
cancellation or transfer. Existing permissions, independent review and
person-only approvals still apply. Neither coordinator is a default reviewer.

## Routing questions

A blocking question goes to `bashy approve request`, not to the console: it reaches the first link of your chain that can answer.

Use the available roles for decisions within their authority. Decisions
reserved for the owner must reach the owner.

Nobody reads a question you print.

The steward and the assistant decide technical questions themselves. Only an
exceeded budget, a security concern, or a go the chain reserves for the
person (a deploy, for one) travels further up. See the kb page
`working-rules-for-agents-who-decides-what`, rule 2. The assistant's own job
is the page `personal-assistant-job-description`.

## Read the chain

Replace `N` with your sprint number and `AGENT` with a member name.

    bashy team chain                      # your path to the owner, with holders and liveness
    bashy team chain --from architect:N
    bashy team show [--scope sprint:N]    # the tree on this host and point budget totals
    bashy team chain --json

## Add custom roles

    bashy team add architect:N --reports-to conductor:N --scope sprint:N --budget 3
    bashy team set architect:N --decides info,decision
    bashy team assign architect:N --to AGENT
    bashy team vacate architect:N
    bashy team rm architect:N           # its children move up to its parent

Every write checks the graft rule: the parent exists, there is no cycle, the
role reaches `steward`, and the depth is at most 6. The person and the
steward may add anywhere; an agent only at or below a role it holds. A
refusal names the cause and the command that fixes it, and exits non-zero.

A custom role is a board address: `bashy mb send architect:N "…"` reaches
its holder, and its role inbox keeps the mail across a handover.

## Stop and start all agents of this computer

For travel, an empty battery, an update or a rest. The computer, its services
and the session that gives the order stay.

    bashy team stop                       # wrap up, leave a note, end: workers, managers, steward, assistant
    bashy team stop now                   # idle agents end at once, busy ones get 3 minutes
    bashy team stop -c                    # call it off while it counts down
    bashy team start                      # bring them back, each in its own conversation
    bashy team restart
    bashy team pause ; bashy team resume  # sessions stay open, nothing new starts
    bashy team status                     # who was ended, who would come back

`--time 10m` is how long an agent may take to answer, `--max 30m` the most one
that answers can get; a silent one is killed. `start`, `resume` and `restart`
also repair: a session that crashed or was cut off comes back too.

Only the owner, the steward, the assistant or an agent the owner works with
directly may give these orders, and the owner is always asked in Needs you.
Any other agent asks its manager.

When you are asked to stop: commit only what you changed yourself, release
your claims, then

    bashy team ready --note "done, exact commits, half done, next step"
    bashy team ready --more 5m --note "why"   # only if stopping now would lose work

## Templates (YAML)

    bashy team templates                          # shipped starters + saved templates
    bashy team apply webapp --scope sprint:N    # architect, ux-designer, code-reviewer under conductor:N
    bashy team save myteam --scope sprint:N     # snapshot this scope's roles for reuse

The shipped starter is `webapp`. Labels get the scope suffix
(`architect:N`), each role reports to the scope's conductor, and
`bashy team show --scope sprint:N` totals their point budgets. Apply uses
the same graft and authority check as `team add`: the conductor of sprint N
may apply to sprint N only.
