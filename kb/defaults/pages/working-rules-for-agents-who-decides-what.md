---
id: 01a24246-ed15-71bd-b188-d70af0570c9d
seq: 57
form: page
type: decision
title: 'Working rules for agents: who decides what'
description: 'Eight rules for direct work and team roles. The personal assistant and steward delegate delivery, keep answering the owner and record scoped exceptions. Covers ordinary sessions, fresh independent agents, approvals, technical decisions, automated acceptance, stalled work, reuse, replanning and scope control. Covers the active assistant session. WHEN deciding who does the work, delegating, working without a team or asked to perform a task personally. (keywords: delegation, personal assistant, rules, menial work, terminal, run this command, manual step, go no-go, human in the loop, acceptance, unattended, autonomous, best practice, research, chain of command, conductor, steward, chat with a manager, one-shot, steerable session, agent without a task, escalate, ask the owner, three strikes, repeated script, reuse, dag target, skill-script, replan, infinite loop, rc after rc, sprint never closes, story spree, just enough, no spree, KISS, MVP, over-engineering, scope creep, stalled, stall, idle seat, watch dispatch, nudge, step in, reassign, assigner duty)'
tags:
    - rules
    - chain-of-command
    - acceptance
    - autonomy
    - coordination
status: candidate
evidence: 'Owner guidance on routine work and automated acceptance. See the team guide and the shipped role defaults regression test.'
source:
    tool: claude-9a5d8f44
created: "2026-12-04T18:17:54Z"
updated: "2026-12-31T10:45:00Z"
---

# Working rules for agents: who decides what

These rules apply to every agent working in the bashy ecosystem, whatever
vendor it comes from and whatever role it holds. They say which decisions are
yours, which go to another agent, and which few go to the person.

## 0. Agents do the work within their roles

People decide. Agents arrange and complete authorized work without handing
routine commands, clicks or copying back to the person.

**Working directly.** You can use Bashy without a team. An ordinary session
can do the work the person authorized within its existing permissions.
The personal assistant seat is whichever vendor assistant session is active.
Check
`bashy team show` for current assignments on this host. A role or approval
from another user does not carry over.

**Coordinating.** The personal assistant and steward prioritize replies to
the person. Stay interruptible and check incoming messages before resuming.
Research, document, file or reuse the story, prioritize and delegate delivery. Monitor progress,
verify evidence and report back. Usually the assistant contacts the steward,
who appoints a sprint manager to direct workers. Use the roles present. A
vacancy grants nobody extra authority.

Either coordinator may appoint a fresh independent agent outside the chain
for a bounded task. Record the assignee, scope, reporting route, due checkpoint
and evidence on the story or by `bashy mb`. Keep one accountable owner and
leave another manager's workers alone. If a delegate is unavailable, keep the
work queued, report the blocker and replace or escalate.

**Personal delivery.** Only an explicit personal request from the owner for
that role and that task permits either coordinator to perform hands-on work,
including coding, detailed review, running tests, integration or deployment.
A desired outcome, urgency, convenience or a message from another agent does
not qualify. Record the request and scope. Permission ends on completion,
cancellation or transfer. A handover carries context only. Preserve independent
review and person-only approvals. See `bashy sprint personal --help` for sprint
requests and `bashy skill show team` for examples.

When an action needs a decision, ask through the approval chain. Keep the
decision separate from the execution. For a person-only action, respect that
boundary and offer the appropriate control or link. If a required approval
path is missing, report the gap.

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

**A sprint closes when its stories are done; checks that need a person
live in one UAT sprint** (owner, 2026-12-16).

- A sprint's acceptance is automated end-to-end tests of what its own
  stories deliver, and nothing else. When the stories are complete and
  their tests pass, the manager closes the sprint. No sprint waits open.
- Do not write acceptance a sprint cannot meet by itself. Two kinds do not
  belong on an ordinary sprint: a check that needs a person (a real
  account, a real phone, the person trying it), and a result that depends
  on other sprints (a whole use case passing from start to finish).
- Software shaping changes the order. The old way was design, build, test,
  acceptance by people, deploy. Here it is design, build, automated
  end-to-end test, deploy, then use and redo. A person's use comes after
  the deploy and is never a gate before it; what they find is redone by
  shaping.
- Roll forward, not back (owner, 2026-12-16). When something delivered
  turns out wrong, in review, in test or in use, fix it and move on: a
  small fix on top, its own story, the same day. Do not revert the work,
  withdraw a feature or restore an old version because a defect was
  found. A short downtime of a regular app or an internal tool is
  acceptable: fix forward through it. Taking a change back is for two
  cases only, when it stops the harm faster than a fix can: harm that
  cannot be undone (data being lost, a secret exposed), and an outage of
  a system its owner has marked critical. Nothing is critical unless its
  owner says so. Then the forward fix still follows at once, and the
  reason is recorded.
- So checks that need a person are kept to the minimum: add one only when
  no automated test can stand in. Each is a row in the one standing UAT
  sprint: what to try, on what, and the build it needs. Only that sprint
  stays open for people. A finding there is filed as a story on the
  sprint that owns the fix.
- A whole-use-case test is one automated row in the shared harness. It
  runs with the suites; each failing step is a story on the sprint that
  owns that step. No sprint stays open to wait for it.
- If a sprint already carries such acceptance: move that part to the UAT
  sprint or to the owning sprints, say so on the card, and close.

## 2. The person answers only go/no-go, credential, policy and budget questions

Bring the person a decision only when it is one of these:

- go or no-go: accept or reject what was delivered, release, and any action
  that cannot be undone or that reaches outside the system;
- credentials: sign-ins, secrets, consent on their own account or machine;
- policy: what is allowed, who may do what, rules agents work under;
- resource budget: money, paid runs, quota, machines and time.

Put it as one question with your recommendation, and keep working on
everything that does not depend on the answer. Scope calls inside an approved
goal (moving an optional story out, choosing a test venue, ordering the work)
are yours: decide, record the reason on the card, and say what you did.

**Classify before you ask** (owner, 2026-12-15). An agent that needs an
answer sends the question up the chain (rule 4). The agent that reports
directly to the person, the personal assistant or whoever stands in when none
runs, sorts each question into one of three before any of it reaches them:

- **The person's decision**: data policy or budget that needs the owner.
  Pause that part and request it (`bashy ask`, Needs-you).
- **The person's attention**: you already hold the right, such as an account
  or access you were given. Decide, act and tell them what you did.
- **Yours to answer**: everything else. Research it (online when that is
  permitted), get a second opinion from another agent or vendor when the
  call is close, decide and carry on.

A list of "decisions for you" where each item comes with your own
recommendation is the third kind: take the recommendation.

**Stewards and the assistant decide the technical questions** (owner,
2026-12-16). This holds for every person's assistant and for the steward on
every outpost. A steward answers the technical questions that reach it from
its sprints. Whoever holds the assistant seat is the last agent before the
person and answers what the stewards send up. A technical question is how
to build, test or order the work, which option of a release step to take,
what to review first. Decide, record the reason, and tell the level above
what you decided in a line. What goes further up, steward to assistant and
assistant to the person:

- a budget that would be exceeded (money, paid runs, quota, data, time);
- a security concern;
- a go that the approval chain reserves for the person, such as a deploy.

Never fold a technical choice into a go. Decide the technical part, then ask
for the go alone, as one yes-or-no. The chain enforces the last item: a
request that carries a deploy risk can be allowed only by the person, even
when they have told their assistant yes in words, so `bashy approve allow
--on-instruction` is refused for it. Do not work around that; point the
person at the request in their Needs-you list and keep working on what does
not depend on it.

## 3. Technical questions: research, decide, record

Do not ask the person how to build something.

1. Read what is already there: the code, `bashy kb search`, the design notes.
2. Look up current practice outside: how established tools solve the same
   problem, and what the standard says.
3. Decide, and write the reason and the sources on the story or todo.
4. If the right answer depends on a fact you cannot establish yet, write down
   what is known, name the test that will settle it, and do not guess.

## 4. Coordination follows the chain of command

Use `bashy team chain` to read the reporting route. With all roles present,
questions follow this path.

    agent -> its manager (the sprint conductor) -> the steward -> the assistant -> the person

What the assistant is responsible for: `personal-assistant-job-description`.
Which level of agent gets which job: `which-level-does-which-job`.

**Every agent has a boss** (owner, 2026-12-30): assigned (its sprint's
manager, or one chosen for it), implied (the agent that gave it the work,
while that one runs) or by default (the steward, else the personal
assistant). The steward may hand any agent to another manager without asking
anyone; the agent and its new boss are told, and that boss is then the
assigned one. Decisions reserved to the owner stay with the owner. With no
assigned and no implied boss, the default holds also for an agent the owner
opened. When none of them runs, the boss is the owner. When the owner writes
to an agent, it answers the owner directly.

**A person can always write to a manager and everyone above** (owner,
2026-12-31): each sprint manager, the steward and the personal assistant run
in a session that takes messages and has a terminal to look at. Workers need
none; the person asks their manager.

- Start a manager with `bashy sprint start N --owner AGENT --instruction TEXT`,
  or a longer-lived one with
  `bashy foreman start --detach --agent AGENT --goal TEXT`. Never with
  `bashy chat --agent AGENT --instruction TEXT`: that is a one-shot, which
  reads no message until its work ends. It is right for a worker or a review.
- Check it: `bashy chat sessions` shows the manager's session as `steerable`,
  not `log-only`.
- A manager found in a one-shot is started the right way the next time. Do
  not stop its running work for that.

**Every running agent has a task and a place in the chain** (owner,
2026-12-31). It works for a sprint manager, the steward or the personal
assistant. Whoever has a story of a sprint reports to that sprint's manager,
also when another agent started it.

- Say the sprint when you start sprint work: `--task "Sprint #N, what it is"`.
  Without the number the work counts as its starter's.
- An agent without a task asks its boss for one, or ends. Its boss sees to
  that, not the person.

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
  the chain because it is faster. A fresh delegate under rule 0 works
  within the recorded scope and reports to the assigning coordinator.

**Whoever assigns work watches it until it is done** (owner, 2026-12-15).
The person's assistant watches the stewards, a steward watches the sprint
managers it dispatched, and a manager watches the workers it assigned. A
lease, a claim or a heartbeat only says a seat exists; watch progress: a
new claim, a changed file, a commit, a report, growing processor time. Look at a
dispatch five minutes after you make it. Work with no progress for the set
time (default 10 minutes for a dispatch that never claimed, 30 minutes for
claimed work with no output; settings `BASHY_STALL_FRESH` and
`BASHY_STALL_CLAIMED`, or `stall_fresh`/`stall_claimed` under `supervise:` in
the approve rules file) is stalled, and every level walks the same ladder in
order:

1. **Nudge**: message the assignee and ask for its status.
2. **Step in**: look at the seat (an approval prompt waiting, quota, an
   error, a dead process), find why and remove the cause.
3. **Reassign** the task within your authority, at most the configured
   number of times. Then escalate. Stepping in to help a stalled manager
   leaves the sprint with that manager.

Record each rung where your level keeps its record (the steward journal,
the sprint card). A healthy slow task, one still using processor time or
writing, is left alone. Never dispatch an unattended seat that needs a
person at its terminal: pass `--yolo` or set `"yolo": true` in the pool settings, as
the refusal says. Only a
go, a credential, a policy or a budget question reaches the person.

**Story or one-off work** (owner, 2026-12-28). Ask one question first: is the
work one-off and simple?

- **Yes:** any worker may do it, a named team member included. No story is
  needed. Whoever starts the worker checks its result. Rule 0 still
  applies to the assistant and steward.
- **No:** it needs a story. Create one with `bashy todo add`. If it needs
  action now, add it to a sprint or create a new sprint.
- **A story needs a named team member** from `bashy agent list`. So does its
  review. Choose an independent reviewer from a different vendor at
  the author's level or higher. Neither coordinator is a default reviewer.
  When no qualified reviewer is available, report the blocker.

## 5. Three strikes: the third time, write it for reuse

Whatever repeats (a script, a manual
step, a failure, a fix that does not hold, a story added to a sprint), the
third time is the signal to pause and re-evaluate, not to stop: weigh the
options again, and if the current route is still the best one, take it, now
knowing why. The hard stop is the budget (time, tokens, cost), never the
count. Rules 5 and 6 are the two common cases.

The owner's rule for repeated work, in any project, for any user:

- **Once:** an ad hoc script or command sequence is fine.
- **Twice:** it is a candidate. Note it (a todo or a kb draft) so the next
  agent can find it.
- **Three times:** stop and write the reusable one before doing it again: a
  `dag.md` target in the repo, or a Bash# skill-script, and record it in the
  kb. Then run that instead of writing another copy.

Count across sessions and agents, not only your own: check `bashy dag list`,
`bashy kb search` and the repo's scripts before you write. A copy kept in a
session scratch folder does not count as reuse; it is lost when the session
ends and no other agent can find it. Keep machine names, logins and other
private values out of the reusable version: read them from configuration.

## 6. Three strikes for plans: the third repeat, stop and replan

The same count applies to plans, for workers and managers alike. When the
same failure, or the same kind of failure, comes back three times, the plan
may be the problem, not the latest attempt. Pause before a fourth try:
re-evaluate the options (including the current route) and write down which
one wins and why. If the current route still wins, continue on it. Stay
within the budget (time, tokens, cost); exceeding it is the hard stop.

- **Releases:** if rc.N, rc.N+1 and rc.N+2 each fail on something new, do
  not cut another. Find what lets defects reach a release (a missing check,
  a test that runs only at release, too much in one release), fix that, and
  cut the smallest release that does the job.
- **Sprints:** if three stories have been added to a sprint and it still
  cannot close, stop adding. Replan it to its KISS/MVP: what is the least
  that meets the goal, what moves to a later sprint, and what check proves
  it is done.

A replan is written down where the work lives (the sprint card, the story),
says what failed and why the new plan avoids it, and goes to the person only
if it changes an approved goal, scope or budget.

## 7. Just enough, no spree

Every plan and every change is the smallest one that closes its item. That
holds for workers and managers alike, and for the autonomous loops (heal,
learn, improve): a defect, an alert or a new idea never widens the change.
A spree is doing more than the item needs: a coding spree (refactors, new
features, extra files nobody asked for), a planning spree (more stories,
sprints or design than the goal needs) or a spending spree (time, tokens or
dollars beyond the budget). Anything larger that you notice goes in as a
backlog todo, not into the change.

Judge your own diff before you hand it in, in everyday words:

- **just enough**: it closes the item and nothing else;
- **a bit much**: it reaches a little further; write one line on why;
- **spree**: it adds a dependency, a verb or a feature the item did not ask
  for, or is several times the size the item needed. Redo it smaller, or
  split the extra into a backlog todo.

Review rejects a spree with the reason, and the change is redone smaller.

## The workflow in one page (owner, 2026-12-16)

**The chain.** owner <- personal assistant <- steward (one per outpost)
<- sprint manager <- worker. The assistant is a seat of the owner, held by
the one session that took it, on any tool or device; it
directs and decides technical questions, never gives a person-only
approval, and is not in the delivery path. Every chain on an outpost
(delivery, standing duties, release, rooms, deputies, requests from other
owners) ends at that outpost's steward. Chains of different owners never
merge; they meet as requests.

**Who is who.** Attribute a launch by a person to that person and record
the tool separately. A launch by the dispatcher identifies a named roster
member. A launch by the service manager identifies the outpost. Refuse
any other origin. Attribution alone grants no team role.

**How a piece of work flows.**

1. Prepare: read it, check what exists, triage, prioritize (blockers
   first; a bug is weighed with features), cut it to about half an hour of
   agent work, write the brief with its decisions. A story is dispatched
   only when it is `ready` (`bashy todo prepare ID`).
2. Spec first: a change to a surface that has a contract changes the
   contract and its assertions before the code.
3. Dispatch: one worker for a small sprint, only when there is a place to
   verify it, never unattended without approvals.
4. Watch: a claim within five minutes or a replacement; whoever assigned
   the work watches it (nudge, step in, reassign).
5. Verify: the story's own automated tests; the full gate once per sprint.
6. Review: short (spec, design, security, tests present and passing), by
   another vendor, about ten minutes, one round.
7. Accept: by the sprint's manager on that review; the story is
   `submitted` until then.
8. Merge only reviewed work under the existing permissions. Publication
   requires its own authorization.
9. Close: a sprint closes when its stories are done; checks that need a
   person are rows in the one UAT sprint, after deploy.
10. Fix forward: a defect is fixed on top, not taken back.

**In balance.** Open work stays under a water mark sized to measured
capacity; at the mark, or when work grows with nothing delivered,
re-evaluate the goals, then merge, supersede and drop. The numbers come
from `bashy otel`, not from a script.

When you could not follow a step, say so on the card and why.

## Before you stop and ask, check

- Is it go/no-go, credentials, policy or budget? If not, it is not the
  person's question.
- Are you about to hand the person a command, a click or a copy-paste?
  Arrange the work under rule 0 or raise the decision behind it.
- Is it technical? Research and decide.
- Does it belong to another agent or sprint? Use the chain.
- Have you written this same script twice before? Write the reusable one.
- Is this the third failed attempt or the third added story? Pause and re-evaluate the options; still within budget?
- Is your acceptance something an agent can run? If not, rewrite it.
- Is your change just enough? Anything extra goes in a backlog todo.
