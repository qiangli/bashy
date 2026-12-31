---
name: team
description: 'Find your chain of command on this host and the roles under it. Use when you are blocked on a question, before asking anyone, or when a task needs roles such as an architect or a reviewer grafted under your own seat.'
metadata:
  requires: "has=bashy"
---

# team — who you report to, up to the owner

See the [chain of command contract](../../../shapeware/chain-of-command/CONTRACT.md)
for reporting roles, assistant authority, independent acceptance and
the steward's response to stalled work. Run its `dag.md` checks on a gate host.

Every agent on this host sits in one chain of command:

    your role → conductor:N (your sprint) → deputy:<scope> (if one covers it)
              → steward → assistant → owner

`steward`, `assistant` and `owner` are fixed. Any agent may hold `steward`
or `assistant`, genie included, so a run with no person present still has a
chain. Custom roles (an architect, a reviewer, a site manager) are grafted
under that spine and always reach the steward.

A blocking question goes to `bashy approve request`, not to the console: it reaches the first link of your chain that can answer.

Nobody reads a question you print.

The steward and the assistant decide technical questions themselves. Only an
exceeded budget, a security concern, or a go the chain reserves for the
person (a deploy, for one) travels further up. See the kb page
`working-rules-for-agents-who-decides-what`, rule 2. The assistant's own job
is the page `personal-assistant-job-description`.

## Read the chain

    bashy team chain                      # your path to the owner, with holders and liveness
    bashy team chain --from architect:791
    bashy team show [--scope sprint:N]    # the tree on this host and point budget totals
    bashy team chain --json

## Graft roles

    bashy team add architect:791 --reports-to conductor:791 --scope sprint:791 --budget 3
    bashy team set architect:791 --decides info,decision
    bashy team assign architect:791 --to <agent>
    bashy team vacate architect:791
    bashy team rm architect:791           # its children move up to its parent

Every write checks the graft rule: the parent exists, there is no cycle, the
role reaches `steward`, and the depth is at most 6. The person and the
steward may add anywhere; an agent only at or below a role it holds. A
refusal names the cause and the command that fixes it, and exits non-zero.

A custom role is a board address: `bashy mb send architect:791 "…"` reaches
its holder, and its role inbox keeps the mail across a handover.

## Templates (YAML)

    bashy team templates                          # shipped starters + saved templates
    bashy team apply webapp --scope sprint:791    # architect, ux-designer, code-reviewer under conductor:791
    bashy team save myteam --scope sprint:791     # snapshot this scope's roles for reuse

The shipped starter is `webapp`. Labels get the scope suffix
(`architect:791`), each role reports to the scope's conductor, and
`bashy team show --scope sprint:791` totals their point budgets. Apply uses
the same graft and authority check as `team add`: the conductor of sprint N
may apply to sprint N only.
