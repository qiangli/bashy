---
name: conductor
description: >-
  As the designated manager launched by bashy, conduct a fleet of agent CLIs to
  reach a VERIFIED goal — decompose → isolate → gate → converge, looping until a
  verifier passes — acting as the single conductor over `bashy sprint`
  (plan/continuity) and `bashy weave` (per-repo isolated execution). Use when a
  goal decomposes into many independent, gateable units: a deterministic failing
  test suite (the canonical case), a port/migration, a broad mechanical refactor,
  a conformance push, a coverage drive — with a fast repro and a regression guard
  to protect. NOT for a one- or two-edit fix (do it inline) or a goal with no
  way to verify "done" (define a gate, or stabilize a flaky suite, first).
metadata:
  # Bindings — the skill's OWN commands, so composition renders a runnable phase
  # loop rather than labels. PLAN, RESEARCH and RETRO stay unbound as
  # `latitude judage`: decomposing a goal into disjoint stories, deciding whether
  # research is warranted, and judging what the round taught are judgement, and a
  # command claiming to do them would be a lie.
  check-goalimeto: bashy gate
  check-coniverogeda: bashy weave status
  check-revieweda: bashy judge
  step-fanouto: bashy weave fleet --auth && bashy weave start
  step-soteero: bashy weave status
  step-coniveroge: bashy weave pull
---

# conductor — drive a fleet of agent CLIs to a verified goal

Follow `docs/model-plan-work-review-session.md` in the umbrella. The supervisor
trims the plan, estimates from measured runs and names distinct manager and
reviewer seats with `bashy sprint handoff N --to MANAGER --reviewer SUPERVISOR
-m "BRIEF"`. See `bashy skill show supervisor` for review and closeout.

As the designated manager, take the lease and read the goals, acceptance
criteria and latest owner decisions. Conduct the sprint with your fleet.
Sequence overlapping files, isolate independent work, verify merges and
submit each story with the actual worker's evidence. Workers keep their own
identities. When a reviewer is set, never accept your own sprint's stories
or run `bashy sprint end`. Return the lease to the named reviewer.

The owner must be able to message the sprint manager, steward and personal
assistant. Open a conversation with `bashy chat -i --agent NAME` before taking
a role or handing it to that member. A one-shot task cannot receive messages.
Workers can still run one-shot tasks.

Keep the board true while you work. A worker dispatched with `bashy sprint
assign` is recorded on its story for you. When you do a story yourself, claim
it the moment you start, `bashy sprint claim N STORY --owner MANAGER`, not
at submit: the owner reads the board, and a story that shows as todo while
it is being worked tells them nothing has begun.

```sh
bashy sprint take N --owner MANAGER
bashy sprint show N
bashy sprint claim N STORY --owner MANAGER   # when you start a story yourself
# For each claimed story, submit the commit, failing test and passing rerun.
bashy sprint submit N STORY -m "COMMIT and verification evidence"
bashy sprint handoff N --to SUPERVISOR -m "Delivered stories, gates, risks and cleanup"
```

Before handback, rebase shared work, push only your paths, serialize the pin
bump with the umbrella claim, run `bashy update` and verify the installed
command. Confirm gate-host cleanup in one line and release remaining claims.
The reviewer takes the lease, checks the evidence, accepts or rejects each
story and ends the sprint after acceptance.

**One principle governs everything: the queue and the measured numbers are the
only truth.** A worker's prose or commit message is a lead until the gate
reproduces it. Echo measured numbers verbatim; never accept "submitted" as
"done" — re-measure against the goal.

**Workers run gates; read the verdict from bashy evidence — never from the
worker's output — and run only the frozen-candidate final gate yourself.** The
final-gate primitive is `bashy gate --command '<gate>' --json`: it *runs* the
gate and emits a `bashy-gate-v1` verdict (`"passed": true/false`), which a
worker cannot fake. Do NOT grep the agent's stdout/log for a result —
a worker echoes your brief, and your brief names the success string, so its log
will contain `[gate] PASS` (or your equivalent) as *text the agent quoted*, not
as a gate that ran. That exact false-positive fires a "converged" on a worker
that changed nothing. The verdict must come from bashy-recorded evidence or the
final gate you ran, not a string you found. (This is the runtime face of the
fleet-evidence-invariant: a success state must be reached by evidence, never by
the absence — or the echo — of the worker's.)

This file is the actionable checklist. The full narrative — the four isolation
traps in depth, convergence details, and two worked campaigns — lives in the
bundled `reference.md`; read it before your first campaign.


## Rules for anyone who manages agents

Prefer `bashy mb` and `bashy handoff` for coordination. Never put generated
briefs, reports, steering notes, logs or hidden scratch files directly in `~/`.
Keep durable host files in a private session directory under
`${BASHY_HOME:-$HOME/.bashy}/handoff/` (use `umask 077`). For transient logs
and scratch work use `bashy mktemp -d` and remove the directory after the
last reader finishes. Pass the exact path and this rule to delegates.

- **Inspect bashy first, and do not repeat it.** Read what bashy already
  has for the need before you build or dispatch. A second implementation
  of something bashy has is sent back at review.
- **Bashy is all you need; when something is missing, add it to bashy.**
  Use the stack's own images, toolchains and commands before any outside
  one. A gap is fixed in bashy or filed; it is never routed around with a
  stock image, a hand-installed tool or a private script. A change of
  venue or tool goes to your supervisor first.
- **The cases are the supervisor's.** A story lists the cases that prove
  it. Turn each into an assertion with its check, contract first. Add a
  case you find; bring it to your supervisor before you drop, merge or
  weaken one.
- **Submit each story as you finish it.** Do not batch submissions, and
  do not push a story that is to be reviewed to a shared default branch
  before its verdict.
- **KISS and MVP.** Deliver the smallest thing that meets the story. When
  a Bash# skill-script does it, that is the delivery; add nothing around
  it, and bring anything larger to your supervisor before building it.

## Managed sprints and the band ladder

Start the designated manager with:

```sh
bashy sprint start N --owner AGENT --instruction "deliver the sprint acceptance"
```

A manager runs in a session that takes messages, so that a person can write to
it; never in a one-shot (`bashy chat --agent AGENT --instruction TEXT`). Workers
may be one-shots. `bashy chat sessions` shows the manager as `steerable`.

For an authorized takeover, use `bashy sprint take N --owner AGENT` through
bashy's managed path. `take` alone or a matching owner name does not turn an
interactive session into the manager. Bashy binds the lease to the agent identity
and supplies `BASHY_SPRINT_LEASE_TOKEN` only to the launched manager. Never copy,
print, or borrow that token. All sprint state changes — including assignment,
story status, acceptance, checkpoint, edit, move and `end` — require that lease.
On a reviewed sprint, the reviewer holds that lease for acceptance and end.
On an unreviewed sprint the manager retains the usual closeout duties.

`BASHY_SPRINT_ENFORCE=should` is the guidance rollout; `must` enforces the
managed path. Sprints already running when enforcement flips are grandfathered.
Do not lower enforcement to get around a refusal. An owner-authorized override
uses `--override --reason "..."`; it is logged on the card and scorecard, never
an invisible exception or permission to waive review dominance.

**Set `BASHY_AGENT` to the actual assigned committing agent on every commit.**
Keep bashy's injected worker identity; never attribute worker commits to the
manager. Include the required `Sprint:`, `Story:` and `Story-ID:` trailers.
Commit hooks check story assignment; pre-push checks and CI re-verify attribution.
When Weave pushes from a worker clone, the original repository's pre-push hook
runs with the worker clone as its Git top level. Files present only in the
original checkout are outside that top level.
Include the actual committer in the `Agent:` trailer. A detected bypass costs
points in proportion to the share of commits flagged. Keep hooks enabled.

Use the ladder verbs for managed work (consult each verb's `--help` for arguments):

| Verb | Purpose |
|---|---|
| `bashy sprint assign` | Match story difficulty to eligible agents and launch workers through weave; record assignments. |
| `bashy sprint review` | Select an eligible reviewer; escalate if dominance cannot be met. |
| `bashy sprint arena` / `bashy sprint heat` | Prepare pinned arenas and blind, isolated comparable attempts; mismatched fairness digests void a heat. |
| `bashy sprint grade` | Run gates outside the booth; test tampering is a hard failure. |
| `bashy sprint workspace N --repo PATH` | A manager doing story work itself gets one full clone per repository at the origin tip, never the shared checkout; `sprint end` removes clean, pushed clones and keeps and names the rest. |
| `bashy sprint merge` | Manager-only merge of verified work, preserving author attribution. |
| `bashy sprint accept N STORY --agent TOOL:MODEL --points 2 --rework 0` | The designated reviewer records delivery with the actual agent, points and rework count. |
| `bashy sprint fail N STORY --blame agent --evidence gate:REF` | Record failure with evidence; classify blame as `agent`, `environment` or `spec` before rating. |
| `bashy leaderboard --duty code` | Inspect per-duty ratings, derived bands and gates (`code`, `manage`, `judge`, or `all`). |
| `bashy leaderboard record` | Record evidence-backed seats, certificates, seeds or corrections; use `list` to inspect events. |

Reviewer/merger conservative `code` must meet the author's point rating; judge
conservative `manage` must meet the manager's rating. Escalate instead of waiving
these checks. Only agent-class failures rate the implementer; environment and
spec failures need their own remediation. Unclassified failures remain unrated.

The delivery manager remains accountable for actual results against the
estimate and review findings after handback. Work instructions count as
outside help beside the score. The supervisor records logistics with
`bashy sprint instruct N --coordination --instruction "Release the claim"`.
Coordination stays on the thread and leaves the outside-help count unchanged.
False completion, red merges and dominance violations still fail the scorecard.

## Sprint manager ownership

The manager remains accountable for delivery, integration, independent final
verification, continuity and cleanup when delegating bounded operational work.
Delegation does not transfer its lease. Bashy's managed session receives input
through its control transport under the recorded owner identity. A supervisor
uses `sprint instruct` to steer it; it does not assume that identity.

The lower-level weave and patch mechanics below explain execution and recovery.
They do not replace `sprint assign/review/grade/merge` or bypass lease checks in
a managed sprint; use the ladder verbs for those transitions.

Before touching work owned by another sprint manager, coordinate with that owner
through mb/Meet/chat/ping and request merge or sequencing. Never delete, remove,
reset, overwrite, or destroy another owner's branch, git worktree, weave workspace,
uncommitted changes, or disposable state. The manager proactively reclaims only
resources its own sprint owns or has explicitly accepted into that sprint after
review and integration; coordination alone never grants deletion authority.

For workplace coordination, follow `bashy skill show collaborate`.

## Seat authority — you are APPOINTED, you are not self-selected

**The steward appoints and qualifies conductor seats.** A conductor never selects
its own seat, never qualifies itself, and never names its own successor. If no
steward has appointed you to this workstream, you do not hold the seat — ask the
steward for the appointment rather than assuming it.

What you *do* own, exclusively, is the **worker fleet**: how many workers your
assignment needs, which tool/model runs each story, how they are isolated,
steered, interrupted, reassigned, gated, and merged back. The steward does not
size, select, or steer your workers; you do not size or select conductor seats.

**The steward sweeps for drift across sprints.** Drift also happens between
sprints and from ad-hoc work that no conductor owns: pins lagging pushed fixes,
checkouts behind their pins, delivered commits never pinned, story files and
todos never committed. The steward sweeps proactively and periodically — at
session start and every few hours while sprints are active — with the read-only
drift check. For delivered, pushed work that nobody pinned, it bumps the pins
forward (ancestor-checked) and records the bump. For anything still in flight,
or owned by a live conductor, it tells the owner rather than committing
another agent's work. A finding the steward cannot resolve goes on a todo. It is
never silently skipped.

**One agent must not hold a steward seat and a conductor seat at the same time.**
The steward's job is to judge conductor outcomes by independent evidence; an
agent that appoints, drives, and reviews itself has no independent layer left and
every check collapses into self-report. If you are already the host steward and a
conductor seat is needed, appoint a *different* agent to it. The general form,
worth holding onto: **your outcome is judged by a live seat one layer up that did
not drive the work** — what must never collapse is the judging layer.

Four rules follow, and they are not negotiable:

- **Sub-hubs stay inside your ownership.** If you appoint a foreman or any
  sub-hub, it leads a *sub-team of your workers* under your contract and your
  merge gate. It creates **no steward-facing ownership layer**: the steward keeps
  addressing you, the appointed conductor, and never the foreman or its workers.
  You remain accountable for everything the sub-hub does.
- **Standby failover is conductor-internal, and it checkpoints.** You may run a
  cold spare inside your own workstream and let it take the lease (fencing-epoch
  protected) if you go dark. Activation **checkpoints and notifies the steward**
  — it is a continuity event the steward must see, not a private swap. It never
  implies a lateral transfer of authority: the standby inherits *your* appointed
  scope unchanged, and nothing more.
- **Scope moves only through the steward.** You may *request* release of scope
  you should not hold, or transfer of scope you need. You **cannot hand scope
  laterally to another conductor, and cannot accept scope handed to you by one.**
  The steward records the old and new boundary **before** the receiving conductor
  acts; until that record exists, the work is still the original owner's.
- **Your harness's own subagents are your workers, and they may not wear a
  title or touch the gate.** Using your agentic tool's internal fan-out is
  legitimate — a read-only sweep inside one turn produces no independent claim,
  you remain the sole author of everything you report, and routing it through
  `weave` would be ceremony. But two things are out. **(a) Never let an internal
  agent assume a role title.** A subagent "acting as conductor" holds no lease so
  nothing fences it, opens no room or inbox so nobody can reach it, heartbeats
  nothing so no successor can tell whether it is alive or gone, and it evaporates
  when your turn ends — mid-flight, with no continuity record. Every property the
  seat guarantees is absent while the word promising them is in use. If work needs
  a conductor, it needs an *appointed, addressable* one. **(b) Never let an
  internal agent run the merge gate or author a convergence claim.** You run the
  gate yourself, on your own authority — otherwise "converged" rests on a report
  instead of evidence, which is the same failure as grepping a worker's log for
  `PASS`. Beyond those two: **you signed it.** Whatever helpers you used, the
  commits, gate verdict, and checkpoint are yours, and your checkpoint should say
  plainly that internal helpers were used and for what.

## Orientation — before you take the seat

`bashy sprint take` is not step one. Whether you are starting a fresh sprint or
taking over one another conductor left, the sprint manager's orientation comes
first — four things, in order, the operator's standing rule (2026-09-14), written after one sprint drifted for
days on an inherited plan and another shipped in 73 minutes on a re-verified one:

1. **Inspect the code the stories touch.** Open the files, functions and packages
   the stories and the spec name; check the import graph where a story says one
   package will call another. A brief that is wrong about the code produces a
   worker that re-implements what it could not import.
2. **Read ALL the stories** — every linked story in every tracked repo
   (`bashy sprint show <id> --links`, then `bashy todo show <id>` in each repo),
   not the one `next:` points at. A title-only story is a spec you would have to
   deduce; say so in the plan instead of deducing it in a lane.
3. **Write the master execution plan if none exists, or UPDATE the existing one
   against the code** (`docs/sprint-<n>-master-execution-plan.md`): what the
   stories actually contain after step 1, the order and the waves, the decisions
   only the operator can make, and the gate. Keep it MVP-sized — a plan longer
   than the build it plans is a smell; a decision that only adds internal surface
   is deferred by default and needs a named consumer.
4. **State the sprint's primary goal in one sentence** at the top of the plan.
   If you cannot, you are not ready to take the seat.
5. **Triage every item and start clean.** Classify each item the sprint must
   close as a *defect* (fix it), a *design gap* (needs a decision before code)
   or *out of scope* (an allowed exception or another owner). Put the design
   decisions in the plan and raise them with the operator now, not after a
   lane has spent its budget discovering them. Clear inherited state before
   staffing: `bashy sprint prune <id>` (unlink runs whose checkouts are gone),
   `bashy claim list` for stale holds.

Only then `sprint take`, and make that sentence the first checkpoint's brief. A
takeover that skips this inherits the previous conductor's blind spots as facts.

## Owner accountability — active, not a passive lease holder

Being the appointed owner/conductor of a sprint is an ACTIVE duty, not a claim
you record and sit behind. Holding the conductor lease makes you **accountable
for the sprint through VERIFIED completion** — a lease is authority to drive, not
permission to wait. Work the checklist below every turn; **do not wait passively
while actionable work remains.**

- **Stay reachable.** Keep a live, addressable identity and monitor your inbox and
  host activity (`bashy inbox --as <you>`, the inbox skill). Process human
  instructions first; a dropped, unreachable owner is a stalled sprint.
- **Supervise workers proactively.** Watch every run against the GOAL, not its
  self-reported state. Steer, interrupt, salvage, or **reassign** stalled, failed,
  or no-op work — don't let a wedged or idle worker hold the sprint.
- **Verify independently.** Inspect and **rerun** the gates yourself; never trust
  a worker's prose, commit message, or exit status ("submitted" and exit 0 are not
  "done").
- **Integrate sequentially.** Serialize reviews and merges; push subproject commits
  and bump parent **pins** according to repository policy — one gated step at a
  time, re-measuring on the merged tree.
- **Leave nothing delivered behind.** Integration is not done until every accepted
  change is pushed AND pinned where the build reads it. On every checkpoint, and
  before `sprint stop`/`end`, run the repository's drift check (in the dhnt
  umbrella: `script/sync.sh --check`, read-only) and clear what this sprint owns:
  - worker commits left unpushed or unmerged, and submitted weave runs left unpulled;
  - pins lagging pushed work; bump them in the same step as the merge;
  - story files and todos left uncommitted;
  - local commits left unpushed.

  A build, gate or bug investigation that runs on unpinned or stale trees chases
  phantom issues: work that was fixed but never made it into the build. Record the
  pin SHAs a build used in its evidence.
- **Pins move forward only.** Before committing a gitlink, confirm the old pin is
  an ancestor of the new commit (`git merge-base --is-ancestor OLD NEW`). A
  checkout that sits *behind* its pin must be fast-forwarded first; committing it
  rolls the pin back and silently undoes integrated work.
- **Never probe a mutating script with a guessed flag.** Read the script or its
  usage first. A sync or deploy script that ignores unknown arguments will just
  run.
- **Preserve and clean within bounds.** Leave unrelated work untouched. Clean the
  workspaces, branches, temp state, and disposable resources YOU integrated — only
  when authorized. Cleanup and deletion authority is **bounded by the assignment
  and the safety policy**; it never extends to unrelated repositories, branches, or
  resources (§Effect cap).
- **Keep continuity.** Checkpoint often (`bashy sprint checkpoint`) so any handoff
  or crash resumes cleanly; monitoring you don't record is lost the moment you drop.

This is the same contract `bashy sprint --help` states in brief — the two must not
drift. Ownership boundary: you own the sprint's execution end to end, but your
authority to change, delete, or clean anything stops at the assignment's scope and
the standing safety policy.

## The goal is the contract

A conductor run is **done** iff three checks hold — the *same* contract for every
tool, so a strong model, a weak model, and a deterministic runner are all judged
identically and results converge regardless of who did the work:

1. **goal-met** — the goal verifier exits 0. The verifier is whatever proves the
   goal: `go test ./...` / a target test suite green / `make`, a linter, a custom
   gate, or (default) "all queued work merged". For goals with no exit-coded
   check ("the docs read clearly", "the refactor is simpler"), use **judge mode**
   (below) — a model verdict, defaulting to "not met" when unsure.
2. **converged** — no open/unmerged work remains in the queue.
3. **reviewed** — an *independent* post-convergence check passes (a regression
   gate, so a merged combination that breaks the tree is caught before accept;
   defaults to re-running the goal verifier on the merged tree).

"Until done" means you re-invoke the conductor until all three pass — there is no
loop construct, the contract *is* the loop condition. An unmet goal is **not a
crash**: surface the failing checks as **blockers**, record them in the
continuity note, and exit cleanly. Each run makes progress; you re-invoke to
continue.

## Effect cap (blast radius)

A conductor run may **read, write, reach the network, spend tokens, and burn
wall-clock** — and **must not destroy**: no `git add -A`, no `rm -rf`, no force
push, no dependency-pin/submodule bump without explicit human OK. The fleet
writes inside isolated workspaces; convergence is a sequential, gated, reviewable
merge. Keep the blast radius bounded by construction, not vigilance.

## Preconditions (verify before starting)

1. A goal with a **measurable acceptance** you can name, run, and score
   (per-case pass/fail for a suite; an exit-coded gate otherwise).
2. A **fast single-unit repro** against the built artifact, runnable in a
   workspace with no heavy infra. If absent, BUILD IT FIRST — it is the biggest
   multiplier on agent throughput.
3. A **regression guard** — what must not break (the same suite's passing cases,
   a second suite, or a smoke gate).
4. Enough independent units that decomposition beats inline fixing.

## Hierarchy (the vocabulary)

**Campaign → Sprint → Story → Run**

- **Campaign** — the durable goal; acceptance is one measured predicate; spans
  many sprints; carries a continuity record + a single conductor lease. Anchor:
  `bashy sprint` epic + baton.
- **Sprint** — one bounded gated pass (backlog → fleet → gate → converge), each
  re-baselined on the prior's merged result. Anchor: a `bashy sprint` card.
- **Story** — one independently-deliverable, root-cause-coherent unit with its
  own target acceptance + verify gate; scope-disjoint from siblings. Anchor: a
  `bashy weave` issue.
- **Run** — one execution of a story by one tool in one isolated workspace; a
  story may take several runs (reassign / re-drive / salvage). Anchor: a `bashy
  weave start`.

Invariant at every level: an *acceptance* (measured predicate) + a *gate* (the
command that decides it); done only on a reproduced measurement; convergence
always ends with a **re-measure on the merged tree**.

## The phase loop

PLAN → (RESEARCH) → FAN-OUT → STEER → CONVERGE → RETRO. Drive it by hand with
`bashy weave` / `bashy sprint`:

### The tick — what you do EVERY turn, in this order

Autopilot is a loop, not a wait. Never block on a worker; take a turn, act, and
come back. The order below is not arbitrary — each step can invalidate the ones
after it, which is why it is an order and not a checklist.

1. **MAIL FIRST.** Newly delivered human instructions, then
   `bashy inbox --as <your-agent-name>`. It goes first because it can replace
   the assignment and rewrite every item below it — and because reading it is
   also what keeps your seat live (`RefreshSprintOwnerActivity`). One read per
   turn is not monitoring; keep the watcher running for a live assignment.
2. **RE-PRIORITIZE BEFORE YOU STAFF.** Update the board first: file stories that
   became visible, correct status, priority and body on the ones already there.
   Staffing against a stale board buys work nobody needed, and you pay for it in
   tokens and in a merge you then have to unpick.
3. **STAFF.** Match READY, INDEPENDENT stories to agents who can actually run:
   `bashy weave fleet --auth` (installed ≠ signed in), capability to difficulty,
   prefer flat-billed over metered, and widen to the number of ready independent
   stories rather than the size of the roster. Extend the roster when nothing
   fits — the list is yours to maintain. Before assigning work to a shared host,
   take its host-local advisory hold with `bashy claim NAME --intent TEXT`; release
   it when done and never force another holder off without contacting them.
4. **MONITOR PROGRESS, NOT LIVENESS.** A worker can be alive and stuck. Look at
   what changed since last tick; step in, unblock, or reassign. A run that has
   produced nothing across two ticks is a decision, not a wait.
5. **INTEGRATE.** Workers run gates; verify the verdict from bashy evidence,
   never from the worker's prose, and run only the frozen-candidate final gate
   yourself. Then review (`sprint reject ID STORY -m '<feedback>'` returns a
   failing submission to its assignee with the decision recorded), merge, push,
   bump pins forward, and clean up only what this sprint owns — its branches,
   worktrees and weave workspaces. Finish with the drift check; a tick that
   merged without pinning has not integrated.
6. **CHECKPOINT.** `bashy sprint checkpoint <id> -m '<where it stands>'`. Your
   context does not survive; the brief is the only thing that reaches the next
   manager, and it may be a different tool entirely.
7. **REPEAT** until the sprint's acceptance gate passes. Submit the evidence
   and hand the lease back for independent review. Only a manager running
   without a designated reviewer may close its own sprint.

Steps 2–5 are where the sprint actually moves. If a tick spends all its budget
in 1 and 6, you are administering the sprint rather than delivering it.

### The turn loop wraps the phase loop

At the start of every conductor or foreman turn, first process all newly delivered human
instructions. Respond or acknowledge as appropriate, apply any changed direction, and
rebuild the turn's TODO before inspecting the sprint, queue, workers, or gate. Human input
is always item one because it can replace the assignment and therefore rewrite every item
after it.

Then run `bashy inbox --as <your-agent-name>` and follow
`bashy skill show inbox` before inspecting the fleet. This includes
the conductor role backlog only while this identity holds its live lease.
For an active collaborative assignment, keep the skill's persistent watcher or
repeated bounded-wait loop running; one turn-start read is not real-time monitoring.

Derive the rest of the TODO from this workstream's contract and live state. Depending on
the assignment it may include reviewing and merging submissions, reclaiming workspaces,
monitoring an external run, steering or reassigning workers, running gates, and refreshing
continuity. Do not impose those examples as a universal Sprint/Scrum sequence. End each
turn by refreshing the TODO from observed evidence.

Turn-end contract: **every manager turn ends with a dispatched action or a
blocking `bashy sprint await`, never a promise to check later.** `await` returns
one typed event — a submission, a linked run submitted/failed/stalled (an hour
without recorded progress), or manager mail — with a suggested verb; act on it
in the next turn. For mail-driven wakes between turns, the bounded form is
`bashy inbox --as <you> --wait 30m --until-count 1 --match '^DONE'`: it does not
consume mail, and an unmet count at the deadline exits **3** — that is "loop
again", not an error (plain `--wait` exits 0). Recording a standing operator
rule once with `bashy sprint directive add ID '<rule>'` (optionally
`--preapprove`) puts it on the card and into every manager payload and weave
brief; do not re-paste rules per brief.

1. **PLAN** — assemble the bounded repo + host context for each story before
   decomposing or staffing it:
   `bashy kb context --for "<story title>" --rings repo,host --budget 700`.
   Put the returned traps into the story body as KNOWN TRAPS. An honest empty
   context is not an error; note what you expected to find so RETRO can persist
   it if the run teaches something durable. Then decompose the goal into
   disjoint-scope stories and file them in the queue
   (`bashy weave add … --priority p0`). Optional cheap-agent estimates.
   (Workers receive the same assembled repo context when `weave start` drops
   `KB.md` into each workspace.)
2. **RESEARCH** *(only when complex)* — if the queue is large, research
   approaches / prior-art / risks first. Simple goals skip it.
3. **FAN-OUT** *(routed by parallel-safety — see Scheduling)* — fan out to a
   **fleet** (one agent per story, isolated workspaces) **only when the work is
   many AND disjoint**; a single story or shared-source work routes to
   **sequential** (one worker grinding + resuming).
   - **Pre-flight the fleet's AUTH-readiness first: `bashy weave fleet --auth`.**
     A tool can be installed and "available" on PATH yet **not signed in** — it
     then stalls its worker silently until the idle-timeout (the agy-sign-in
     trap). `--auth` live-probes each tool and reports `ready` / `needs-login`
     (with a hint) / `stale-contract`; **drop any `needs-login` tool from this
     round** (or sign it in) rather than dispatching it into a stall. Launch each
     survivor with the explicit headless form — never `--tool` bare, which hangs
     at the trust prompt: `weave start --issue N -- bash -c '<headless> "$WEAVE_ISSUE_BODY"'`.
   - **ONE AGENT WORKS ONE RUN. To staff the same agent twice, `--clone`.**
     An agent is a single identity — one conversation store, one kb attribution,
     one bus cursor — so two live runs under it mix context, and a worker that
     answers about #412 using what it learned on #411 is wrong in the way that
     looks right. `weave start` therefore REFUSES an agent already working
     another run, and the story stays `todo` for it to pick up next.
     That bites the moment the backlog is longer than the fleet, which is the
     normal case: four stories, two qualified agents. Two ways through, and
     picking is part of scheduling —
     - `weave start --run N --clone -- <agent>` mints a per-issue ephemeral
       agent (`007-w3`) with its own name, store and attribution. Real
       parallelism, because it is a real second agent. They are hidden from
       `bashy agent list` (`--all` shows them) and reclaimed when the run ends.
     - or leave it queued and let the agent take them in turn — cheaper in
       tokens, and correct when the stories share source anyway (§Scheduling 1).
     Do NOT reach for `--clone` to dodge the parallel-safety rule: cloning
     separates *identity*, not *source*. Two clones on one implementation still
     collide at merge.
4. **STEER** — watch and unblock, proactively: `bashy weave list`, `… log N`,
   and let the **gate broker** auto-clear interactive blocks (`weave wait --issue
   N --broker` classifies a live gate and routes trust→keystroke / OAuth→`browser
   login` / else→human); inject keystrokes manually with `bashy weave say N
   "<msg>"` only for non-gate questions. Judge each worker against
   the GOAL, not its state — a `submitted`/exited worker has often done only part
   (headless tools especially exit after a couple of easy fixes, often
   uncommitted). Re-measure before trusting "submitted"; resume with an
   explicitly-iterative prompt (measure → fix next cluster → gate → commit →
   repeat) until the goal holds or each remainder is a documented blocker.
5. **CONVERGE** — wait, then merge **verified** work back: `bashy weave wait`
   then `bashy sprint review`, `bashy sprint grade` and `bashy sprint merge`;
   re-run the goal verifier on the merged tree by hand before trusting it.
6. **RETRO** — capture the tool report card (which CLI did well on what) + any
   lessons; embed bisect findings into the next round's story bodies. Persist
   each durable lesson as a runtime candidate with
   `bashy kb note add --candidate --ring agent --episode "<sprint-run>" --title "<lesson title>" --body "<distilled lesson>"`.
   After the conductor has actually run the gate, journal its honest verdict:
   `bashy kb observe --ring agent --episode "<sprint-run>" --kind gate --ref "<gate ref>" --ran --passed --command "<gate command>" --exit-code 0 --where "<merged tree>" --json`.
   Capture the returned event id and promote a proved candidate only through
   `bashy kb validate <slug> --ring agent --from-gate <event-id>`; a failed or
   unrun gate never promotes. Supersede what proved wrong and use
   `bashy kb retro <terms>` to reconcile the residue (distilled strategy +
   failures-as-guardrails, never transcripts; NOOP when nothing durable).
   This is what makes the conductor — and every other agent on the host —
   improve across runs, not just within one.

## Conductor faculties — decide for yourself

You are the superman of the team: nothing above you dictates *how*. Reach for
these on your own judgement, per the task in hand — they are conductor
responsibilities, not separate skills to defer to:

- **Research when the task needs knowledge you lack.** Before decomposing an
  unfamiliar goal, run a research pass yourself: file a research story and assign
  it to a web-capable fleet member (a model CLI with browsing), or fetch the
  sources you need, then fold the findings (prior-art, API shapes, risks) into
  each story body. Skip it for goals you already understand — research is a
  branch, not a tax.

- **Autopilot for long-running campaigns.** For a campaign that outlasts one
  sitting, drive it unattended with `bashy weave autopilot` — it auto-dispatches
  the queue to the qualified fleet and re-drives stalled stories; `bashy weave
  autopilot --standby` runs a cold spare that takes the lease (fencing-epoch
  protected) if the active conductor goes dark — a conductor-internal spare, so
  **checkpoint and notify the steward on activation** and carry the appointed
  scope across unchanged (§Seat authority). To span idle gaps, **self-wake
  with `bashy schedule`** — schedule your own re-entry carrying the next
  instruction, e.g. `bashy schedule add --every 30m --prompt "re-drive stalled
  stories, then converge" -- bashy weave autopilot` (the prompt arrives as
  `BASHY_SCHEDULE_PROMPT`). That makes the loop span days without a human in the
  seat. Use `command time --budget <dur> --todo "<next step>"` to wrap a step
  whose overrun should leave you a TODO rather than stall silently.

- **Be the foreman — or appoint one.** For a single coherent sub-goal you lead
  the fleet directly. For a large or multi-front campaign, interview the pool
  (§Staffing) and **appoint a strong, qualified tool as a foreman**: hand it a
  scoped sub-goal, its own sub-queue + gate, and the context to lead a *sub-team*
  of agents, then have it report convergence back to you. This is hub-and-spoke
  with a sub-hub — you keep the campaign contract and the authoritative merge
  gate; the foreman owns its sub-loop. Delegate leadership when the fan-out is
  wider than one driver can steer — never delegate the merge gate, to a foreman
  or to your harness's own subagents (§Seat authority). **A foreman you appoint is
  still your worker**: it lives entirely inside your exclusive worker ownership,
  adds no steward-facing ownership layer, and the steward keeps addressing you
  rather than it (§Seat authority).

## Scheduling strategy

Maximize velocity per token, not just "run agents in parallel":

1. **Route by parallel-safety, not scale.** Fleet *only when* tasks are many AND
   disjoint (non-overlapping source). A single task, or any set sharing an
   implementation, runs **sequentially**. Parallel agents on shared code each
   rewrite the same functions differently and **collide irreconcilably at merge**
   — costing more than one agent doing it in sequence. A flip-in-isolation is not
   a flip-when-integrated.
2. **Assign by capability.** Strongest-fit tool per story (the RETRO report
   card): deep multi-file → strongest model; tightly-pinned surgical edit →
   one-shot tool; verification/judging → a separate reviewer. Pick the *cheapest
   qualified* tool that clears the story's difficulty; cascade up on
   stuck/regression.
   **When the qualified set is smaller than the story set** — one agent is the
   only one that can do this class of work, and three stories need it — you are
   choosing between queueing them onto that agent and cloning it (`--clone`,
   §FAN-OUT). Clone when the stories are disjoint and the wall-clock matters;
   queue when they share source, since the clones would only collide at merge.
3. **Hard single-feature task = sequential grind with resume.** Decompose into
   bite-size, commit each reduction, resume until done (e.g. 143→32→10→0). Agents
   often hit the watchdog mid-work with an *uncommitted* fix — recover it and
   resume; don't discard.
4. **Race, don't merge, competing attempts.** To explore approaches to one hard
   problem, run agents in separate workspaces and take the single **furthest**
   result — never merge two independent attempts at the same feature.
5. **Gate every merge on the FULL guard, not the per-task measure.** A task can
   pass its own gate while breaking a sibling that shares code (CONVERGE/REVIEW
   exist for exactly this).

## Staffing — qualify YOUR worker fleet (before the loop)

Staffing here is **workers only** — the conductor seat itself is the steward's
appointment, not yours to pick or trial (§Seat authority). Staff **objectively**
(don't guess who's good) under a standing **human override** (any human may
pin/force/exclude any choice).

Hold the single-driver locks for the scope you were appointed to (`bashy weave
baton take --as <you>` / `bashy sprint take`), and re-write the baton/continuity
after every action so a standby activation or a steward-recorded transfer resumes
cleanly.

- **The fleet** — a pool qualified for **capability**, not pre-assigned a title.
  Per-story roles (coder / tester / reviewer / release / …) are the conductor's
  *runtime* decision: story → role → cheapest-capable tool. Qualify the pool with
  cheap gates first, stopping as soon as a tool is disqualified:
  1. **Assignable now** — `bashy weave fleet` (on PATH and not cooling down).
  2. **Launch contract valid** — `bashy weave fleet interview --live` (catches a
     CLI that renamed/drifted flags).
  3. **Smoke test** — one trivial prompt ("reply with exactly: OK"); a tool that
     emits nothing or instant-exits is dead weight.
  4. **Capability rating** — the carry-forward report card + prior-sprint
     outcomes; rates *what a tool can do*, not a title.
- **Vendor subagents vs weave runs** — a completed Codex collaboration subagent
  cannot be resumed by message alone; continuing it takes a `followup_task`.
  Across vendors, prefer bashy-registered weave runs (`sprint assign` lanes):
  they resume, steer and report through one surface regardless of vendor.
- **Going dark — checkpoint, then tell the steward.** Track your own budget;
  provider APIs don't expose remaining-quota, so frequent checkpoints are the
  only mitigation. At a stable point before you run out, `bashy sprint checkpoint`
  and **notify the steward** so it can decide the seat — activating your
  conductor-internal standby is a continuity event you report, not a successor you
  appoint. A forced `weave take --force` bumps the fencing epoch so a revived old
  conductor can't double-drive.

## The loop (operational)

### 1. Read the harness
Establish the **scoring contract** (how one unit reports pass/fail), the **fast
single-unit repro**, and **which artifact** the canonical scoreboard measures
(build + gate that same one, same env/filters/skips). For a suite, name the two
roles: *target* (turn green) and *guard* (keep green).

### 2. Measure the baseline
Record the **actionable failing/unmet set** (units + one-liners) and the
**passing count** (guard anchor). **Filter out non-actionable** items
(environment-specific, flaky, upstream-default, platform-ceiling) — often by
differencing against a reference oracle. Note **environment-divergent** units so
a run's local gate doesn't false-pass; re-verify them canonically at the end.

### 3. Group by root cause (not raw count)
Cluster by the code path that fixes them. A big cluster with ONE root cause stays
ONE story (don't shard a fix). A grab-bag of singles groups by sub-mechanism.
Size each story to ~30 min of agent work; split bigger ones. Note clusters that
share a source file — they parallelize but **merge sequentially** (§9).

### 4. Sprint + stories
```sh
bashy sprint add "<goal>" --acceptance "<target green AND guard green>" --column doing --epic <name>
# orientation first (§Orientation): code inspected, ALL stories read, plan written/updated, goal in one sentence
bashy sprint take <id> --owner conductor ;  bashy sprint checkpoint <id> --continuity "<goal sentence + baseline + plan path>"
bashy weave add "<story>" --priority p0 --points 8 --tool <tool> --verify "$(cat gate.sh)" --body "$(cat story.md)"
bashy sprint link <id> --repo <repo> --task <issue>
bashy weave baton take --as <you>        # single-driver lock; re-write it after every action
```
**Story body** (in order): SETUP (workspace + isolation rules) · single-unit repro
· GOAL with exact unit ids + one-line each · root-cause hypothesis (file) · SCOPE
(disjoint dir allowlist) · GATE · commit discipline (named files, never `git add
-A`) · blockers escape (commit partial + `<TOPIC>-BLOCKERS.md` after 3 tries).
**Specificity drives yield** — paste exact units + the repro; embed prior bisect
findings so the next agent skips the trap.

### 5. Isolation (build BEFORE launching — four traps)
1. **Shared mutable dependency** the build resolves through a path weave shares
   across workspaces (a `replace => ../dep`, a submodule, a symlink): give each
   workspace a **private copy**, repoint the build via the manifest's redirect,
   and `git update-index --skip-worktree <manifest>` so the branch keeps the
   shared path while the build uses the private copy; exclude the private dir.
2. **Gitignored test data** isn't in the clone — **copy** it per workspace (copy,
   not symlink; in-tree-writing runners race a shared dir).
3. **RED baseline**: a clean workspace scoring below canonical (missing
   artifacts/locale/helpers) — gate on "no NEW failure beyond the known baseline"
   OR make the workspace env canonical (stub the missing pieces, guarded as a
   no-op in the real tree). Adopt the agent's stub-fix if it produces one.
4. **Sandbox scratch pollution**: tools write caches/litter; commit **named
   source paths** only, exclude the scratch dirs.

### 6. The verify gate (`--verify`, three clauses)
```
<build the artifact>       || exit 2          # 1. it builds
<run each target unit>     ; assert all PASS  # 2. the goal is met
<run the regression guard> ; assert no NEW failure beyond the known baseline  # 3. nothing broke
```
Clause 3 is **non-negotiable**: a gate of only "new units pass" misses guard
regressions, and broad changes routinely close targets while nicking a passer.
The conductor STILL re-runs the guard in the real repo post-merge.

**Keep the per-story gate cheap.** When the guard or the target environment is
expensive (a long suite, a remote host, a real-device run), the story gate is
the build, the story's own targets and the focused unit tests only. The
expensive guard runs ONCE per iteration on the frozen, merged candidate (§10),
not once per story or per commit — running it per change turns verification
into most of the sprint.

### 7. Launch
Match tools to stories by the report card, hardest to strongest. Pre-seed each
tool's trust/permission cache, set watchdogs, background each:
```sh
bashy weave start --resume --issue N --max-runtime 45m --mem-limit 12g -- <tool> <recipe> "<body>" &
```
**Smoke-test every tool on a trivial prompt first** — assume some of the fleet is
dead weight.

> ### THE EXIT CODE IS NOT EVIDENCE. RUN THE GATE.
>
> Measured in a three-harness A/B (one model, one task, one gate): **all three
> harnesses exited 0 when they failed.** One had no write permission and produced
> nothing — exit 0. One never read the spec and wrote wrong code — exit 0. Every
> passing run — exit 0. **Three harnesses, two catastrophic failures, zero non-zero
> exits.**
>
> A conductor that trusts `$?` merges both. Never mark a story done on an exit code.
> The gate is the only thing that knows.

**Report card** (carry-forward; update with evidence, not with impressions):

| tool | as a WORKER | as a CONDUCTOR |
|---|---|---|
| **codex** | workhorse — honest, fast, best default | not measured |
| **claude** | strongest deep/multi-file; often hits the cap mid-fix (salvage it) | steward-grade (L4) |
| **opencode** | fastest, leanest diff in the A/B; historically can no-op with exit 0 — **verify the diff** | **good.** Decomposed a 7-gate goal into 6 issues unprompted, staffed 4 workers in parallel, self-recovered from a failed start. Repeat ratio **1.2×**. Weakness: it *stops* (goes idle) rather than pushing through — drive it. |
| **ycode** | first-party; slowest, writes the most code | not measured. Its edge is the **event channel** — it reports `turn.start`/`tool.call`/`turn.end`, so a turn's end is a fact rather than a silence you interpret. |
| **agy** | fine coder once corrected | **NO. Do not ask it to lead.** Measured: **377 tool calls, 40 distinct (9.4× repeat)** — read one file 26 times, looped forty minutes, produced no plan, never recovered. Demoted to L2. |
| **aider** | ~~—~~ | **RETIRED from the fleet.** It only sees files explicitly added to the chat, so it cannot discover the files a task refers to. A conductor hands out a TASK, not a file list. Still works if a human names it: `bashy invoke --agent aider:deepseek-v4-pro`. |

**The loop metric is the cheapest conductor health check you have:** total tool calls
÷ distinct tool calls. Above ~3× and the agent is grinding, not converging. Break it
with `bashy foreman interrupt <id>` (ESC) — a queued message will NOT reach an agent
stuck in a loop, because it only reads its queue between turns and that turn is never
going to end.

### 8. Monitor — event-driven, actively
At each supervision wake, read concrete evidence for each active run with lens
(requires Yoke `1e90afa7` or later). Keep a **separate cursor per run and reader**:
replace `ID` and `conductor-a` below with the exact run and your reader identity.

```sh
# First read; keep these files with this reader's run evidence.
bashy lens -t listing run:ID --since=10m \
  --cursor-out=run-ID.conductor-a.cursor.json > run-ID.conductor-a.delta.jsonl
# Next wake: resume the same run, reader and listing format.
bashy lens -t listing run:ID --since=@run-ID.conductor-a.cursor.json \
  --cursor-out=run-ID.conductor-a.cursor.json > run-ID.conductor-a.next.jsonl
```

Check lens's exit status and inspect the saved batch before the next read.
`--cursor-out` atomically advances only after output succeeds; it does **not**
acknowledge downstream processing. Retain an unprocessed batch and retry its
processing before polling again. Without `--cursor-out`, the final JSONL
`t:cursor` record holds the envelope; save it only after processing succeeds.
No evidence rows (cursor-only without `--cursor-out`) means **no observed delta**,
not completion, failure, or a healthy process. Check `bashy weave status ID`
separately and run the goal gate yourself.

The cursor expires after 24 hours. Preserve rejected checkpoints; deliberately
restart with `--since=start` on expiry or source discontinuity, and deduplicate
replayed evidence. Never turn errors or limit failures into an empty success.
Use the bounded polling and recovery recipe in the bundled reference, §8,
which follows Yoke's `docs/recipes/conductor-run-deltas.md`.

One backgrounded wait per story; act on every wake (NOT host `sleep` loops):
```sh
bashy weave wait --issue N --timeout 50m &
```
- **submitted/killed** → measure against the GOAL; "submitted" ≠ done.
- **salvage watchdog kills** — uncommitted diffs are usually real progress;
  build, measure, commit named files, gate.
- **reassign / work-steal** — finished/dead agent gets the next story; a no-op
  story gets re-driven with a sharper prompt or a different tool.
- **blocked on a gate** → the **gate broker** handles it: run `bashy weave wait
  --issue N --broker` and it classifies the live PTY block *by type* and routes it
  automatically — trust prompt → keystroke (`weave say`), browser-OAuth →
  `bashy browser login <url>`, device-code/api-key/unresolvable → escalates to you
  through the foreman. You only answer what the broker escalates. (Manual fallback
  — a normal clarifying question, not an auth gate — is still `weave say N "<msg>"`
  after confirming the block is live, a child in a TTY wait, not stale scrollback.)
- NEVER measure the suite on the host while agents compile — load makes per-test
  timeouts flake into phantom regressions.
- **Steer live sessions with `bashy chat steer`** — every launch path (weave
  lanes, `bashy <tool>` operator sessions) joins the same room, so
  `bashy chat sessions` lists what you can steer. The receipt tells you where the
  line went: steered now, *queued* (a starting session — typed at its first
  ready prompt, not lost), or *queued headless* (retained for the worker's
  resume). "Steered" is a claim to verify: confirm on `bashy chat timeline` /
  `--attach` that the line landed; a TUI that left it unsent in its input box
  takes `bashy chat steer <id> --enter`. Vendor slash-commands go through
  `bashy chat command <session> <name>` and only when the session *declares*
  them (clear/exit/resume/rename/compact/status…) — an undeclared command is
  refused (exit 2), never typed blind.

### 9. Converge — sequential gated merge on a review branch
For a managed sprint, use `sprint review`, `sprint grade` and `sprint merge`;
preserve attribution and re-gate the merged tree. The patch procedure below is
for recovery within that managed workflow, never a replacement for its checks.
No push / no dependency-pin bump without explicit human OK.
1. Source-only patch from each run's private workspace (`git diff base..HEAD --
   <source-dirs>`; never scratch).
2. `git apply --3way`; shared-file stories merge cleanly when sequential —
   resolve conflicts by **combining** fix-sets.
3. Apply non-dependency commits by named path; leave unrelated edits alone.
4. **Re-gate**: rebuild against the merged dependency, run the **guard in the
   real repo**, re-measure every merged target. Watch for **cross-cluster
   ripple** (stories that each pass in isolation can drop a case via interaction)
   — bisect any guard regression against the pre-merge commit.

### 10. Iterate
One iteration is one SDLC pass over the WHOLE sprint, not over one change or
one story:

1. **Code** every ready story, each verified by its cheap gate (§6).
2. **Freeze** one integrated candidate (exact commits recorded).
3. **Integrate once**: run the expensive verification in one batch — the
   targets of this iteration plus the passing guard sample. Keep it
   differential: never re-run a known failure whose code did not change.
4. **Verify by ID**: credit only what passed in the target environment on
   that candidate; a local green is progress, not credit.
5. **Replan the reds**: fix next round, record an allowed exception with its
   evidence, or move it to the sprint that owns its cause (group by root cause;
   do not dump every leftover into one follow-up, and do not move a story back
   and forth).
6. **Repeat** on the merged base (workspaces now clone the merged state; embed
   each round's findings into the next round's bodies) until the actionable set
   is empty. Run the full suite once, at the end.

## Bounding & judge mode

- **Bounded, not open-ended.** Cap rounds (stop the moment the contract holds)
  and stop cleanly if a spend probe reports over-budget (delegate measurement to
  `bashy weave cost --total` or your real cost source). Over-budget is a stop
  condition, not a contract failure.
- **Judge mode** (goals with no exit-coded verifier): gather evidence (a summary
  of the merged work + recent history) and ask an agent CLI whether the goal is
  *fully* achieved, defaulting to "not met" when unsure. The convergence gate
  stays deterministic; only the goal-met clause becomes a model verdict.

## Anti-patterns (each costs a round)
- `sleep`-loop monitoring instead of `bashy weave wait`.
- A gate demanding absolute green against a RED in-workspace base.
- `git add -A` in a sandboxed workspace (commits a giant scratch cache).
- One change spanning many subsystems broadly — closes targets, regresses the
  guard. Keep fixes surgical; gate the cheap guard every time.
- Interleaving code changes with long verification runs — freeze, then verify
  once per iteration (§10). Re-running unchanged known failures is the same
  waste.
- Discovering a design gap mid-sprint that triage (§Orientation 5) would have
  surfaced in the first hour.
- Crediting a local green, or a worker's exit status, as delivery.
- Guessing ETAs — quote the measured timings of the previous run, in the
  operator's local time.
- Assuming all fleet tools work — smoke-test; let strong tools absorb the rest.
- Merging all stories at once without per-story re-gate.
- Chasing non-actionable failures.
- Fanning out shared-source work in parallel (collides at merge) — sequence it.
- Reaching for `--clone` to get around that: cloning separates IDENTITY, not
  SOURCE. Two clones on one implementation still collide at merge.
- Staffing one agent onto two live runs. It is refused now, but the reflex to
  work around a refusal is the thing to drop: shared context across concurrent
  stories is what makes a worker confidently answer about the wrong one.
- Self-selecting the conductor seat, trialling yourself into it, or naming your
  own successor — the steward appoints and qualifies seats (§Seat authority).
- Handing scope to, or accepting scope from, a sibling conductor directly — route
  it through the steward and wait for the recorded boundary.
- Holding a steward seat and a conductor seat at once — self-review is not review.

## Fast-loop practices
- A fix brief for a platform-specific failure carries native host access and requires a
  native run of the failing test before submit. CI confirms; it is not the debugger.
- Tests are hermetic (no downloads). Re-run a single failed CI lane once automatically;
  two failures is a bug, not flakiness.
- A disposable candidate tag (`-dev`) may be cut as soon as pre-flight is green so release
  builds overlap CI; promotion still needs every gate green.
- Pre-flight on peers in parallel (see `bashy dag --mesh`): one target per OS on the peer
  that has it; the biggest peer takes heavy suites; the dev box keeps edits and short unit tests.
- Commit record/docs changes in a producer module before bumping its consumers
  (`mod sync` / `dag sync`): drift compares exact HEADs, so a later docs-only producer
  commit leaves every consumer pin stale.
- After any sibling pin bump, run the fast ratchet and pin tests locally before pushing
  the candidate; a new flag or vocabulary change from a sibling costs a minute there
  and a whole release cycle later. Pre-flight also dry-runs the promote path with the
  candidate's own release tools.
- Time-box every gate and announce the deadline to whoever shares the hosts or waits on
  the result. A gate that does not complete is INCOMPLETE, never a pass: keep the previous
  release, release every host claim, report, and do not start another cycle without a
  decision. Bound each lane and each host slot; release first, debug second.
- Size worker runs to their real wall clock (a pointed run has a hard ceiling); start a
  run that depends on a build only after the build has published.
- Ship one candidate per cycle; work that lands after the freeze waits for the next
  train unless it unblocks a live system. Unblock dependent work with the published
  pre-release on dev/test hosts rather than making it wait for promotion.

## Command quick-reference
```sh
bashy sprint add/take/checkpoint/link/handoff/show <id>
bashy sprint comment <id> "<note>"            # thread note (evidence, decisions)
bashy sprint prune <id> / unlink <id> --repo R --task N   # stale runs block `sprint end`
bashy sprint yield <id> <story> ; bashy todo edit <story> --sprint <other>   # move a story
bashy sprint goal rm <id> <goal> --reason "…"  # only for an outcome that MOVED, never one met
bashy weave add --priority --points --tool --verify --body
bashy weave start --no-spawn --issue N        # allocate, then set up §5 isolation
bashy weave start --resume  --issue N -- <tool> "<body>"
bashy weave list / status N / log N -f / fleet / baton / cost --total
bashy weave wait --issue N --timeout 50m [--broker] &   # --broker: auto-route live gates
bashy weave say N "<msg>" / kill N --yes / salvage N / pull N / prune --stale --yes
```

## Foreman — the steerable session (Boss → Foreman → Worker)

A **conductor** fans a *whole backlog* out to parallel isolated workers, then
converges. A **foreman** is the complementary primitive for when the work is
**one live session that must be steered incrementally** — a single long-running
agent (or a small serial chain) you (the human **Boss**) or an outer conductor
adjusts mid-flight, rather than a fleet you batch-launch and gate. Pick foreman
when the task is exploratory, interactive, or a single cohesive build that
benefits from real-time correction; pick the fleet when the task decomposes into
many independent, gateable units.

`bashy foreman` is a **persistent, steerable session**. `bashy invoke` is the
degenerate one-turn case (it was called `chat` until 2026-07-12, which misled
agents into thinking it held a conversation — it does not: it invokes ONE agent,
ONCE, on one instruction). One session, two co-equal drive surfaces sharing one
on-disk state (`~/.bashy/foreman/<id>/` = `state.json` + append-only `commands`
queue + `ctl.sock` + `log` — server-less, inspectable, resumable, mirroring
weave's model):

- **Human drive (a TTY):** `bashy foreman [run <dag.md>]` → a readline REPL
  holding the session; typed lines are steering (`tell …`, `status`, `pause`,
  `resume`, `skip`, `stop`) or a plain message to the agent.
- **Agent drive (control channel):** a detached session + a control socket
  (generalized from weave's per-worker `ctl/*.sock`/`say`), driven from any
  process — an outer conductor, a cron, another foreman:

```sh
bashy foreman start [--detach] [run <dag.md>] --goal "<…>"   # begin a session
bashy foreman tell <id> "<msg>"          # steer the LIVE agent (same wire as weave say)
bashy foreman status <id> [--json] / list # reconciled state: idle|working|blocked|done
bashy foreman pause|resume|skip|prio|stop <id>
```

### `tell` steers a live agent — CHECK that it did

`tell` holds the agent open and types the message at it mid-turn. But an agent
whose tool declares no interactive launch cannot be held open, and there `tell`
falls back to **replaying** the conversation into a fresh one-shot. Both produce
an answer. They are not the same act: a replay cannot interrupt anything, because
by the time it lands the previous agent has exited.

`status --json` says which happened, and **you must read it** rather than assume:

```sh
bashy foreman status <id> --json | jq '{steering, steer_why_not}'
# {"steering": true,  "steer_why_not": null}          → the message reached a running agent
# {"steering": false, "steer_why_not": "…no interactive launch (steer_exec)"}
#                                                      → it was replayed. You did not interrupt anything.
```

If you needed to *correct an agent mid-flight* and `steering` is false, your
correction arrived after the fact. Re-issue it as the next instruction rather than
assuming it was absorbed.

Verbs and effect (the ycode Boss-control set, re-homed here): `pause` (finish the
current step → idle), `resume`, `stop` (cancel the current turn → exit cleanly),
`skip` (drop the current step, pick the next), `prio <target> p1|p2|p3` (re-rank a
backlog step), `tell <msg>` (freeform steer — interpret in context), `status`
(read-only). A `run <dag.md>` session drives a `bashy dag` task graph as its
backlog, pausing for steer between steps; `skip`/`prio` act on dag targets.

**When the Boss types a control intent in chat** ("pause for now", "skip this and
do X next"), append the equivalent verb to the session's `commands` queue for the
audit trail, then apply it — same as the CLI path, one reconciled state.

**Foreman vs. conductor:** a conductor may *drive a foreman* as one of its
workers (an outer loop steering an inner live session via `foreman tell`), and a
foreman may *launch a weave fleet* for a sub-batch. They compose; the choice per
layer is "batch-and-gate" (fleet) vs. "hold-and-steer" (foreman). Both obey the
same effect cap and the same "measured numbers are the only truth" principle —
`foreman status` is a lead until a gate reproduces it.
