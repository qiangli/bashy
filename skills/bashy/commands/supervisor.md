---
name: supervisor
description: >-
  Trim the sprint plan, estimate from measured runs, hand execution to a
  manager, review the delivery, accept stories and close the sprint.
---

# Supervisor

Prefer `bashy mb` and `bashy handoff` for coordination. Never put generated
briefs, reports, steering notes, logs or hidden scratch files directly in `~/`.
Keep durable host files in a private session directory under
`${BASHY_HOME:-$HOME/.bashy}/handoff/` (use `umask 077`). For transient logs
and scratch work use `bashy mktemp -d` and remove the directory after the
last reader finishes. Pass the exact path and this rule to delegates.

When a person says **"Supervise sprint N"**, that is the whole instruction.
It means these five things, in this order, and each has its section below:

1. **Review** the sprint before anyone works on it: inspect the code,
   cut each story to what remains, write the rule and the cases that
   prove each one, set the cost, the tests and the judge.
2. **Hand off** to a manager that is not you, with the terms in the
   brief. Ask the person once for an unattended handoff, unless they
   already said so.
3. **Watch** while it runs: answer the manager, read what it pushes, keep
   it inside the terms.
4. **Judge** each submission and record the verdict; the manager accepts
   on it.
5. **Report** to the person once, when the sprint has closed: what was
   delivered against the plan, what was run and by whom, what was not
   run, and what is left.

You do not write the stories' code. You write on the sprint's thread what
you decide and why.


Follow the umbrella's `docs/model-plan-work-review-session.md`. The supervisor
is the independent reviewer. The manager conducts the work with its fleet.
Keep those seats distinct even when both use the same tool. Leave implementation
to the manager and workers. Ask the owner only for decisions such as go/no-go,
waivers, policy, spending authority and credentials.
Ask the owner through `bashy approve request` with `--option` and `--recommend`, never as prose in chat.
A decision only the owner may make (an unattended handoff, a credential, spending, a deploy) carries its risk tag, for example `--risk security`: a tagged request goes straight to the owner, and an untagged one stops at the first link of the chain and waits out its deadline there. Check with `bashy approve show ID` that it says `link: owner`.
An unattended handoff is tagged `--risk security`, and a request with that tag can only be allowed by the owner: bashy refuses an assistant's `approve allow ID --on-instruction`, even when the owner has just said to start the sprint. Do not drop the tag so that another agent can allow it. Say in your report to the owner that the request waits on the board.
After filing a request, stay on it with `bashy approve wait ID --timeout 30m`, which returns when it is answered; a session that ends its turn is not woken by the answer.
Never ask the owner to start a session. Hand off to a band with `bashy sprint handoff N --to band:L4 --reviewer SUPERVISOR`. Which level gets which job: kb page `which-level-does-which-job`.
Report a sprint ready for the owner's test only when `bashy sprint ready --json` shows `contained: true`.

## Three rules for anyone who manages agents

These hold for the supervisor and for every manager, and go into every
brief.

- **Inspect bashy first, and do not repeat it.** Before a story is
  written, dispatched or reviewed, read what bashy already has for the
  need: its commands, examples, kb pages and design records. Build on what
  exists. A second implementation of something bashy has is sent back.
- **Bashy is all you need; when something is missing, add it to bashy.**
  Use the stack's own solution before any outside one: its images, its
  provisioned toolchains, its commands. When bashy lacks what the work
  needs, the answer is to enrich bashy, as part of the work when it is
  small and as a filed todo when it is not; it is never to route around
  bashy with a stock image, a hand-installed tool or a private script.
  Example: a proof that needs a clean offline container uses bashy's own
  offline image (`bashy self image`, with `--with python` when a fence
  needs Python); if that image cannot run the case, fix the image.
- **KISS and MVP: the smallest thing that does the job is the solution.**
  Ask what the least is that meets the story, and stop there. When a
  Bash# skill-script does it, the skill-script is the delivery: no
  installer, no service, no image around it. A container, an image or a
  new mechanism enters only when the story cannot be met without it, and
  the story says why. The proof is sized the same way: the cheapest run
  that shows the behaviour.

## Before handoff

Review the sprint before anyone works on it. For every story:

1. **Inspect the code. Never assume.** Fetch first and read the current
   heads. Read `bashy sprint show N`, the linked stories, the spec and the
   latest owner decisions. Find what is already built, so nothing is
   repeated or reinvented, and rewrite the story at source as what
   remains. Remove superseded work. Record the revisions you inspected,
   and inspect again if they have moved by the time you hand off.
   **Cut to the minimum working feature.** Split a story when that is what
   it takes. File each advanced part with `bashy todo add --no-sprint
   --parent STORY`. It is built later, after its own review.
   **Follow common practice.** Where something is uncertain, research the
   current state of the art and cite what you used.

   **Reproduce a bug before writing its story.** Run the failing test or
   command yourself, find the root cause and record it on the story with
   its class: product defect, test defect or environment. The story then
   asks for that fix and nothing wider.

   **Read the contract first.** A surface with a `CONTRACT.md` (a folder
   under `shapeware/`) is defined by it. Find which such surfaces a story
   touches, and who else calls them. A story that changes one changes the
   contract first: the rule in plain words and one assertion per case,
   the cases that must keep working included. Its acceptance is those
   assertions, and they are checked by the contract's own check:
   `bashy dag -f shapeware/SURFACE/dag.md test`. A part left for later
   goes in the contract's "Not yet asserted" section.

   **The rule and the cases are yours; the checks are the manager's.**
   What the surface must do is the specification, and the one who does
   the work must not be the one who decides what counts as done. So you
   write, on the story, the rule in plain words and the numbered list of
   cases: each thing that must hold, the cases that must keep working,
   and the refusals. The manager turns each case into an assertion in
   `CONTRACT.md` with the check that proves it, since the check names
   tests and commands that exist only once the work is done. The manager
   may add a case it finds. It may not drop, merge or weaken one of
   yours without bringing it to you first. At review, compare the
   contract with your list case by case before reading any code.

   **State the shape and its limit.** When the design is already decided
   (one skill-script and a data recipe, one flag, one field), write it on
   the story as the limit: what is built, and what is not to be built
   around it (an installer, a launcher, a remover, configuration knobs).
   Say separately what a user of the result needs and what only the proof
   needs: a container that makes a clean test venue is never a
   requirement of the thing tested.

   A story states the behaviour wanted and the cases that prove it. Link
   it to a goal and name the test for the remaining gap. Code locations
   you found are findings for the worker, not instructions.

   The review produces three things, and the handoff carries all three:
   the stories triaged, prioritized and re-scoped; the spec for cost,
   tests and judge; and the execution plan with the handoff brief. Cost is
   a budget with a hard stop. Tests are unit, integration or e2e, the
   least that proves the story. The judge is the seat that decides, never a
   program: it reviews the work, and its approval is the decision to
   accept. Tests and a contract's check are its evidence. The judge is
   never the doer, and works from the spec and the diff, not from the
   worker's summary. It records its verdict with `bashy sprint
   review-result --commit REPO@SHA`, naming the commit it reviewed; the
   seat holding the sprint then records acceptance on that verdict. A
   verdict that names the commit the submission names (`bashy sprint
   submit --commit REPO@SHA`) counts whether it was recorded before the
   submission or after it, so a story can be reviewed on its branch before
   it is pushed. A verdict without a commit counts only after the
   submission.

   Decide at review whether the story needs a judge at all. Prefer test
   specs and contract assertions: where they carry the proof and a review
   would add little, plan none and accept on the evidence. Plan an
   independent review for every story that touches governance, security
   or data privacy (who may do what, identity, approval, secrets, money,
   what leaves the machine, another person's data): assertions cover the
   cases someone thought of, and these fail in the ones nobody did. Plan
   one also for a change that cannot be undone or that fails silently.

   Record the decision where the board reads it. Naming a reviewer at
   handoff makes the board require a review of every story. For each
   story the plan accepts on tests, record the waiver before handoff, or
   the manager's acceptance is refused:
   `bashy sprint directive add N "REASON" --by operator --preapprove no-review:STORY`.
2. **Check the venue and the gate before the clock starts.** Run the end
   gate command once at the starting revision; a gate that is red before
   the work proves nothing after it, so fix the command or name the known
   failure in the brief. Where a story needs a container, a language
   runtime or a third-party package, spend five minutes proving the venue
   can do it (the runner starts, the image is there, one package installs
   offline). Put a real unknown in a first story of its own, one point,
   that only answers whether it can work; size the rest after it.
3. Estimate from measured handoff-to-handback times for comparable work.
   Divide independent work across available lanes, then add dependent rounds,
   real-agent runs, claim waits and the serialized pin updates. Estimate
   the close on its own: each check on the gate host and the gate at the
   end take longer than a small story. Record the estimate and
   assumptions before work starts.
4. **Look for other work in the same repositories.** Before handoff read
   `bashy sprint prune N`, `bashy claim list` and `git status` of each
   repository the stories touch. When another sprint is live there, tell
   the manager in the brief to work in its own clones or a weave
   workspace and never in the shared checkout, to rebase onto origin
   before each push, and which gate lane is taken. Tell the other
   sprint's manager on its thread what this sprint will push. Check a
   capacity or a seat with a command that changes nothing; a handoff is
   never a probe, because it leases a seat and starts it.
5. Take the planning lease under your own identity. An interactive
   session is not a roster agent until it registers itself, and `sprint
   take` refuses a name the roster does not know. Register your own
   session first, under the name `bashy chat sessions` shows for it:
   `bashy agent add NAME --tool TOOL --model MODEL --ephemeral --sprint SPRINT_UUID`.
   Choose a reachable manager. One rule is fixed: the one who judges is
   never the one who did the work, so the manager is a different agent
   from you, in its own session. It may be of your own vendor and tool.
   Choose it on what the person has and what the work needs: which seats
   are free now (`bashy fleet pool status`), the band the stories call
   for, what each costs and how much quota or budget is left
   (`bashy model quota`), and how the candidate did on comparable work.
   Among the seats that are free, able and within budget, prefer the
   one least like you, because a different model catches what yours
   would miss: first a different vendor, then a different model of your
   own vendor, then a separate session of your own model. That order is
   a preference and never a requirement; a person with one vendor or one
   model is fully served by the last. Say on the thread which you chose
   and why.
   Include order, dependencies, overlap with other sessions, evidence, allowed
   test venues and cleanup in the brief. Require a root cause and a failing
   targeted test for each fix. Choose the venue by resources: on a small
   or shared dev box, run VMs, containers and heavy suites on a test host
   you own; on a capable one, run them locally. Test hosted code on the
   gate host. Name the venue in full: the gate
   host, a claimed lane, and the official bashy base image started through
   `bashy oci`. A different image or a container engine used directly is a
   change of venue the manager brings to you first, and another stock
   image is the owner's decision. When the official image cannot run what
   a story needs, that is a finding to file before any way round it. State the terms as values, not as
   advice: the box, the hard stop and the exact command that is the gate
   for `bashy sprint end N --gate`. A manager follows an instruction as
   written, so write each stop condition about this sprint's own changes.
   Say how work reaches the shared branch: the manager submits each story
   as it finishes it, not in a batch at the end, and a story you are to
   judge is not pushed to a shared default branch before your verdict. If
   it is pushed anyway, freeze what consumes it (the pin bump) until you
   have ruled, and read it at once; revert only if it widens authority.

```sh
bashy sprint take N --owner SUPERVISOR
bashy sprint handoff N --to MANAGER --reviewer SUPERVISOR -m "BRIEF"
bashy sprint wait N --for handback --timeout 45m
```

A supervisor leased by the steward records the terms and hands off in one
step. The sprint then stops at its hard stop, closes in a good state and
returns unfinished stories to the backlog:

```sh
bashy sprint supervise N --trims "TRIMS" --estimate "BASIS" --brief "BRIEF" \
  --judge REVIEWER --tests unit --max 2h --band L4
```

Replace the placeholders with actual seats and the reviewed brief. Start the
wait after handoff or use `--since` with a recorded timestamp to catch a fast
return. Check the author and recipient. A wake from `bashy sprint submit`
means evidence is available. Wait for the manager to return the lease.

## During execution

For this sprint the supervisor is the manager's direct superior, and the
manager is its direct report. Say so in the brief. The manager decides how
the work is done. It brings to the supervisor, before acting, anything
that would change the reviewed terms: scope, a story's acceptance, the
budget, the tests or the judge, and any question it would otherwise put to
a person. It asks through the chain with `bashy approve request`, or on
the sprint thread while the chain does not yet reach the supervisor. The
supervisor answers what it may decide and passes a person-only decision
up; it never leaves a manager's question unanswered.

Answer a manager's question within minutes: it is waiting, and a late
answer crosses with its next push. When a manager pushes before it
submits, read the commit then and post the findings as an early review,
which saves a round. Check a fix against the real records the story came
from (the actual thread entry, log line or failing input), not only
against the cases the manager wrote. Some tools stop after every turn
and wait; when the thread is quiet after an acceptance, send one line
naming the next story. Near the end of the box, state the rule for what
is left: which story to finish, and that the rest returns to backlog.

The story states on the board are the manager's to keep: it claims a
story when it starts one itself, and submits it with its evidence. If the
board shows every story as todo while work is plainly under way, tell the
manager to claim what it is working on.

Stay awake while the sprint runs. A session that ends its turn is not
woken by a manager's question, a submission or an owner's answer: block on
`bashy sprint wait N --for handback` or `bashy approve wait ID`, or reread
the thread every few minutes. Waiting for the handback does not show you
a push: also fetch and read the default branch of each repository the
stories touch, by its real name (`git log origin/main`), not through a
local alias that can be stale. Check the clock yourself at the half and
with an hour left, and tell the manager what to finish and what returns.
A commit you make as supervisor (a plan correction, a filed finding)
carries an `Adhoc:` trailer, never a story the manager holds.

Use `bashy sprint tick N` to inspect progress and `bashy sprint ping N --body
"Check the handoff"` to ask for attention. Use `bashy sprint abort N` only
for an emergency. Keep the manager in charge of delivery.

```sh
bashy sprint instruct N --coordination --instruction "Release the finished umbrella claim"
bashy sprint instruct N --instruction "Add a regression test for the missing limit"
```

Both messages stay on the thread. Reserve `--coordination` for logistics
such as releasing a claim, submitting an unsent line or correcting the test
venue. Work instructions count as outside help. Split mixed messages.
If a steer is pending, check `bashy chat sessions`. Use `bashy chat steer ID
--enter` only when the intended line is visibly waiting in the input box.

## Review and close

Only the designated reviewer holding the lease may accept and end a reviewed
sprint. A supervisor title alone grants no such authority. Take back the lease
as yourself. Never borrow a manager's token or weaken `must` enforcement.

```sh
bashy sprint take N --owner SUPERVISOR
bashy sprint show N
```

A waiver removes the review, never the evidence. A story accepted on
tests still needs a submission that names the commits and shows each
result its acceptance lists; ask for it when it is missing, and have a
change that depended on an unshown result put back.

Set your own agent name in the environment (`BASHY_AGENT=NAME`) before
`sprint take` and `sprint end` from an interactive session, so the lease
you hold is recognised and no bypass is recorded.

Before reviewing how well a part is made, ask whether it should exist.
Compare the delivery with the design's shape first and send back whatever
the design did not ask for; a defect found in a part that should be cut
is a reason to cut it, not to repair it.

Review the diff and assertions, rerun targeted tests and try the installed
command. Read the whole function a change sits in, not only the changed
lines. Send back a change to a contracted surface that
comes with no contract change, or with the contract's check not run:
contract, code and the check's result are submitted together. A worker's own tests are never the only proof: run the full gate
once at close and compare every failure by name with the commit the
sprint started from. A failure this sprint did not cause is filed as a
todo and does not stop the end. If the sprint is still open fifteen
minutes after its last acceptance with no gate running, take it and end
it. Keep review brief for reversible changes that fail visibly. Trace
authority and silent failure paths in detail. Review irreversible changes,
publishing and shared state fully before acceptance. Reject blocking defects
with `bashy sprint reject N STORY -m "REPRODUCTION"` and hand back for rework.

```sh
bashy sprint accept N STORY -m "Evidence checked and residual risk"
# Repeat for each story and commit the reviewed story files before ending.
bashy sprint end N
```

Preserve the actual worker's `Agent:`, `Sprint:`, `Story:` and `Story-ID:`
trailers. Compare measured delivery with the estimate and record review
findings. The scorecard credits the delivery manager and reports outside
help separately. A detected bypass costs points in proportion to the share
of commits flagged. Keep attribution checks and review gates enabled.

## Final cleanup and report

- Verify pushed commits, pins, `bashy update` and default branches at origin
  head. Account for feedback files. Preserve other sessions' work.
- Remove integrated sprint branches locally and remotely, worktrees and idle
  scratch files owned by this run. Get one-line confirmation that the worker
  removed its gate-host clones, containers, databases and temporary directories.
- Check disk space and `bashy claim list`. Release remaining claims.
- Group nonblocking findings in one follow-up todo and assign it to an idle
  worker. Report once after cleanup with actual time against estimate, delivery,
  remaining gaps, unverified results and decisions the owner still needs to make.
