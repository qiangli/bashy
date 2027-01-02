# Chain of command Contract (`CONTRACT.md`)

## Rule

Each outpost has one steward. Every local reporting role has exactly one
path up to that steward. The fixed path continues through the owner's
assistant seat to the owner. These seats exist even while vacant. The hub
carries requests. It holds no seat in this chain.

Use agent verbs for members and team verbs for reporting roles.
The `--reports-to` flag names the immediate parent of a role.
`team assign` joins them. The person may manage the tree through an
attended tool. A member may manage only its own subtree. Every change
must preserve a path to the steward, at most six edges for a custom role.
Removal moves children to the removed role's parent. Reject an invalid
change without saving it and give a working repair.

A person's session can take the assistant seat. It cannot approve a
decision reserved to the person. For contracted work, the owner's supervisor
records approval of a delivery it reviewed. A verdict names the commit it
reviewed and a submission names the commit it delivers; at acceptance a
verdict counts for the delivery whose commit it names, whether it was
recorded before the submission or after it, within the same delivery round
(claim to accept). A verdict that names another commit, or none, counts only
when it was recorded after the submission. A later request-changes still
wins. A contractor lease
never grants that power. For ordinary work the manager accepts a story on its
evidence, even with no assistant session. bashy provides the review as a
tool and imposes it on nobody: a review by a different vendor is required
only on a sprint that turns it on, with an operator directive carrying the
rule `require:review` or with a named reviewer, and removing that directive
turns it off. Where it is on, the owner may still waive it for a story
whose outcome is a fact (a test result, a ruling): a directive with the
rule `no-review:STORY` (or `no-review:*`) lets the manager accept, and the
acceptance names the directive. A blanket pre-approval waives no review. A
refused acceptance names the commands that resolve it: the review request,
the waiver, and the directive to remove.

Whoever runs a verb that writes on a sprint thread is recorded as itself:
a comment or a review note carries the caller's identity when it has one,
and the explicit `--author` where the verb offers it; a caller with no
identity is recorded under a name no seat holds — unless it proves it
holds the lease (the token it presents, or the lease's recorded instance
and session), in which case it is authored as the holder. A managed
manager session and a pool seat write as themselves; lifecycle entries
the holder itself makes keep the holder's name; the holder's token still
authorizes accept and end. A lease bypass notice names the cause and the
command that fixes it, in every enforcement mode. The scorecard at sprint
end credits the manager that delivered: when the reviewer holds the lease
at end, the last holder of the lease that is not the reviewer is credited,
however the lease came back — handed back or taken back; with no other
holder, the reviewer is credited as today.

Whoever assigns work watches it. The steward acts on measured stalls,
including an expired sprint box without an extension. Use the configured
response interval. Preserve work before stopping anyone. Assertions
A-37 to A-44 are the first iteration of the steward duty (Sprint 914 W2,
from Sprint 902 story 74c3aa3d3254). Each is mandatory.

A sprint that runs with no person in the loop is bounded, and the bound is
set before the work is handed over. The steward leases the supervisor at
the band the host sets, 5 unless it sets another. With no seat at that
band the steward leases nobody and names both repairs. A supervised
handoff records an independent judge, a test level and a hard stop, and is
refused without any one of them; the refusal names the missing flag. A
handoff made without supervision is not refused: it names the review rule
and goes ahead. A fix starts unattended only for a kind on the host's
list, `bug` unless the owner widens it; a report of another kind is
logged with the reason and starts nothing. Once a supervised sprint's
hard stop has passed its budget is spent. No story joins a supervised
sprint that is running: an explicit link is refused with the command that
files it with no sprint, and a new todo that would have joined it by
default is filed with no sprint and says why; a story already in the
sprint may be linked to it again (A-56, Sprint 930). The two
values a triage seat writes decide what starts with no person and how big
it may be, so the seat is told what they mean: the four priority levels,
and the point scale with its estimates, read from the ladder. A fix whose
points are off that scale is refused, with the scale named (A-57, A-58).
Assertions A-48 to A-55 state
these rules (Sprint 929, added after the fact: the behaviour shipped with
no assertion, which the surface's own rule forbids).

The steward may lend its seat for a short time. A deputy holds the
steward's authority over one scope (listed sprints, or an epic) for a time
box, under the steward's current epoch. Only the steward grants or revokes
a deputy. A grant names one instance, resolved to its UUID when it is made;
a grant to an unknown or retired instance, or to a bare name, is refused.
A grant belongs to that instance alone: a later instance that reuses its
label, or a principal that only carries the label as a name, inherits
nothing (a new grant to the new instance is a separate act).
Inside its scope a deputy may perform the steward's four acts (activate,
fence, judge, gate), and each is recorded in the journal under the
deputy's instance. It may not act outside its scope, perform a fifth act,
grant or revoke deputies, make an integration decision or release the
seat. It may not conduct inside its own scope or judge work it conducted
or authored. A stale or zero epoch, expiry or revocation ends its
authority, and a damaged journal is refused rather than read around. The
rule is the same whatever the occupant is built with, a supported agentic
CLI or an agent framework: authority follows the instance, not the tool.
A-69 to A-77 state it, citing the steward's existing tests (Sprint 943).

Request a member; never start one yourself. The person, or an agent whose role
is above the one it asks for, asks the dispatcher for a named member or for a
band, in the role of manager or worker, and gets a lease on one live session. A
worker has no role below its own: it asks its manager, and a worker's own
request is refused with that hint. The member keeps its
id, name and inbox; the session is fresh for each lease and ends on release.
A lease by name is refused while that member is leased. A band lease asks for
capability, not for a person: it may run several sessions of one binding up to
the vendor's limit. Only members the person enabled on this
outpost can be leased. An unattended request is refused unless approvals were
settled beforehand (`yolo`), and leasing never turns that on. Whoever may read
the pool may see who is busy, never the lease token of another's session.
A lease must not lift its caller: an agent leases only for a role below its
own, and only the sprint handoff passes a manager's work to another manager.
There, only the sprint's own manager, its supervisor, a host seat or the person
leases the next one. A handoff to a session that is already live gives no right
to type into it: whoever may not steer it reaches it by mail.
A lease ends with the session that asked for it or at its time limit, eight
hours unless --for says otherwise. A sprint's lease ends with the sprint
instead, because a sprint outlives whoever started it. The token goes to the
holder alone, in a private file or --json, and never into a command line, log,
error or room post.

Steering follows the chain. The person may steer any session on the outpost.
The person is a plain terminal with no agent above it, or the console sign-in.
An agent session is never the person, attended or not. Steering is every write
to a session's terminal: a line, a queued line, Enter, an interrupt, an
approval grant. One check decides them all where the bytes reach the terminal.
An agent may steer a session whose member holds a role below its own in its
own chain, one it leased, or one its launch record says it launched itself. An
agent never grants an approval for itself or upward. Every other steer by an agent is refused, names the message
command to use instead, and reaches no terminal. Sending mail is never a steer
and stays free for every session: a live session gets it as a line that names
its sender, with control characters removed, so mail is never a command or a
key press. A session's own steer queue takes no mail.
A caller whose identity cannot be proven is refused and is never taken for the
person; a missing or changed environment marker gives nothing. The person needs
a terminal program or a login above the command, so a detached process, tmux,
screen and an editor's terminal are refused and pointed to a plain terminal
window or the console page. These rules keep agents in their place. They do not
stop a hostile process of the same account, which can reach the sessions
without bashy. The system's own
senders are known by their code path inside the process, not by a name, flag or
variable a caller can set. Every steer, accepted or refused, is recorded: who,
whom, by which role or lease, and when, without the text. A steer that fails
half way says what was sent.

The Steward window is a door, not an open port. Its server makes a new
secret at each start and keeps it in memory and in one private file in
the bashy home. The tray's Steward item and `bashy steward window open`
read that file for one purpose: to ask the server for one link that is
good for one opening and a short time. Opening the link sets a cookie the
page's own code cannot read, and that cookie or the owner's sign-in is
the only way a browser gets in. A program that reads the file may present
the secret in a header instead. Every other request is refused, whatever
its method, stream or socket, on the Steward routes and on the rooms the
same port serves, and the refusal says how to open the window. Only the
sign-in page, what it loads, and the health probe answer with no
credential. A restart ends every cookie and link that came before, and
the secret is in no address, argument list, log, error or page. A request
that says it came through the relay counts only with outpost's signature
on it, which a local program cannot write. An agent session opens the
window by no verb. Keep working: the sign-in page, the owner's sign-in,
the health probe, the room behind the console, a relayed request outpost
signed, and the outpost's own services. A program of the owner's own
account can read the private file, the limit the steering rules name.
A-121 to A-136 state it (Sprint 975).

The Sprint page and the Team page have a switch "Show private", on by
default and remembered in the browser. Off, the owner looks at the VISITOR
facet of the same records; the names are the facets of the relationship
stamps, owner and visitor, and the page asks with `facet=visitor`. No word
and `owner` are the owner's whole view; `member` answers like visitor until
members by circle are built, and so does every unknown word. It is a VIEW
for the owner who shows or records the pages, NOT an access right: a facet
narrows what is shown, changes nobody's identity and adds no right;
whoever may read the page may turn the switch on, and the console's gate
alone decides who may read. `bashy sprint board --public-only` is the same
choice on the command. Every sprint and every story is public or private,
set with `bashy sprint visibility`; the mark is a local record of its own
beside the sprint store and is on no card and in no story file, and a
sprint's mark counts only for the card with its uuid. Unknown is private.
A story needs a visible sprint AND its own public mark: a story of a
private sprint is private whatever its mark, and a story without a mark is
private also in a public sprint, whatever repository it lives in.
`sprint visibility N public --with-stories` marks the stories the sprint
has at that moment and prints them; a story marked private stays private
and a story added later is private until marked. For a visitor the server
leaves private items out of the record before anything is derived from
it, by one function (record, facet, marks): the list, counts, totals,
progress figures, search, a panel's rows, the next story, the live updates
and the Team page's assignments hold public items only, equal to the
answers of a store that holds only the public things, and a private story
asked for by its address answers exactly as one that does not exist. Of a
public sprint the number, title, status, the names of its manager,
conductor and reviewer, its story counts and its public stories stay; the
free text its card quotes (comments, continuity notes, directives, epic,
plan reference, acceptance text) is left out, because it can name private
things. The panel of sprints that await the owner's test quotes acceptance
text and the commits of a delivery: the visitor's view has no such panel.
Paths under a
home folder, this computer's name, account names and the words the owner
listed are left out of every answer; the command and the page read the
same marks once for the filter and for those words. Every other record of the console
asked for with a narrowed facet, the vendor and account strip, requests
to the person, the agenda, the runbooks, the leaderboards and any record
added later, answers 404 until it has a filter of its own; nothing is
served and then hidden by the page. The Team page shows roles in sprints,
not tasks: a member keeps its role in a public sprint beside one in a
private sprint, and the text of a task is left out for a visitor for every
task, because the record does not tie that text to a story. The visitor's
view manages nothing: no control to add a member or to change a role. Open,
not built: `sprint show --public-only`, and the same option on `sprint
list` and `sprint next`; member views by circle or group. A-227 to A-238
state it (Sprint 1006).

## How assertions are judged

Use one isolated work directory and fresh home per run, in order.
`session human` invokes the built bashy without vendor markers.
`session attended` uses the agent-identity terminal fixture, checking
each role mutation's recorded account and channel. `session unnamed`
has a vendor marker without the harness. `session gotest PKG NAME`
requires an exact passing test in the pinned module and fails on a
missing or skipped test. Use stand-ins only, with no live seats.

## Output rules

Compare plain stdout then stderr with the indicated exit status.
The initial empty outpost has no assigned holders or sprint roles.
The host template round trip precedes custom roles so it saves one role.

## Not yet asserted

Cross-session and cross-vendor mailbox and memory, reports arriving with
no session, simultaneous channels, other owners'
chains, and extra delivery, standing duty and room templates are deferred.
Later steward work includes token, money and per-story budgets, automatic
extensions, repeated-recovery limits, re-triage and automatic redispatch.
The close at the hard stop (no further dispatch, the gate run, failures
filed as todos, unfinished stories returned, the sprint ended and the
reviewer woken once) is proven by `TestSprintHardStopSandbox` in
`github.com/qiangli/yoke/pkg/weave`. That test needs the built driver and
is skipped by this launcher, so it is run on the gate host beside this
judge and is not asserted here. The supervised refusal of a manager named
as its own judge, and the lock on recorded terms, are not asserted.

The Steward window's tray item is not asserted here: the tray is its own
module and needs a desktop webview toolkit to build, so `TestStewardOpenLink`
and `TestWindowCommand` in `bundled/tray` run in that module and not through
this launcher. The live relay through a running outpost is not asserted;
A-134 proves the signature check on a request signed as outpost signs one.

A deputy whose occupant is an agent built with a framework is not
asserted. Sprint 943's probe found the CrewAI example (`examples/crewai-crew`)
cannot reach it on its restricted path: an unattended home cannot grant a
deputy, the crew's tool list offers no steward act, and the crew's bashy
MCP session carries no launch principal to attribute an act to. Todo
5d82ef97 records the commands, the messages and what would have to change.

### A-01
Exactly one vacant steward reports through the assistant to the owner.
```console
$ session human team show
assistant (vacant)  [host] -> owner
owner (vacant)  [host]
steward (vacant)  [host] -> assistant
```
exit: 0

### A-02
The owner seat is fixed.
```console
$ session human team rm owner
team: role "owner" is a fixed seat
  fix: bashy team show
```
exit: 1

### A-03
The assistant seat is fixed.
```console
$ session human team rm assistant
team: role "assistant" is a fixed seat
  fix: bashy team show
```
exit: 1

### A-04
The steward seat is fixed.
```console
$ session human team rm steward
team: role "steward" is a fixed seat
  fix: bashy team show
```
exit: 1

### A-05
A second steward cannot be grafted.
```console
$ session human team add steward:two --reports-to steward
team: role label "steward:two" is invalid or reserved
  fix: bashy team add custom-role --reports-to steward
```
exit: 1

### A-06
Apply the shipped release role.
```console
$ session human team apply release --scope host
apply: release:host -> steward [host]
```
exit: 0

### A-07
Save the host roles as a template.
```console
$ session human team save saved --scope host
save: saved (1 roles)
```
exit: 0

### A-08
Remove the original role.
```console
$ session human team rm release:host
rm: release:host
```
exit: 0

### A-09
Recreate it from the saved template.
```console
$ session human team apply saved --scope host
apply: release:host -> steward [host]
```
exit: 0

### A-10
Clear the fixture.
```console
$ session human team rm release:host
rm: release:host
```
exit: 0

### A-11
No write without attribution.
```console
$ session unnamed team add release-check --reports-to steward
team: no attached speaker for a team change
  fix: reopen the assistant in your terminal or launch a registered member through the dispatcher
```
exit: 1

### A-12
The terminal remedy succeeds.
```console
$ session attended team add release-check --reports-to steward
add: release-check
```
exit: 0

### A-13
Edit the role.
```console
$ session attended team set release-check --budget 3
set: release-check
```
exit: 0

### A-14
Seat a member.
```console
$ session attended team assign release-check --to robin
assign: release-check
```
exit: 0

### A-15
Release the seat.
```console
$ session attended team vacate release-check
vacate: release-check
```
exit: 0

### A-16
Remove the role.
```console
$ session attended team rm release-check
rm: release-check
```
exit: 0

### A-17
Refuse a disconnected role and give a valid parent.
```console
$ session human team add desk
team: a new role requires --reports-to
  fix: bashy team add desk --reports-to=steward
```
exit: 1

### A-18
Refuse a disconnected role and give a valid parent.
```console
$ session human team add desk --reports-to missing
team: parent role "missing" does not exist
  fix: bashy team add desk --reports-to=steward
```
exit: 1

### A-19
Refuse a disconnected role and give a valid parent.
```console
$ session human team add desk --reports-to assistant
team: desk: no path to steward
  fix: bashy team add desk --reports-to=steward
```
exit: 1

### A-20
The suggested parent works.
```console
$ session human team add "$(cat examples/roles.txt)" --reports-to=steward
add: desk
```
exit: 0

### A-21
Attach a child.
```console
$ session human team add branch --reports-to desk
add: branch
```
exit: 0

### A-22
A cycle is refused.
```console
$ session human team set desk --reports-to branch
team: branch: cycle at "branch"
  fix: bashy team set desk --reports-to=steward
```
exit: 1

### A-23
The proposed repair succeeds.
```console
$ session human team set desk --reports-to=steward
set: desk
```
exit: 0

### A-24
Removing the parent preserves its child.
```console
$ session human team rm desk
rm: desk
```
exit: 0

### A-25
The child now reports directly to the steward.
```console
$ session human team chain --from branch
branch (vacant)
steward (vacant)
assistant (vacant)
owner (vacant)
A blocking question goes to `bashy approve request`, not to the console: it reaches the first link of your chain that can answer.
```
exit: 0

### A-26
Depth 2 is valid.
```console
$ session human team add r2 --reports-to branch
add: r2
```
exit: 0

### A-27
Depth 3 is valid.
```console
$ session human team add r3 --reports-to r2
add: r3
```
exit: 0

### A-28
Depth 4 is valid.
```console
$ session human team add r4 --reports-to r3
add: r4
```
exit: 0

### A-29
Depth 5 is valid.
```console
$ session human team add r5 --reports-to r4
add: r5
```
exit: 0

### A-30
Depth 6 is valid.
```console
$ session human team add r6 --reports-to r5
add: r6
```
exit: 0

### A-31
Seven reporting edges exceed the limit.
```console
$ session human team add r7 --reports-to r6
team: r7: depth 7 exceeds maximum 6
  fix: bashy team add r7 --reports-to=steward
```
exit: 1

### A-32
The shallower retry works.
```console
$ session human team add r7 --reports-to=steward
add: r7
```
exit: 0

### A-33
A member cannot move outside its reporting subtree.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestAgentCanOnlyChangeItsReportingSubtree
PASS TestAgentCanOnlyChangeItsReportingSubtree
```
exit: 0

### A-34
The owner’s instructed vendor session holds the assistant seat while the harness lives.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestAssistantTakeoverFromOwnVendorSession
PASS TestAssistantTakeoverFromOwnVendorSession
```
exit: 0

### A-35
The assistant cannot take a request reserved to the person, even with a later delegation.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestChainReservedTagRequiresPersonAllowance
PASS TestChainReservedTagRequiresPersonAllowance
```
exit: 0

### A-36
On a sprint that requires review, a manager accepts with independent approval without needing an assistant.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintIndependentApproval
PASS TestSprintIndependentApproval
```
exit: 0

### A-37
Notify the manager of a worker with no output on the card and by message. Inaction through the interval triggers recovery.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestStewardReportsWorkerStall
PASS TestStewardReportsWorkerStall
```
exit: 0

### A-38
Nudge a stalled manager exactly once before recovery.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestStewardNudgesManagerOnce
PASS TestStewardNudgesManagerOnce
```
exit: 0

### A-39
After no response, save every branch or patch before stopping processes, release seats and claims, park in backlog, record done, submitted and saved work, and report up once.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestStewardReapsAndParks
PASS TestStewardReapsAndParks
```
exit: 0

### A-40
Wait for an in-flight merge, push or gate before reaping.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestStewardWaitsForCriticalSection
PASS TestStewardWaitsForCriticalSection
```
exit: 0

### A-41
Treat an expired box without extension as stalled, then reap after an unanswered nudge. Honor a recorded extension.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestStewardHonorsSprintExtension
PASS TestStewardHonorsSprintExtension
```
exit: 0

### A-42
Leave a producing seat inside its budget alone.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestStewardLeavesProducingSeat
PASS TestStewardLeavesProducingSeat
```
exit: 0

### A-43
The hourly line counts stalls found, acted on and reaped.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestStewardHourlyStallCounts
PASS TestStewardHourlyStallCounts
```
exit: 0

### A-44
The steward registers the stalls duty and feeds it the manager and workers of the selected sprint with their measured output.
```console
$ session gotest ./internal/agentos TestStallSeatsFromRoster
PASS TestStallSeatsFromRoster
```
exit: 0

### A-45
On a sprint that requires review, the owner's directive waives it for the story it names, and nothing else does.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintOwnerWaivesReview
PASS TestSprintOwnerWaivesReview
```
exit: 0

### A-46
With no review required on the sprint, a manager accepts a story on its evidence and no review is asked for.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintAcceptReviewIsOptIn
PASS TestSprintAcceptReviewIsOptIn
```
exit: 0

### A-47
With no prepared-story requirement on the sprint, an unprepared story is claimed without a refusal.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintClaimTakesUnpreparedStoryByDefault
PASS TestSprintClaimTakesUnpreparedStoryByDefault
```
exit: 0

### A-48
The steward leases the supervisor at band 5 by default and at the band the host configures.
```console
$ session gotest ./internal/agentos TestSuperviseTick
PASS TestSuperviseTick
```
exit: 0

### A-49
With no seat at the supervisor band the steward leases nobody, and the error names both repairs: enable a seat, or lower the band.
```console
$ session gotest ./internal/agentos TestSuperviseTickNamesTheFixWhenNoSeatMeetsTheBand
PASS TestSuperviseTickNamesTheFixWhenNoSeatMeetsTheBand
```
exit: 0

### A-50
A supervised handoff is refused without a judge, a test level or a hard stop, each refusal naming its flag. With all three it dispatches and the card carries the terms.
```console
$ session gotest ./internal/agentos TestSuperviseSandbox
PASS TestSuperviseSandbox
```
exit: 0

### A-51
A triaged fix of kind bug may start unattended. One of kind feature may not, until the host's list names it.
```console
$ session gotest ./internal/agentos TestSuperviseBoundedKinds
PASS TestSuperviseBoundedKinds
```
exit: 0

### A-52
The kind the rule reads is the kind stored on the item.
```console
$ session gotest ./internal/agentos TestSuperviseKindsFromStore
PASS TestSuperviseKindsFromStore
```
exit: 0

### A-53
A report about bashy itself of a kind outside the list is logged with the reason and queues nothing, at every autonomy level.
```console
$ session gotest github.com/qiangli/yoke/pkg/shape TestBashySourceTriageRoutesByAutonomy
PASS TestBashySourceTriageRoutesByAutonomy
```
exit: 0

### A-54
A sprint's budget is spent only when a hard stop was recorded and has passed. A failed gate yields test names for its todos, never its output.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintBudgetSpentAndFailureNames
PASS TestSprintBudgetSpentAndFailureNames
```
exit: 0

### A-55
A handoff to a manager with no reviewed terms names the review rule and goes ahead. A pause that names no manager prints nothing.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestReviewRuleIsNamedWhereAManagerIsHandedASprint
PASS TestReviewRuleIsNamedWhereAManagerIsHandedASprint
```
exit: 0

### A-56
No story joins a supervised sprint that is running. An explicit link is refused through todo add, todo edit and meet adopt, naming the command that files it with no sprint. The default link files the todo with no sprint and says why. An unsupervised sprint and a supervised backlog sprint still accept links, and a story can still be taken off. A story already in the sprint may be linked to it again: it joins nothing.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestNoStoryJoinsASupervisedRunningSprint
PASS TestNoStoryJoinsASupervisedRunningSprint
```
exit: 0

### A-57
The triage brief gives the meaning of each priority level and the point scale with its estimates, taken from the product's own tables.
```console
$ session gotest ./internal/agentos TestTriageBriefDefinesLevelsAndScale
PASS TestTriageBriefDefinesLevelsAndScale
```
exit: 0

### A-58
A triaged fix needs points on the scale. Points off it are refused with the scale named, and points on it pass.
```console
$ session gotest ./internal/agentos TestTriageRefusesPointsOffTheScale
PASS TestTriageRefusesPointsOffTheScale
```
exit: 0

### A-59
A thread entry a caller writes — a comment or a review note — is authored by the caller's identity, by the explicit `--author` when the verb offers it, and by a name no seat holds when the caller has neither an identity nor proof it holds the lease; never by a seat it did not prove it holds.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintCommentIsAuthoredByItsCaller
PASS TestSprintCommentIsAuthoredByItsCaller
```
exit: 0

### A-60
A managed manager session — lease token in its environment, with or without an agent name — and a pool seat write as themselves, and lifecycle entries the holder itself makes keep the holder's name.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintHolderAndSeatWriteAsThemselves
PASS TestSprintHolderAndSeatWriteAsThemselves
```
exit: 0

### A-61
The holder's own token still authorizes accept and end: with the holder's agent identity in the environment the saved lease token is read, and no bypass is recorded.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintHolderIdentityStillAuthorizesAcceptAndEnd
PASS TestSprintHolderIdentityStillAuthorizesAcceptAndEnd
```
exit: 0

### A-62
A lease bypass notice names the cause and the command that fixes it, in every enforcement mode.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintBypassNoticeNamesCauseAndFix
PASS TestSprintBypassNoticeNamesCauseAndFix
```
exit: 0

### A-63
On a contracted sprint the owner supervisor accepts the winning contractor's submitted delivery, including after a management handoff.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintContractAuthority
PASS TestSprintContractAuthority
```
exit: 0

### A-64
When the reviewer holds the lease at end after the manager handed the sprint back, the scorecard credits the manager that handed it back.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSupervisorHandbackScoresManager
PASS TestSupervisorHandbackScoresManager
```
exit: 0

### A-65
When the reviewer holds the lease at end after taking the lease back without a handoff, the scorecard credits the last holder that is not the reviewer.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSupervisorTakebackScoresManager
PASS TestSupervisorTakebackScoresManager
```
exit: 0

### A-66
When the reviewer holds the lease at end and no other holder ever held it, the scorecard credits the reviewer.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSupervisorNoHandoffScoresReviewer
PASS TestSupervisorNoHandoffScoresReviewer
```
exit: 0

### A-67
When the reviewer holds the lease at end after taking it back from a retired previous holder, the scorecard credits that previous holder; a rename from the reviewer's own earlier name keeps the reviewer's credit.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSupervisorRetiredTakebackScoresManager
PASS TestSupervisorRetiredTakebackScoresManager
```
exit: 0

### A-68
The card records the agent behind a pool seat at the pool handoff. When the reviewer holds the lease at end after taking it back from a released seat, the scorecard credits the recorded agent; with no record the scorecard is not recorded and the end still succeeds.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSupervisorRecordedSeatAgentScoresAgent
PASS TestSupervisorRecordedSeatAgentScoresAgent
```
exit: 0

### A-69
Inside its scope a deputy performs each of the steward's four acts (activate, fence, judge, gate), and each is a real journal mutation recorded under the deputy's instance.
```console
$ session gotest github.com/qiangli/yoke/pkg/steward TestDeputyFourActsInScopeAreRealJournalMutations
PASS TestDeputyFourActsInScopeAreRealJournalMutations
```
exit: 0

### A-70
A deputy is refused outside its scope (another sprint, an epic, no target) and for a fifth act; it cannot grant or revoke a deputy, make an integration decision or release the seat; the steward is never scope-limited, and an instance with no grant is not the holder.
```console
$ session gotest github.com/qiangli/yoke/pkg/steward TestDeputyCrossScopeAndStewardOnlyFail
PASS TestDeputyCrossScopeAndStewardOnlyFail
```
exit: 0

### A-71
A deputy act under a stale or zero steward epoch is refused and never falls through to a lesser check.
```console
$ session gotest github.com/qiangli/yoke/pkg/steward TestDeputyStaleOrZeroEpochFencesNeverFallsThrough
PASS TestDeputyStaleOrZeroEpochFencesNeverFallsThrough
```
exit: 0

### A-72
A deputy's authority ends at its time box and when the steward revokes it.
```console
$ session gotest github.com/qiangli/yoke/pkg/steward TestDeputyExpiryAndRevokeFence
PASS TestDeputyExpiryAndRevokeFence
```
exit: 0

### A-73
Two grants to one instance each select their own scope; the deputy may not conduct inside either, and the steward may not install it as their conductor; outside its scope it may conduct.
```console
$ session gotest github.com/qiangli/yoke/pkg/steward TestDeputyTwoGrantsSameUUIDSelectScopeAndForbidConduct
PASS TestDeputyTwoGrantsSameUUIDSelectScopeAndForbidConduct
```
exit: 0

### A-74
A deputy that names itself by handle as the owner of an activation is refused: the handle resolves to its instance before the independence checks.
```console
$ session gotest github.com/qiangli/yoke/pkg/steward TestDeputyActivateWithOwnHandleAsOwnerIsRefused
PASS TestDeputyActivateWithOwnHandleAsOwnerIsRefused
```
exit: 0

### A-75
A deputy may not judge work it conducted or authored.
```console
$ session gotest github.com/qiangli/yoke/pkg/steward TestDeputySelfJudgeFails
PASS TestDeputySelfJudgeFails
```
exit: 0

### A-76
A grant to an unknown instance or handle, a bare name, or a retired instance is refused. A grant made to an instance is not inherited by a later instance that reuses its label, nor by a principal that only carries the label as a name.
```console
$ session gotest github.com/qiangli/yoke/pkg/steward TestDeputyUnknownRetiredAndReusedLabelGetNoGrant
PASS TestDeputyUnknownRetiredAndReusedLabelGetNoGrant
```
exit: 0

### A-77
A damaged journal is refused for a deputy act, the conduct check and the occupancy lookup.
```console
$ session gotest github.com/qiangli/yoke/pkg/steward TestDeputyCorruptJournalRejected
PASS TestDeputyCorruptJournalRejected
```
exit: 0

### A-78
An approval recorded before the submission counts at acceptance when it names the commit the submission names.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintVerdictBeforeSubmitSameCommitCounts
PASS TestSprintVerdictBeforeSubmitSameCommitCounts
```
exit: 0

### A-79
An approval recorded before the submission that names a different commit does not count, and the refusal names the review of the submitted commit.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintVerdictBeforeSubmitOtherCommitRefused
PASS TestSprintVerdictBeforeSubmitOtherCommitRefused
```
exit: 0

### A-80
An approval recorded after the submission with no commit counts as before.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintVerdictAfterSubmitWithoutCommitCounts
PASS TestSprintVerdictAfterSubmitWithoutCommitCounts
```
exit: 0

### A-81
A request-changes recorded after an approval of the same commit wins at acceptance.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintVerdictLaterRequestChangesWins
PASS TestSprintVerdictLaterRequestChangesWins
```
exit: 0

### A-82
A verdict from an earlier delivery round never counts, whatever commit it names.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintVerdictEarlierRoundNeverCounts
PASS TestSprintVerdictEarlierRoundNeverCounts
```
exit: 0

### A-83
Keep steering available for every login signature in agent prose and tool output. Hold a real credential prompt.
```console
$ session gotest github.com/qiangli/yoke/pkg/agentpty TestQuotedGateSignatures
PASS TestQuotedGateSignatures
```
exit: 0

### A-84
Within one minute of a final plan limit, mark the session with a safe reason, UTC start and reset, refuse steering and notify the briefing supervisor once. Show the state in chat sessions, claim list and the sprint card.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestStoppedTurnLimit
PASS TestStoppedTurnLimit
```
exit: 0

### A-85
Report a failed turn that may recover separately from a permanent stop. A still screen can signal failure only in a vendor error layout. Show the state in chat sessions, claim list and the sprint card. Accept a steer to start another turn. An absent or unknown record format only enables the screen fallback.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestStoppedTurnError
PASS TestStoppedTurnError
```
exit: 0

### A-86
Report a session that cannot continue, with sprint, story, safe vendor wording and a fresh-session handoff command. Fall back to the starter if no supervisor exists. Refuse steering and show the state in chat sessions, claim list and the sprint card.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestStoppedTurnTerminal
PASS TestStoppedTurnTerminal
```
exit: 0

### A-87
Ignore quotes, tool output and successful retries. Never answer, restart or change billing.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestStoppedTurnSilent
PASS TestStoppedTurnSilent
```
exit: 0

### A-88
Clear the mark when the reset passes or the next turn succeeds. Show a live session again in chat sessions, claim list and the sprint card. Accept a steer. Report a later failure once.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestStoppedTurnRecovery
PASS TestStoppedTurnRecovery
```
exit: 0

### A-89
Enable or lease a member by canonical name, by nick in any case, or by id. The session records the member id. An ambiguous name is refused and lists the matches.
```console
$ session gotest github.com/qiangli/yoke/pkg/agentpool TestLeaseMemberByName
PASS TestLeaseMemberByName
```
exit: 0

### A-90
Refuse a lease by name on a member that is already leased. A band lease may still start another session of that binding within the vendor's limit. Name the session and the release that frees it. After release the next session is a new one with the same member id.
```console
$ session gotest github.com/qiangli/yoke/pkg/agentpool TestLeaseMemberOnce
PASS TestLeaseMemberOnce
```
exit: 0

### A-91
Refuse a member the person has not enabled, with the bind command. Start nothing.
```console
$ session gotest github.com/qiangli/yoke/pkg/agentpool TestLeaseMemberNotEnabled
PASS TestLeaseMemberNotEnabled
```
exit: 0

### A-92
Refuse an unattended lease without settled approvals, for a member as for a band. Leasing never writes the setting.
```console
$ session gotest github.com/qiangli/yoke/pkg/agentpool TestLeaseUnattendedRefused
PASS TestLeaseUnattendedRefused
```
exit: 0

### A-93
`fleet pool lease` takes exactly one of --member and --band, and a role of manager or worker. The token goes to a private file and to --json only; the plain answer names the file. `fleet pool release --lease-file` ends the lease. A token given as an argument is refused; an ended lease exits non-zero and stops nothing.
```console
$ session gotest github.com/qiangli/yoke/pkg/agentpool TestLeaseCommand
PASS TestLeaseCommand
```
exit: 0

### A-94
`fleet pool status`, plain and --json, shows that a member is leased and in which role, never the lease token.
```console
$ session gotest github.com/qiangli/yoke/pkg/agentpool TestStatusHidesLeaseTokens
PASS TestStatusHidesLeaseTokens
```
exit: 0

### A-95
Keep working: concurrent band leases are exclusive and a released seat is replaced.
```console
$ session gotest github.com/qiangli/yoke/pkg/agentpool TestPoolExclusiveLease
PASS TestPoolExclusiveLease
```
exit: 0

### A-96
Keep working: `sprint handoff --to band:L4` leases a manager and releases it at hand-back.
```console
$ session gotest github.com/qiangli/yoke/pkg/resources TestSprintBandHandoffPTY
PASS TestSprintBandHandoffPTY
```
exit: 0

### A-97
Mail to a member leased by name reaches its live session and stays in the member's inbox after release.
```console
$ session gotest github.com/qiangli/yoke/pkg/resources TestMemberMailReachesLeasedSession
PASS TestMemberMailReachesLeasedSession
```
exit: 0

### A-98
The person steers any session. An agent steers a member below its role or a session it leased. Refuse an agent steering its superior, a peer, another chain, or itself through another name; write nothing to the terminal and name `bashy mb send`.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestSteerFollowsChain
PASS TestSteerFollowsChain
```
exit: 0

### A-99
Keep working: the steward supervisor, coach, foreman, meet turns and inbox delivery still reach the sessions they manage.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestSteerSystemSenders
PASS TestSteerSystemSenders
```
exit: 0

### A-100
The console steers as the signed-in person only. A foreign Origin, a rebinding Host and a phone without the scope are refused.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDashboardSteerIsThePerson
PASS TestDashboardSteerIsThePerson
```
exit: 0

### A-101
An agent leases only a role below its own. A worker leases nobody: refuse it, start nothing and tell it to ask its manager. A manager whose seat has lapsed is refused too, and the error names the seat and the command that takes it again. A manager cannot lease another manager outside the sprint handoff.
```console
$ session gotest github.com/qiangli/yoke/pkg/agentpool TestLeaseRoleBelowCaller
PASS TestLeaseRoleBelowCaller
```
exit: 0

### A-102
Refuse a steer from a caller whose identity cannot be proven, with each environment marker missing, changed or copied. Never take it for the person.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestSteerUnprovenCallerRefused
PASS TestSteerUnprovenCallerRefused
```
exit: 0

### A-103
A caller that sets the name, flag or variable of a system sender gets no more than its own role allows.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestSteerSystemSenderNotClaimable
PASS TestSteerSystemSenderNotClaimable
```
exit: 0

### A-104
A lease ends when its holder exits or its time limit passes. An old token neither steers nor releases anything.
```console
$ session gotest github.com/qiangli/yoke/pkg/agentpool TestLeaseEndsWithHolder
PASS TestLeaseEndsWithHolder
```
exit: 0

### A-105
Record every accepted and refused steer with sender, target, role or lease and time, and without the text.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestSteerRecorded
PASS TestSteerRecorded
```
exit: 0

### A-106
The lease token appears in no argument list, log, error, record or room post.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestSteerLeaseTokenHidden
PASS TestSteerLeaseTokenHidden
```
exit: 0

### A-107
A steer that fails half way exits non-zero and says which part reached the terminal.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestSteerPartialDelivery
PASS TestSteerPartialDelivery
```
exit: 0

### A-108
`sprint handoff --to member:NAME` leases that member as manager. A missing reviewer, an unknown or not enabled member, and --vendor are refused before any session starts.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintPoolHandoffToMember
PASS TestSprintPoolHandoffToMember
```
exit: 0

### A-109
Every function that writes to a terminal without the check is on one list with its reason. A new one, or a program that dials a control socket itself, fails this test.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestTerminalWriters
PASS TestTerminalWriters
```
exit: 0

### A-110
A program in which the check is not installed steers nothing.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestControlSocketFailsClosed
PASS TestControlSocketFailsClosed
```
exit: 0

### A-111
A refused `weave say` is not saved for the run to read when it resumes.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSayRefusedSavesNothing
PASS TestSayRefusedSavesNothing
```
exit: 0

### A-112
`team show`, plain and --json, lists each enabled or seated member with its agent, state, session, seats and sprint, and never a lease token. A pool that cannot be read is said, not shown as an empty team.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestShowMembers
PASS TestShowMembers
```
exit: 0

### A-113
A session's steer queue takes no mail, by any posting command. The relay types what a checked steer queued and nothing else.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestRelayTypesOnlySteers
PASS TestRelayTypesOnlySteers
```
exit: 0

### A-114
A line of mail starts with its sender or a label and holds no control character, so it is never a command of the terminal.
```console
$ session gotest github.com/qiangli/yoke/pkg/bus TestMailIsNoCommand
PASS TestMailIsNoCommand
```
exit: 0

### A-115
`sprint handoff --to SESSION` by a caller who may not steer that session sends mail, types nothing, and the card names who asked.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestHandoffDoesNotSteer
PASS TestHandoffDoesNotSteer
```
exit: 0

### A-116
Only the sprint's manager, its supervisor, a host seat or the person leases the next manager with a handoff. Refuse everyone else before a session starts.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestHandoffLeaseRights
PASS TestHandoffLeaseRights
```
exit: 0

### A-117
No sprint command prints a pool lease, plain or --json, and the file that keeps it is private.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestPoolLeaseNotPrinted
PASS TestPoolLeaseNotPrinted
```
exit: 0

### A-118
Keep working: the steward's supervisor duty and the remote owner of a run reach their sessions from a service that has no caller to prove.
```console
$ session gotest ./internal/agentos TestServiceSteersWithoutCaller
PASS TestServiceSteersWithoutCaller
```
exit: 0

### A-119
A session is known by its own names, never by its launcher's. A reused process number or a later session of the same name inherits nothing.
```console
$ session gotest github.com/qiangli/yoke/pkg/bus TestCardNamesAreTheSessionsOwn
PASS TestCardNamesAreTheSessionsOwn
```
exit: 0

### A-120
A line for a run that is stopped is checked before it is saved.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSayToStoppedRunIsChecked
PASS TestSayToStoppedRunIsChecked
```
exit: 0

### A-121
A request from this computer with no cookie, secret or sign-in is refused on every route that reads, Steward routes and rooms alike, and the refusal says how to open the window.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestStewardDoorRefusesBareReads
PASS TestStewardDoorRefusesBareReads
```
exit: 0

### A-122
The same request is refused on every route that writes, Steward start and stop included, and nothing is started or stopped.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestStewardDoorRefusesBareWrites
PASS TestStewardDoorRefusesBareWrites
```
exit: 0

### A-123
The same request is refused on a stream and on a socket upgrade, before any byte of the stream or the upgrade is written.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestStewardDoorRefusesStreamsAndSockets
PASS TestStewardDoorRefusesStreamsAndSockets
```
exit: 0

### A-124
A wrong secret in the header is refused, and so is a secret of another length; the check does not say which.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestStewardDoorRefusesWrongSecret
PASS TestStewardDoorRefusesWrongSecret
```
exit: 0

### A-125
A link opens the window once. The same link again is refused and sets no cookie.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestStewardDoorLinkIsOneTime
PASS TestStewardDoorLinkIsOneTime
```
exit: 0

### A-126
A link is refused once its time has passed, and a made-up link is refused.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestStewardDoorLinkExpires
PASS TestStewardDoorLinkExpires
```
exit: 0

### A-127
After a restart the cookie and the link of the start before are refused, and the file holds the new secret.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestStewardDoorRestartEndsCookiesAndLinks
PASS TestStewardDoorRestartEndsCookiesAndLinks
```
exit: 0

### A-128
The opener presents the secret and gets one link. Opening it sets an HttpOnly, SameSite=Strict cookie and lands on `/?app=steward`; with that cookie the Steward routes and the rooms answer.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestStewardDoorGoodPath
PASS TestStewardDoorGoodPath
```
exit: 0

### A-129
The secret is in no address, argument list, log, error or page. Its file is readable by the owner alone; a server that ends by its command removes it, and the next start replaces it.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestStewardDoorSecretStaysHidden
PASS TestStewardDoorSecretStaysHidden
```
exit: 0

### A-130
Keep working: the sign-in page and what it loads answer with no credential, and the owner's sign-in opens the window without a link.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestStewardWindowSignInOpensTheDoor
PASS TestStewardWindowSignInOpensTheDoor
```
exit: 0

### A-131
Keep working: a command-line caller that presents the secret in the header is answered on the routes that read and on the routes that write.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestStewardDoorCommandLineCaller
PASS TestStewardDoorCommandLineCaller
```
exit: 0

### A-132
Keep working: the health probe answers with no credential and says nothing but that the server is up.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestStewardDoorHealthProbeOpen
PASS TestStewardDoorHealthProbeOpen
```
exit: 0

### A-133
Keep working: the room the console serves behind its own sign-in has no such door and answers a plain loopback caller as before.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestStewardDoorNotBehindConsole
PASS TestStewardDoorNotBehindConsole
```
exit: 0

### A-134
Keep working: a relayed request signed as outpost signs it is answered. The same headers with no signature, or a bad one, are refused, the private chats included.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestStewardDoorRelayNeedsOutpostSignature
PASS TestStewardDoorRelayNeedsOutpostSignature
```
exit: 0

### A-135
Keep working: `bashy steward window open` reads the secret file, presents it, and prints one link that opens the window.
```console
$ session gotest ./internal/agentos TestStewardWindowOpenPrintsLink
PASS TestStewardWindowOpenPrintsLink
```
exit: 0

### A-136
An agent session that runs `bashy steward window open` is refused before it reads the secret file, and no link is printed.
```console
$ session gotest ./internal/agentos TestStewardWindowOpenRefusesAgentSession
PASS TestStewardWindowOpenRefusesAgentSession
```
exit: 0

### A-137
A member keeps its name while its session or a temporary clone runs.
```console
$ session gotest github.com/qiangli/yoke/pkg/fleet TestNicknameStableWhileSessionsRun
PASS TestNicknameStableWhileSessionsRun
```
exit: 0

### A-138
An agent started by another agent carries its own identity: no mark of the launcher's session reaches it, and the person's own tool settings do.
```console
$ session gotest github.com/qiangli/yoke/pkg/agentlaunch TestPrincipalEnvDropsLaunchersMarks
PASS TestPrincipalEnvDropsLaunchersMarks
```
exit: 0

### A-139
`fleet pool unbind MEMBER` takes name, nick or id like `bind`; it is refused while that member is working and names the release that ends it.
```console
$ session gotest github.com/qiangli/yoke/pkg/agentpool TestPoolUnbind
PASS TestPoolUnbind
```
exit: 0

### A-140
`fleet pool lease --task TEXT` keeps one short line with the session; `team show` and its `--json` give it as `task` and since when as `since`.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestShowMembersTaskAndSince
PASS TestShowMembersTaskAndSince
```
exit: 0

### A-141
The Team page API (`/api/team`, add, stop, remove) admits only the host's signed-in owner with exact Origin and Host; relayed requests are refused; a paired phone neither reads nor writes, also one that may use the chat.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamPageAuthAndScope
PASS TestTeamPageAuthAndScope
```
exit: 0

### A-142
`/api/team` add accepts only known enabled-eligible members; no session token or lease token appears in any `/api/team` answer.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamPageKnownMemberAndNoTokens
PASS TestTeamPageKnownMemberAndNoTokens
```
exit: 0

### A-143
Stop on the Team page ends the session of any working member (including one leased by an agent) through the pool's own `Release` so the record is right.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamPageStopReleasesSession
PASS TestTeamPageStopReleasesSession
```
exit: 0

### A-144
Browser. Any text from an agent drawn on `/team/` (task, name) is rendered as text, never as HTML.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamPageInertText
PASS TestTeamPageInertText
```
exit: 0

### A-145
Console sign-in `loginReturn` accepts `/team/` on its fixed list, just like `/today/` and `/sprint/#needs`.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestLoginReturnAllowsTeam
PASS TestLoginReturnAllowsTeam
```
exit: 0

### A-146
Browser. On `/team/`, a person sees a working member, stops it, adds one, and removes one, with plain confirmation questions in between and no technical jargon.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamPageEndToEnd
PASS TestTeamPageEndToEnd
```
exit: 0

### A-147
The Team page opens the pool as the command does: Add and Remove change its settings, and only members it can run are offered, no temporary copy.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamPageOpensTheRealPool
PASS TestTeamPageOpensTheRealPool
```
exit: 0

### A-148
A stop that fails says that it failed, never that the member is not working.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamPageStopFailureIsNotHidden
PASS TestTeamPageStopFailureIsNotHidden
```
exit: 0

### A-149
`team show` and its `--json` carry an active stopped state (`turn`: `state`, `reason`, `since`, `reset`, `inferred`, `window_end`) from the session card `room.PeekMembers()`, including for a pool-leased member, reusing `*room.TurnStop` with no second detector.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestShowMembersCarriesLimitStop
PASS TestShowMembersCarriesLimitStop
```
exit: 0

### A-150
`/api/team` carries the active stop state, safe reason and reset time for a pool-leased member whose plan limit is used up; Stop still releases that member.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamPageAPILimitStop
PASS TestTeamPageAPILimitStop
```
exit: 0

### A-151
When a pool-leased member hits a turn stop with no sprint lease naming it, `ResolveTurnBrief` resolves its supervisor to the pool session holder (`agentpool.Session.Holder`) so the existing once-per-stop notice in `turnWatch.notify` reaches the one who started it.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestTurnBriefFallsBackToPoolHolder
PASS TestTurnBriefFallsBackToPoolHolder
```
exit: 0

### A-152
Browser. On `/team/`, a member whose plan limit is used up shows plain words with the local reset time (or without a time when unknown), and one button still ends work that the team started. Its question says that the member can start something new when the limit is reset.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamPageShowsLimitStop
PASS TestTeamPageShowsLimitStop
```
exit: 0

### A-153
Keep working: Meet answers through the relay when the owner published it as an app, and when it is outpost's own service. An app that is switched off, or that takes no identity from the relay, opens nothing.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestStewardDoorAcceptsAPublishedMeetApp
PASS TestStewardDoorAcceptsAPublishedMeetApp
```
exit: 0

### A-154
The proven reviewer at handoff can steer only the designated manager of that open sprint. A different session, replacement or closed sprint gains no authority.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestTodayReviewer
PASS TestTodayReviewer
```
exit: 0

### A-155
The team view shows an unambiguous live session for a lapsed holder without changing takeover rights.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestTodayLiveSeat
PASS TestTodayLiveSeat
```
exit: 0

### A-156
An attended owner launch may use the member pool without unattended approval. It grants no other unattended caller that right.
```console
$ session gotest github.com/qiangli/yoke/pkg/agentpool TestTodayLease
PASS TestTodayLease
```
exit: 0

### A-157
Only the proven successor of a live reviewer handoff gains that reviewer’s authority after confirmation.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestTodayTransfer
PASS TestTodayTransfer
```
exit: 0

### A-158
With adapter sources present and an empty cache, the installed command exposes reviewer-session and transfer and the chat and sprint helpers use the same seat rules as the main binary.
```console
$ session gotest ./tests/todayfront TestTodayAdapterCommands
PASS TestTodayAdapterCommands
```
exit: 0

### A-159
After an agent's conversation is shortened, cleared or resumed, the session-start hook gives a sprint manager or supervisor its seat, goal, deadline and active directives word for word from the board. A removed directive does not return, a rule that does not fit is named, and an unreadable board gives a warning. A normal start, an agent with no seat and another conversation of the same name add no seat rules (`SessionStart` carries the person's preferences at session start).
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSeatReminder && session gotest ./internal/agentos TestSessionStartRestoresSeatRules
PASS TestSeatReminder
PASS TestSessionStartRestoresSeatRules
```
exit: 0

### A-160
The Team page shows who reports to whom: the owner by name, the personal assistant, the steward, the manager of each sprint in work and the workers under it. Each row names its holder and says whether that holder runs. A role with no holder says so. The rows come from the same record as `bashy team show`, carry no session or model identifier, and a phone gets them without sprint titles.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestReporting && session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamChainRows
PASS TestReporting
PASS TestTeamChainRows
```
exit: 0

### A-161
The owner, signed in on this computer, changes the assistant from the Team page. The result is the record that `bashy team assign assistant --to NAME` writes, and it names who made the change. An assistant that is answering finishes first.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamChangeAssistant && session gotest github.com/qiangli/yoke/pkg/meet TestTodayAssistantFinishesFirst
PASS TestTeamChangeAssistant
PASS TestTodayAssistantFinishesFirst
```
exit: 0

### A-162
The owner changes a sprint's manager from the Team page through `sprint handoff`: the same checks, the same card entries, and the card names the person who asked. The new manager starts in the sprint's own folder. The console's owner is the only caller that needs no terminal; an agent gains nothing. A refusal, an unread message for the current manager included, starts no session and leaves that manager in place. If the sprint gets another manager while the chosen one starts, the other one keeps it and the chosen one is stopped.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestHandoffFromConsole && session gotest github.com/qiangli/yoke/pkg/weave TestConsoleHandoffError && session gotest github.com/qiangli/yoke/pkg/weave TestHandoffLeaseRights && session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamChangeManager
PASS TestHandoffFromConsole
PASS TestConsoleHandoffError
PASS TestHandoffLeaseRights
PASS TestTeamChangeManager
```
exit: 0

### A-163
The owner changes the steward from the Team page through the Steward window's own controls. A running steward hands over with its note. With none running, the owner types the number the page shows, and a wrong number changes nothing. A member who cannot be steward shows its own reason: not strong enough, its tool not installed, or its plan used up.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestChangeSteward && session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamChangeSteward
PASS TestChangeSteward
PASS TestTeamChangeSteward
```
exit: 0

### A-164
Only the owner's own sign-in on this computer may ask for the choices or make a change. A phone, also one that may change the team, a relayed request, another website and a signed-out browser are refused, and nothing changes. Every accepted change is recorded with who made it.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamChangeRefusals
PASS TestTeamChangeRefusals
```
exit: 0

### A-165
Browser. A Change button stands beside the assistant, the steward and each sprint's manager. It lists every member; one who cannot be chosen stays in the list with the reason in plain words and no button. A choice asks before it changes anything. A choice that is open stays open when the list refreshes. A phone sees the rows and no button.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamChainInBrowser && session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamChoiceSurvivesRefresh
PASS TestTeamChainInBrowser
PASS TestTeamChoiceSurvivesRefresh
```
exit: 0

### A-166
Browser. A member has one state on `/team/`: working, idle, stopped, limit reached or free. A live role holder can be idle. Working requires evidence of activity. The chain and the list show the same word for it, with a mark that does not depend on colour. A holder of a role who is not a member and is not seen running has no mark, as nobody here knows. Working members stand first in the list and the count at the top agrees with it. Only work that the team started has a button to end it. No name, role or state is cut off on a phone.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamPageStates
PASS TestTeamPageStates
```
exit: 0

### A-167
Remote merge and acceptance point to one sprint comment with the owner’s words and the reviewed run or story. Only the manager acts after checking the work. A vacant or stale seat needs a manager first.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestGatewaySprintManagerRequest
PASS TestGatewaySprintManagerRequest
```
exit: 0

### A-168
The sprint card names each assigned story and its assignee.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintBoardJSONListsSprintTodos
PASS TestSprintBoardJSONListsSprintTodos
```
exit: 0

### A-169
Remote take and start keep the manager credential on the computer.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestGatewaySprintLeaseStaysLocal
PASS TestGatewaySprintLeaseStaysLocal
```
exit: 0

### A-170
Preview is read-only and proposes supervisor, manager, builder and assistant from the active fleet, with level provenance and fallback warnings. Steward is advice only: a person uses the printed `bashy steward start --agent AGENT` and attended authorization prompts. The plan identifies the proposal. MCP may preview.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestSetupPreviewFullFleet && session gotest github.com/qiangli/yoke/pkg/team TestSetupPreviewSingleAgentFleetReuses && session gotest github.com/qiangli/yoke/pkg/team TestSetupPreviewUnknownLevelAgent && session gotest github.com/qiangli/yoke/pkg/team TestSetupPreviewL3OnlyFleetFallsBackWithDistinctSeats && session gotest github.com/qiangli/yoke/pkg/team TestSetupPreviewNoActiveMemberLeavesSeatsVacant && session gotest github.com/qiangli/yoke/pkg/team TestSetupPreviewEmptyFleet && session gotest github.com/qiangli/yoke/pkg/team TestSetupPreviewCLIJSON && session gotest github.com/qiangli/yoke/pkg/team TestSetupStandingEvidenceAndRanking
PASS TestSetupPreviewFullFleet
PASS TestSetupPreviewSingleAgentFleetReuses
PASS TestSetupPreviewUnknownLevelAgent
PASS TestSetupPreviewL3OnlyFleetFallsBackWithDistinctSeats
PASS TestSetupPreviewNoActiveMemberLeavesSeatsVacant
PASS TestSetupPreviewEmptyFleet
PASS TestSetupPreviewCLIJSON
PASS TestSetupStandingEvidenceAndRanking
```
exit: 0

### A-171
A verified person in a plain terminal may apply the exact current plan; a plan id alone is not authorization. Agents, MCP and gateway requests cannot apply, undo or run benchmarks. State and proposal are revalidated; stale plans and unauthorized callers are refused before writes. Reapplying an unchanged proposal, including a fresh plan or an empty fleet, leaves the saved roster and undo history unchanged. Preview warns in text and JSON when an existing holder, scope or parent will change, including the assistant. An apply and its undo touch only seats that need changes and preserve unrelated role properties.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestSetupApplyCreatesChainAndAssistant && session gotest github.com/qiangli/yoke/pkg/team TestSetupApplyIsIdempotent && session gotest github.com/qiangli/yoke/pkg/team TestSetupFreshUnchangedAndEmptyDoNotWrite && session gotest github.com/qiangli/yoke/pkg/team TestSetupReplacementWarningsAndSubset && session gotest github.com/qiangli/yoke/pkg/team TestSetupApplyStalePlanIDRefused && session gotest github.com/qiangli/yoke/pkg/team TestSetupApplyUnauthorizedActorRefusedWithoutWrites && session gotest github.com/qiangli/yoke/pkg/team TestSetupPersonCommandRefusesAndPreviewRemainsAvailable && session gotest github.com/qiangli/yoke/pkg/team TestSetupPlanRejectsChangedPriorRole && session gotest github.com/qiangli/yoke/pkg/team TestSetupPlanBindsModel && session gotest github.com/qiangli/yoke/pkg/team TestSetupRejectsIncompatibleFlags
PASS TestSetupApplyCreatesChainAndAssistant
PASS TestSetupApplyIsIdempotent
PASS TestSetupFreshUnchangedAndEmptyDoNotWrite
PASS TestSetupReplacementWarningsAndSubset
PASS TestSetupApplyStalePlanIDRefused
PASS TestSetupApplyUnauthorizedActorRefusedWithoutWrites
PASS TestSetupPersonCommandRefusesAndPreviewRemainsAvailable
PASS TestSetupPlanRejectsChangedPriorRole
PASS TestSetupPlanBindsModel
PASS TestSetupRejectsIncompatibleFlags
```
exit: 0

### A-172
Apply validates and saves the touched roles, assistant and undo record atomically. Mutation or save failure leaves the roster unchanged. Undo atomically restores prior roles and the former assistant, including unset; unchanged preexisting outside dependents are preserved, while changed roles or new or changed dependents cause the entire undo to be refused without mutation. Older undo records remain conservative. An undo cannot be used twice.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestSetupApplySaveFailureLeavesRosterUnchanged && session gotest github.com/qiangli/yoke/pkg/team TestSetupApplyMutationFailureLeavesRosterUnchanged && session gotest github.com/qiangli/yoke/pkg/team TestSetupUndoSaveFailureLeavesRosterAndRecordUnchanged && session gotest github.com/qiangli/yoke/pkg/team TestSetupUndoRestoresFreshlyCreatedRolesAndAssistant && session gotest github.com/qiangli/yoke/pkg/team TestSetupUndoRestoresPriorAssistant && session gotest github.com/qiangli/yoke/pkg/team TestSetupUndoRejectsReuse && session gotest github.com/qiangli/yoke/pkg/team TestSetupUndoSkipsManuallyChangedRole && session gotest github.com/qiangli/yoke/pkg/team TestSetupUndoRefusesWhenDependentRoleAdded && session gotest github.com/qiangli/yoke/pkg/team TestSetupUndoRejectsAgentBeforeWrite && session gotest github.com/qiangli/yoke/pkg/team TestSetupUndoPreexistingOutsideDependents
PASS TestSetupApplySaveFailureLeavesRosterUnchanged
PASS TestSetupApplyMutationFailureLeavesRosterUnchanged
PASS TestSetupUndoSaveFailureLeavesRosterAndRecordUnchanged
PASS TestSetupUndoRestoresFreshlyCreatedRolesAndAssistant
PASS TestSetupUndoRestoresPriorAssistant
PASS TestSetupUndoRejectsReuse
PASS TestSetupUndoSkipsManuallyChangedRole
PASS TestSetupUndoRefusesWhenDependentRoleAdded
PASS TestSetupUndoRejectsAgentBeforeWrite
PASS TestSetupUndoPreexistingOutsideDependents
```
exit: 0

### A-173
Benchmark preview reports costs and provenance from comparable local history, or not known when incomplete, and warns about uncalibrated packs. Floor is a calibrated baseline but certify does not support it; steer is the only supported calibrated pack. A verified person must separately confirm the current plan to run it. No supported calibrated pack means refusal.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestSetupBenchmarkPreviewWarnsUncalibratedPacksAndCostNotKnown && session gotest github.com/qiangli/yoke/pkg/team TestSetupBenchmarkUnknownAgentRefused && session gotest github.com/qiangli/yoke/pkg/team TestSetupBenchmarkApplyRefusesWithoutCalibratedPacks && session gotest github.com/qiangli/yoke/pkg/team TestSetupBenchmarkApplyRunsOnlyCalibratedPacksViaFakeRunner && session gotest github.com/qiangli/yoke/pkg/team TestSetupBenchmarkApplyStalePlanIDRefused && session gotest github.com/qiangli/yoke/pkg/team TestSetupBenchmarkDeniesUnverifiedWithoutRunner && session gotest github.com/qiangli/yoke/pkg/team TestSetupBenchmarkBindsCostPacksAndQueriesOnce && session gotest github.com/qiangli/yoke/pkg/team TestBenchmarkHistoryComparableAndIncomplete && session gotest github.com/qiangli/yoke/pkg/team TestBenchmarkCommandTreeAndJSONWithFakeExecutable
PASS TestSetupBenchmarkPreviewWarnsUncalibratedPacksAndCostNotKnown
PASS TestSetupBenchmarkUnknownAgentRefused
PASS TestSetupBenchmarkApplyRefusesWithoutCalibratedPacks
PASS TestSetupBenchmarkApplyRunsOnlyCalibratedPacksViaFakeRunner
PASS TestSetupBenchmarkApplyStalePlanIDRefused
PASS TestSetupBenchmarkDeniesUnverifiedWithoutRunner
PASS TestSetupBenchmarkBindsCostPacksAndQueriesOnce
PASS TestBenchmarkHistoryComparableAndIncomplete
PASS TestBenchmarkCommandTreeAndJSONWithFakeExecutable
```
exit: 0

### A-174
Offline LiveBench public and Epoch AI internal rows require attribution, date, licence, comparable release, metric, harness and effort, and valid normalized scores. Only trusted measured or shipped references bracket an unknown model. The conservative lower level is used; below all references warns and floors at L1, and absent references stay unknown. Local measurements and shipped levels are preserved. Evidence and brackets appear in text and JSON.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestSetupLeaderboardBracketsBetweenKnownReferences && session gotest github.com/qiangli/yoke/pkg/team TestSetupLeaderboardBelowAllReferencesIsL1 && session gotest github.com/qiangli/yoke/pkg/team TestSetupLeaderboardAboveAllReferencesWarnsIncomplete && session gotest github.com/qiangli/yoke/pkg/team TestSetupLeaderboardDisagreementAcrossBoardsTakesLower && session gotest github.com/qiangli/yoke/pkg/team TestSetupLeaderboardRejectsUnclearedHost && session gotest github.com/qiangli/yoke/pkg/team TestSetupLeaderboardRequiresAttribution && session gotest github.com/qiangli/yoke/pkg/team TestSetupLeaderboardNeverReplacesKnownModel && session gotest github.com/qiangli/yoke/pkg/team TestLeaderboardRefusalsAndComparability && session gotest github.com/qiangli/yoke/pkg/team TestLeaderboardEvidenceTextAndJSON && session gotest github.com/qiangli/yoke/pkg/team TestSetupSeatsUseOfflineEvidenceAndRevalidate
PASS TestSetupLeaderboardBracketsBetweenKnownReferences
PASS TestSetupLeaderboardBelowAllReferencesIsL1
PASS TestSetupLeaderboardAboveAllReferencesWarnsIncomplete
PASS TestSetupLeaderboardDisagreementAcrossBoardsTakesLower
PASS TestSetupLeaderboardRejectsUnclearedHost
PASS TestSetupLeaderboardRequiresAttribution
PASS TestSetupLeaderboardNeverReplacesKnownModel
PASS TestLeaderboardRefusalsAndComparability
PASS TestLeaderboardEvidenceTextAndJSON
PASS TestSetupSeatsUseOfflineEvidenceAndRevalidate
```
exit: 0

### A-175
The command `bashy steward start --agent NAME --ask` files one expiring question in Needs you. It identifies the member, seat, current epoch and action. Filing alone leaves the seat, service configuration and launcher unchanged.
```console
$ session gotest ./internal/agentos TestStewardAskFilesBoundQuestion
PASS TestStewardAskFilesBoundQuestion
```
exit: 0

### A-176
The yes in Needs you is as strong as the click on the Team page, not weaker and not stronger. A program running as the same user that drives a signed-in browser can do what the owner can. A paired phone uses its authorized session. There is no independent phone signature.

The question explains that the owner can answer on this computer’s page or a paired phone on the same network. The dhnt.io relay cannot grant the seat and must not offer Yes. Away access is tracked under f15863e2585b. A session from before the update without an audit ID must prompt the owner to sign in again and retry. A command-line answer records a decision only. The signed-in page handler checks the seat against the reviewed request, settles the answer and calls meet.ChangeSteward in that same process. Only the existing Team page launch path may continue the action. No file-based handoff is permitted. A restart before the call gives no seat. A failed grant or start shows the reason and requires a fresh question.

Only the signed-in owner’s explicit one-time yes in Needs you or a chat control reached through the owner’s own signed-in session counts. An agent-writable chat event cannot establish that origin. A paired phone needs permission to answer. Read the stored decision and authenticated origin at grant and spend. Refuse agents, assistant allows, rules, delegates, mail, free text, caller assertions, unpaired devices and phones without answer rights. Direct phone role editing remains outside A-164 and A-165 permissions.
```console
$ session gotest ./internal/agentos TestStewardAskOwnerDecision && session gotest github.com/qiangli/yoke/pkg/webconsole TestStewardPhoneIntegration
PASS TestStewardAskOwnerDecision
PASS TestStewardPhoneIntegration
```
exit: 0

### A-177
A refusal, timeout, missing decision, other choice, stale epoch, changed binding or mismatched action leaves the seat and configuration unchanged and launches nothing. Explain a changed seat. An occupied seat needs a distinct takeover question naming the incumbent. A question about a vacant seat cannot replace it. While the incumbent still runs, or its hold is not over, no question is filed, because a yes could not be carried out: the refusal names the stop command or the time the hold ends.
```console
$ session gotest ./internal/agentos TestStewardAskNoChange && session gotest github.com/qiangli/yoke/pkg/webconsole TestStewardNeedConditionalAnswer
PASS TestStewardAskNoChange
PASS TestStewardNeedConditionalAnswer
```
exit: 0

### A-178
A matching yes takes the seat and starts the named member exactly once without a typed epoch. That holds for a vacant seat and for one whose holder stopped and whose hold ran out, if the question named that holder. The seat then carries the name of the member, not of the page that asked. Repeated delivery and concurrent redemption cannot start twice. The service reads the same member from rooms.json. The grant’s own journal entry identifies the request, actor, action and authenticated origin, including which sign-in or paired phone answered, without a join to any other record. Use a non-secret audit identifier. Help states that a process running as this OS user can forge local files or terminal input. A local record alone cannot prove human identity.
```console
$ session gotest ./internal/agentos TestStewardAskStartOnce && session gotest ./internal/agentos TestStewardAskReplacesAStoppedSteward
PASS TestStewardAskStartOnce
PASS TestStewardAskReplacesAStoppedSteward
```
exit: 0

### A-179
A paired phone viewing the vacant steward row sees “Change this on your computer.” or a way to request owner approval. Direct changes remain unavailable.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamPhoneEmptySteward
PASS TestTeamPhoneEmptySteward
```
exit: 0

### A-180
Every agent has a boss resolved by one function (`team.BossOf`) that never returns none: on a sprint its manager (or assigned boss); outside a sprint the running agent that gave the work, else the running steward (also for a session the owner opened), else the running personal assistant, else the owner. No agent is its own boss and there are no cycles: `BossOf` never returns a boss whose own chain leads back to the caller through running or idle rows (for starters or assigned bosses), falling back to the next safe seat above (steward, assistant, owner). Requests (`RouteRequest`) and Team page reporting (`Reporting`) follow this same rule.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestBossOf && session gotest github.com/qiangli/yoke/pkg/team TestReviewLiveStarterCycle && session gotest github.com/qiangli/yoke/pkg/team TestBossOfCycles && session gotest github.com/qiangli/yoke/pkg/team TestRouteRequestFollowsBoss && session gotest github.com/qiangli/yoke/pkg/team TestReportingFollowsBoss
PASS TestBossOf
PASS TestReviewLiveStarterCycle
PASS TestBossOfCycles
PASS TestRouteRequestFollowsBoss
PASS TestReportingFollowsBoss
```
exit: 0

### A-181
When the steward seat is held under a session name, `members()`, `Reporting()` and `/api/team` resolve the steward's member from the steward session record when its supervisor is live and its epoch equals the seat's epoch, showing that member as working with seats `[steward]`. A different epoch, a dead supervisor or no record leaves display unchanged, and seat authority and fencing stay on the session.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestStewardMemberFromSessionRecord && session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamPageRunningStewardSession
PASS TestStewardMemberFromSessionRecord
PASS TestTeamPageRunningStewardSession
```
exit: 0

### A-185
Every page that shows an agent says with the same mark who it is: its role now and its level. The role is an icon, a colour and a word: personal assistant, steward (also for a deputy), sprint manager or worker. An agent with several roles shows the highest; its card lists all. On `/team/` the row of a role shows that role. The owner and an empty role have no mark; a member without a role and one with a role added by hand show a level only. The level is the one `bashy agent list` gives, always with its text L1 to L5 and a mark nobody has to count: one, two or three bars for levels 1 to 3, then stars on a dark plate, one for level 4 and two for 5, so it is not taken for a favourite. It is called an estimate unless it was measured or derived from checked work; an agent that calls stronger help shows X and "with help". An unknown level, also of a role holder outside the team, reads "Level not known", never as low. A manager below L4 gets one note and keeps the role. Both are worked out on each read, never stored, and give no right. The mark carries display names only, and no sprint title or task, so a phone may read it. A session of no registered agent shows display names only, never its ID, a path or a credential. Its level is the member's only while it runs the member's own model.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestBadgeLevels && session gotest github.com/qiangli/yoke/pkg/team TestBadgeRoles && session gotest github.com/qiangli/yoke/pkg/fleet TestLabelsShowTheListedLevel && session gotest github.com/qiangli/yoke/pkg/meet TestTodaySeatRoles && session gotest github.com/qiangli/yoke/pkg/team TestHostRoles && session gotest github.com/qiangli/yoke/pkg/meet TestWindowLevelSource && session gotest github.com/qiangli/yoke/pkg/board TestStrangerLabel
PASS TestBadgeLevels
PASS TestBadgeRoles
PASS TestLabelsShowTheListedLevel
PASS TestTodaySeatRoles
PASS TestHostRoles
PASS TestWindowLevelSource
PASS TestStrangerLabel
```
exit: 0

### A-186
Browser. The mark stands on the Team page (roles, assignments, members, the list to choose from), beside the open chat and in its list, on a sprint's card and in the list of sessions. A click, the mouse or the keyboard opens its card: what to expect, what to take care of, what it runs on and how its work was accepted so far, "not known yet" without a record. Escape or a click elsewhere closes it. The card stays when the list is read again, moves with its mark and is never cut off, on a phone and in dark mode too. On the Team page the rows show the marks only, and in one line with the name and the state, and one legend at the top says what each means; the card still says it in words, with the source of the level. Inside another button the mark is no second button; the same text is its tooltip. The card never opens because the page moved under a resting pointer, so it does not cover a button the person is about to press. When the list is read again an open card says what is known now, in the same row. In the head of a narrow chat the role is its icon and an estimate is a ~, and an unknown level keeps its words. Where the shared parts are not loaded, as through dhnt.io, the same role, level and source stand in plain words.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestAgentBadgeOnTeamPage && session gotest github.com/qiangli/yoke/pkg/webconsole TestAgentBadgeInChat && session gotest github.com/qiangli/yoke/pkg/webconsole TestAgentBadgeOnSprintPage && session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTeamBrowser
PASS TestAgentBadgeOnTeamPage
PASS TestAgentBadgeInChat
PASS TestAgentBadgeOnSprintPage
PASS TestPhoneTeamBrowser
```
exit: 0

### A-187
Browser. The chat link of a member on `/team/` opens a session that takes messages, with the message box ready. A one-shot, such as the turn that answers the person right now, or a stopped session is opened only when the member has no other. The link a phone gets finds the member's own window too, also while the window holds a role, and the message goes to that window. Members with alike names each open their own chat. Background work takes no messages and has no terminal: its chat says so, and names the one it reports to, or the assistant, only if that one takes messages.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestTeamVisibleGroupWork && session gotest github.com/qiangli/yoke/pkg/meet TestTodayWindowMemberKey && session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamChatLinkOpensTheMember
PASS TestTeamVisibleGroupWork
PASS TestTodayWindowMemberKey
PASS TestTeamChatLinkOpensTheMember
```
exit: 0

### A-188
Browser. On `/team/` the person sorts Assignments and Members by state, vendor, band, time worked, or sprint and story. Vendor, band and sprint show a heading with the number of members; who has none stands last. Time worked is the time since the work in hand began, longest first, and each row says it. A phone gets no story, so it sorts by sprint only. An open question stays when the order changes. The choice stays after a refresh and a reload. Organization keeps its tree. The record gives the band and still no model name.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamSort && session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamPageKnownMemberAndNoTokens
PASS TestTeamSort
PASS TestTeamPageKnownMemberAndNoTokens
```
exit: 0

### A-189
Browser. Members and Organization show one row per agent, with its sessions and sprints inside that row. Assignments may show one line per sprint. Sorting, counts, chat destination, questions, the reporting tree and phone visibility limits remain intact.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamOneRowPerAgent
PASS TestTeamOneRowPerAgent
```
exit: 0

### A-190
An attended Steward window start grants and claims the seat for the named member, with the person as actor and the existing confirmation and separate takeover rules. A kept seat may be reused only for that same holder; the page asks for the current number to take over a different holder. A wrong number and unattended takeover are refused. The named holder can write its journal and run the director pass only at its current epoch; another agent and an old epoch remain fenced. A mismatch names the member to start, never the session holder as an agent.
```console
$ session gotest ./internal/agentos TestStewardWindowHolder && session gotest ./internal/agentos TestStewardWindowKeptTakeover
PASS TestStewardWindowHolder
PASS TestStewardWindowKeptTakeover
```
exit: 0

### A-191
On Assignments and Members the owner can use Change roles to open Organization, choose a vacant seat and confirm the choice with 30 members on the page. Role permissions stay unchanged.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamChangeRoles
PASS TestTeamChangeRoles
```
exit: 0

### A-192
`bashy team stop` ends every agent of this computer and never the computer. It asks all agents to wrap up, then ends them in this order: workers, managers, steward, assistant. The session that gave the order stays and is named in the result, and so are services and programs bashy did not start. An agent that says it is ready is ended at once; its note and its conversation are kept in the resume list. An agent that was just starting when the order came is found and ended too
```console
$ session gotest github.com/qiangli/yoke/pkg/teamrun TestStopOrder && session gotest github.com/qiangli/yoke/pkg/teamrun TestStopReadyKeepsNoteAndConversation && session gotest github.com/qiangli/yoke/pkg/teamrun TestStopKillsTheLowestRankFirst && session gotest github.com/qiangli/yoke/pkg/teamrun TestStopFindsWhoWasJustStarting
PASS TestStopOrder
PASS TestStopReadyKeepsNoteAndConversation
PASS TestStopKillsTheLowestRankFirst
PASS TestStopFindsWhoWasJustStarting
```
exit: 0

### A-193
A stop has a time limit. An agent that does not answer by then is killed; one that answers can get more time, never past the maximum, and is then killed too. The kill needs no further yes. It reaches only the process whose start time was recorded, never a service that holds the session, and bashy writes the plain record for the agent first. `now` ends an idle agent at once and gives a busy one three minutes without extension
```console
$ session gotest github.com/qiangli/yoke/pkg/teamrun TestStopKillsTheSilent && session gotest github.com/qiangli/yoke/pkg/teamrun TestStopExtensionHasALimit && session gotest github.com/qiangli/yoke/pkg/teamrun TestStopNow && session gotest github.com/qiangli/yoke/pkg/teamctl TestKillOnlyTheRecordedProcess && session gotest github.com/qiangli/yoke/pkg/teamrun TestStopLooksAgainBeforeEachEnd && session gotest github.com/qiangli/yoke/pkg/teamctl TestSessionHostIsNeverTheAgent && session gotest github.com/qiangli/yoke/pkg/teamctl TestNameOfAnotherSession
PASS TestStopKillsTheSilent
PASS TestStopExtensionHasALimit
PASS TestStopNow
PASS TestKillOnlyTheRecordedProcess
PASS TestStopLooksAgainBeforeEachEnd
PASS TestSessionHostIsNeverTheAgent
PASS TestNameOfAnotherSession
```
exit: 0

### A-194
From the order until `bashy team start` no agent starts on this computer, by any launcher; the refusal names the command that opens it again. A person at their own terminal can still open a session. `-c` cancels a stop that is counting down, and the agents still there go on
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestNoAgentStartsWhileStopped && session gotest github.com/qiangli/yoke/pkg/teamrun TestStopCancel && session gotest github.com/qiangli/yoke/pkg/weave TestNoWorkerStartsWhileStopped
PASS TestNoAgentStartsWhileStopped
PASS TestStopCancel
PASS TestNoWorkerStartsWhileStopped
```
exit: 0

### A-195
Only the owner at their own terminal, or the steward, the assistant or an agent the owner works with directly may order a stop, a cancel, a restart, a start, a pause or a resume. For these agents the owner's own yes in Needs you is always required, once for each order; the owner's quoted words, an agent's answer or an old yes do not count. Only the owner's setting `order_approval` turns the question off. One yes opens one order; another order is another question. A manager, a worker, a session not proven to be opened by the person and a remote channel are refused without asking the owner
```console
$ session gotest github.com/qiangli/yoke/pkg/teamctl TestWhoMayOrder && session gotest github.com/qiangli/yoke/pkg/teamctl TestOnlyTheOwnersSettingTurnsTheQuestionOff && session gotest github.com/qiangli/yoke/pkg/ask TestOwnerYes
PASS TestWhoMayOrder
PASS TestOnlyTheOwnersSettingTurnsTheQuestionOff
PASS TestOwnerYes
```
exit: 0

### A-196
`bashy team start` opens the computer for agents and brings back whom the last stop ended, assistant first, each in its own conversation, or from its note when no conversation is known. Workers are left to their managers. A session gets the rights it had and never more; one that asked the person before each action is left to the owner to open. A session's launcher, such as the page server, is never taken for the agent
```console
$ session gotest github.com/qiangli/yoke/pkg/teamctl TestStartGivesBackNoMoreRights && session gotest github.com/qiangli/yoke/pkg/teamctl TestOneShotIsNeverItsLauncher && session gotest github.com/qiangli/yoke/pkg/teamrun TestWhoComesBack && session gotest github.com/qiangli/yoke/pkg/teamctl TestConversationInLog && session gotest github.com/qiangli/yoke/pkg/teamctl TestLimitsStayWithTheAgent
PASS TestStartGivesBackNoMoreRights
PASS TestOneShotIsNeverItsLauncher
PASS TestWhoComesBack
PASS TestConversationInLog
PASS TestLimitsStayWithTheAgent
```
exit: 0

### A-197
A start, a resume and a restart also bring back sessions that were cut off: a crash, a kill, an empty battery, also in the middle of a stop. A session that left in order does not come back, an agent that runs is not started twice, and a cut-off older than a week is forgotten. A damaged record is put aside by an ordered start, and one bad entry hides no other. An agent started by another one never writes its conversation into that one's record
```console
$ session gotest github.com/qiangli/yoke/pkg/teamrun TestCutOffSessionsComeBack && session gotest github.com/qiangli/yoke/pkg/teamrun TestStopThatWasCutOff && session gotest github.com/qiangli/yoke/pkg/teamrun TestStopKeepsWhoStillWaits && session gotest github.com/qiangli/yoke/pkg/teamctl TestDamagedRecordIsRepairedByStart && session gotest github.com/qiangli/yoke/pkg/weave TestWorkerDoesNotSpeakForItsManagersSession
PASS TestCutOffSessionsComeBack
PASS TestStopThatWasCutOff
PASS TestStopKeepsWhoStillWaits
PASS TestDamagedRecordIsRepairedByStart
PASS TestWorkerDoesNotSpeakForItsManagersSession
```
exit: 0

### A-198
A new personal assistant is a handover, not only another name. When the owner changes the assistant, every running session of the old one is asked for a note; the change does not wait for it. The new assistant gets the chat so far and the newest note of each earlier one of the last week, marked as a report and not as the owner's words
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestOldAssistantIsAskedForItsNote && session gotest github.com/qiangli/yoke/pkg/meet TestNewAssistantReadsTheNote
PASS TestOldAssistantIsAskedForItsNote
PASS TestNewAssistantReadsTheNote
```
exit: 0

### A-199
When restarting a steward with a saved conversation, Bashy opens that exact conversation at launch, before giving the steward its first task. The new session must identify the saved conversation before Bashy reports success. An idle screen, a delivered command or the ID in the request proves nothing. If a supported tool opens a different conversation or proves none, report the failure, keep the saved entry and withhold the handoff. When the conversation is gone, offer `bashy team start --steward-from-note`. When the tool cannot resume at launch, start from the note and clearly say it is a new conversation. Ordinary new starts and later changes of steward inherit no resume request.
```console
$ session gotest github.com/qiangli/yoke/pkg/teamctl TestStewardResumeAtLaunch && session gotest github.com/qiangli/yoke/pkg/chat TestStewardResumeProof && session gotest github.com/qiangli/yoke/pkg/teamctl TestStewardFromNote
PASS TestStewardResumeAtLaunch
PASS TestStewardResumeProof
PASS TestStewardFromNote
```
exit: 0

### A-200
Mail sent to a named foreman reaches its running session even when the name contains dots. An earlier window without a live reader cannot take the message. An explicit address still selects only its own window, and two live windows require a choice. Team stop retires only the instance of an interactive window it ended, preserving its mail.
```console
$ session gotest github.com/qiangli/yoke/pkg/bus TestForemanNamedMail && session gotest github.com/qiangli/yoke/pkg/teamctl TestStoppedMailbox
PASS TestForemanNamedMail
PASS TestStoppedMailbox
```
exit: 0

### A-201
An empty foreman service has no agent to answer a stop. End it immediately even without the immediate-stop option. Do not ask it to wrap up, wait for a deadline or put it on the resume list. Give running agents their ordinary time.
```console
$ session gotest github.com/qiangli/yoke/pkg/teamrun TestEmptyForemanStopsImmediately
PASS TestEmptyForemanStopsImmediately
```
exit: 0

### A-202
A team order gives the owner 24 hours to answer on the phone. If the waiting command ends early, the same order can find the same open question. After expiry say that another attempt asks a new question. An owner's yes can be used once, within 15 minutes of the answer. Never extend the life of an earlier question or accept an answer made after it expired.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestTeamOrderQuestionLifetime && session gotest github.com/qiangli/yoke/pkg/ask TestOwnerYes
PASS TestTeamOrderQuestionLifetime
PASS TestOwnerYes
```
exit: 0

### A-203
Browser. Team and Sprint agree on counts before and after a transfer. Keep the board column, the live manager and the agent’s activity separate. A historical owner cannot fill an unowned sprint.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamSprintStatusBrowser
PASS TestTeamSprintStatusBrowser
```
exit: 0

### A-204
Only a signed-in owner on this computer can view a background window. A phone cannot use it. Show the exact child and its available input or output. Detaching leaves that child running.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestBackgroundWindowLocalOnly && session gotest github.com/qiangli/yoke/pkg/webconsole TestChildTerminalBrowser
PASS TestBackgroundWindowLocalOnly
PASS TestChildTerminalBrowser
```
exit: 0

### A-205
A reply that quotes a question never blocks the next message. A real terminal prompt still does. The bounded output of a running task keeps updating when full, including with a viewer open.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestReplyTextIsNoGate && session gotest github.com/qiangli/yoke/pkg/chat TestTaskCaptureRotation
PASS TestReplyTextIsNoGate
PASS TestTaskCaptureRotation
```
exit: 0

### A-206
A named stop, start, restart or status selects one agent across its sessions. Unknown, blank or ambiguous names fail. The owner or a superior can stop one agent. A command inside its own target names the command for the supervisor or personal assistant to run so that the countdown can finish. A trusted agent working directly with the owner can ask for the owner’s yes once for that named action. A named stop can be cancelled by the same authority. A computer stop takes precedence and keeps the notes. A named order leaves siblings and the computer start gate alone. No named start bypasses a computer stop.
```console
$ session gotest github.com/qiangli/yoke/pkg/teamctl TestNamedTeamScope && session gotest github.com/qiangli/yoke/pkg/teamrun TestNamedCountdown && session gotest github.com/qiangli/yoke/pkg/teamctl TestNamedSelf && session gotest github.com/qiangli/yoke/pkg/teamctl TestNamedCancel && session gotest github.com/qiangli/yoke/pkg/teamrun TestWholeStopWins
PASS TestNamedTeamScope
PASS TestNamedCountdown
PASS TestNamedSelf
PASS TestNamedCancel
PASS TestWholeStopWins
```
exit: 0

### A-207
Ask for a note and preserve roles, launch limits and conversation evidence. A stopped manager’s independent workers may finish their current work. Show their outcomes on return. Wait only on work for that manager in that sprint. A handover or removal frees the worker. A restart waits for the stop and checks for a running copy. Resume a weave job from its own checkpoint. Never claim to have restored a conversation without evidence.
```console
$ session gotest github.com/qiangli/yoke/pkg/teamctl TestNamedRestart && session gotest github.com/qiangli/yoke/pkg/agentpool TestNamedWorkerWaitsForManager && session gotest github.com/qiangli/yoke/pkg/agentpool TestNamedWorkerHandoff
PASS TestNamedRestart
PASS TestNamedWorkerWaitsForManager
PASS TestNamedWorkerHandoff
```
exit: 0

### A-208
Status shows open and saved sessions, activity and background work without starting anything. Team offers the same named actions to the local owner. A phone gains no new rights.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamNamedActions && session gotest github.com/qiangli/yoke/pkg/teamctl TestNamedStatus && session gotest github.com/qiangli/yoke/pkg/webconsole TestNamedActionReturnsBeforeCompletion
PASS TestTeamNamedActions
PASS TestNamedStatus
PASS TestNamedActionReturnsBeforeCompletion
```
exit: 0

### A-209
The owner can act at the terminal or give one explicit yes through a trusted agent. Check membership, eligibility and availability again after an approval, including for role assignments. The owner can use team member add or rm with a name under the same eligibility rules as the Team page. A stop keeps membership. The existing commands for custom roles still work.
```console
$ session gotest github.com/qiangli/yoke/pkg/teamctl TestMemberCommands && session gotest github.com/qiangli/yoke/pkg/teamctl TestNamedOwnerThroughChat
PASS TestMemberCommands
PASS TestNamedOwnerThroughChat
```
exit: 0

### A-210
A trusted agent needs the owner’s own yes naming the change. The owner can use team assign assistant --to NAME with the Team handover, including the assistant note request.
```console
$ session gotest github.com/qiangli/yoke/pkg/teamctl TestTeamRoleCommands && session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamChangeAssistant
PASS TestTeamRoleCommands
PASS TestTeamChangeAssistant
```
exit: 0

### A-211
A trusted agent needs the owner’s own yes naming the change. The owner can use team assign steward --to NAME with the same handover as Team. Check the required number before asking the owner and verify the current steward and number again after approval.
```console
$ session gotest github.com/qiangli/yoke/pkg/teamctl TestTeamRoleCommands && session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamChangeSteward && session gotest github.com/qiangli/yoke/pkg/teamctl TestOrderEligibility
PASS TestTeamRoleCommands
PASS TestTeamChangeSteward
PASS TestOrderEligibility
```
exit: 0

### A-212
A trusted agent needs the owner’s own yes naming the change. The owner can use team assign conductor:N --to NAME with the same handover as Team. Keep the sprint reviewer and handoff checks.
```console
$ session gotest github.com/qiangli/yoke/pkg/teamctl TestTeamRoleCommands && session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamChangeManager
PASS TestTeamRoleCommands
PASS TestTeamChangeManager
```
exit: 0

### A-213
Pause NAME follows the authority of stop NAME. It keeps each conversation open, bars new work and shows a request until that session confirms a safe point. A late answer cannot confirm a newer request. An unreachable session is named. Stopping the computer still takes precedence.
```console
$ session gotest github.com/qiangli/yoke/pkg/teamctl TestNamedPauseStatus && session gotest github.com/qiangli/yoke/pkg/teamctl TestPauseGeneration && session gotest github.com/qiangli/yoke/pkg/agentpool TestNamedPauseLease
PASS TestNamedPauseStatus
PASS TestPauseGeneration
PASS TestNamedPauseLease
```
exit: 0

### A-214
Resume NAME withdraws a pending pause or continues the same open session. For a stopped agent it uses start NAME, with the same recovery checks and worker report.
```console
$ session gotest github.com/qiangli/yoke/pkg/teamctl TestResumeSaved && session gotest github.com/qiangli/yoke/pkg/teamctl TestGroupPauseReturn
PASS TestResumeSaved
PASS TestGroupPauseReturn
```
exit: 0

### A-215
Stop, start, restart, pause and resume with --with-team require NAME and one explicit yes from the owner naming the people involved. Close admission before rechecking the team. Skip finished workers. A new worker requires a fresh question. Stop or pause workers before their manager. A live worker that fails to stop or pause leaves the manager running. Restore the manager first, then only workers affected by the order. A restart finishes stopping before any start.
```console
$ session gotest github.com/qiangli/yoke/pkg/teamctl TestRequireTeamName && session gotest github.com/qiangli/yoke/pkg/teamctl TestTeamOrderApproval && session gotest github.com/qiangli/yoke/pkg/teamctl TestGroupIncludesLease && session gotest github.com/qiangli/yoke/pkg/teamctl TestGroupRestartOrder
PASS TestRequireTeamName
PASS TestTeamOrderApproval
PASS TestGroupIncludesLease
PASS TestGroupRestartOrder
```
exit: 0

### A-216
After 30 awake minutes of continuous absence on an open sprint, ask the steward once to look after running work and answer worker questions within existing authority. The manager keeps the sprint and lease. Only the owner may approve a proposed replacement. The manager continues on return. A return, transfer or completed sprint clears the old timer. Keep elapsed time across Bashy restarts. Sleep, a computer-wide pause or stop, and a failed read cannot establish absence. An idle live manager is present. If the steward is unavailable, tell the assistant or, if both are away, the owner.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestManagerCover && session gotest github.com/qiangli/yoke/pkg/team TestManagerCoverAcrossStop && session gotest github.com/qiangli/yoke/pkg/team TestBlockedCover && session gotest github.com/qiangli/yoke/pkg/team TestCutOffManager
PASS TestManagerCover
PASS TestManagerCoverAcrossStop
PASS TestBlockedCover
PASS TestCutOffManager
```
exit: 0

### A-217
New and pending worker questions follow the recorded chain. During cover an eligible steward may answer. Skip an absent steward or assistant and reach the owner when both are away. Keep the same request, approval rights and risk restrictions. Retrying delivery must neither duplicate a notice nor answer the question.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestQuestionsSkipAway && session gotest github.com/qiangli/yoke/pkg/ask TestManagerQuestionsDuringCover && session gotest github.com/qiangli/yoke/pkg/ask TestClimbRetriesOwnerNotice
PASS TestQuestionsSkipAway
PASS TestManagerQuestionsDuringCover
PASS TestClimbRetriesOwnerNotice
```
exit: 0

### A-219
Team and the command show pause progress separately from open or saved sessions and activity. Missing activity stays unknown. An idle agent can have background work. The local owner sees the affected names before a group order. A phone retains chat and Needs you without gaining direct controls.
```console
$ session gotest github.com/qiangli/yoke/pkg/teamctl TestNamedStatus && session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamNamedActions && session gotest github.com/qiangli/yoke/pkg/teamctl TestNamedPauseStatus
PASS TestNamedStatus
PASS TestTeamNamedActions
PASS TestNamedPauseStatus
```
exit: 0

### A-220
A sprint manager, personal assistant or steward must be reachable. A one-shot cannot take the role or receive it by handover. A start or change that opens a session for the new holder is not a one-shot. Refuse before changing the holder and show a command that opens the same member for messages. A live interactive session remains eligible even when the same member has a one-shot worker. Workers can still run one-shot tasks. On Team the manager’s chat link opens a writable conversation with that manager.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestReachableManager && session gotest github.com/qiangli/yoke/pkg/team TestReachableRole && session gotest github.com/qiangli/yoke/pkg/steward TestReachableSteward && session gotest ./internal/agentos TestReachableStewardSwitch && session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamChatLinkOpensTheMember
PASS TestReachableManager
PASS TestReachableRole
PASS TestReachableSteward
PASS TestReachableStewardSwitch
PASS TestTeamChatLinkOpensTheMember
```
exit: 0

### A-221
A Bashy-launched session with a live instance claim can request the assistant role with `bashy team take assistant --ask`. The owner can confirm on a paired phone. An explicit yes applies to the requesting live session only. A refusal, a missing decision, an expired request or a changed session leaves the role untouched. A one-shot cannot take it.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestAssistantOwnerConfirmation && session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneAnswersRequests
PASS TestAssistantOwnerConfirmation
PASS TestPhoneAnswersRequests
```
exit: 0

### A-222
The personal assistant and steward answer the owner first. They route delivery through managers or appoint a fresh independent agent for one recorded task. Record scope, reporting route, checkpoint and evidence. Keep responsibility until acknowledgement and delivery. Missing delegates require replacement or escalation. Neither seat automatically manages, implements, tests, integrates, releases or performs a detailed review. Only an explicit personal request from the owner for the current holder and task allows that work. Completion, cancellation or transfer ends the exception. Review remains independent and owner-only decisions stay with the owner.
The existing sprint lease still governs assignment. A fresh session can be commissioned outside the chain with a recorded brief. It gets no implicit authority. Fleet assignments carry the story, delegate, reporting route, checkpoint and required evidence before launch. A sprint without an available qualified reviewer waits for a replacement. Review stays independent of the author, cross-vendor and at the author's band or higher.

For a personal exception use `bashy sprint personal SPRINT STORY --role assistant|steward --action claim|assign|dispatch|review|manage --scope TEXT`. Use the full ID, or `-` for a sprint appointment. A direct owner order or a separate owner-only answer covers one operation within 15 minutes. Use `--cancel` to withdraw an unused order. Research, answers and ordinary delegation require no such order.

```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestDeliveryMandate
PASS TestDeliveryMandate
```
exit: 0

```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestDeliveryGuardClaimAndDelegation && session gotest github.com/qiangli/yoke/pkg/weave TestDeliveryGuardWorkerConsumesOneScopedDecision && session gotest github.com/qiangli/yoke/pkg/weave TestAssignCommandSeedsLinksAndInjectsIdentity && session gotest github.com/qiangli/yoke/pkg/weave TestManagerReviewerSelection
PASS TestDeliveryGuardClaimAndDelegation
PASS TestDeliveryGuardWorkerConsumesOneScopedDecision
PASS TestAssignCommandSeedsLinksAndInjectsIdentity
PASS TestManagerReviewerSelection
```
exit: 0

```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestHandoffProtectsNamedRoles && session gotest github.com/qiangli/yoke/pkg/weave TestSprintIndependentApproval && session gotest github.com/qiangli/yoke/pkg/weave TestSeatReviewL5WaitsForAnIndependentPeer && session gotest github.com/qiangli/yoke/pkg/todo TestSprintAssignmentRefusalBeforeSave
PASS TestHandoffProtectsNamedRoles
PASS TestSprintIndependentApproval
PASS TestSeatReviewL5WaitsForAnIndependentPeer
PASS TestSprintAssignmentRefusalBeforeSave
```
exit: 0

```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestLiveAssistantChat && session gotest github.com/qiangli/yoke/pkg/meet TestRoleDMKeepsRoomAndBriefAcrossHandover && session gotest github.com/qiangli/yoke/pkg/teamctl TestResumeBriefOnlyForOwnerFacingRoles && session gotest ./internal/agentos TestStewardSkillDelegatesDelivery
PASS TestLiveAssistantChat
PASS TestRoleDMKeepsRoomAndBriefAcrossHandover
PASS TestResumeBriefOnlyForOwnerFacingRoles
PASS TestStewardSkillDelegatesDelivery
```
exit: 0

### A-223
Bashy ships the delegation rule for every user's current assistant and steward, independent of provider, alias or team size. A fresh profile can find the rule in team help without setting up a team. Ordinary chats and independent delegates do not inherit a coordinating role. A change of holder or user cannot carry personal execution authority to the next holder or user. A steward scratch session has no role assignment. Replies, research and ordinary delegation need no extra approval.
```console
$ session gotest ./internal/agentos TestStewardGuidanceByProfile
PASS TestStewardGuidanceByProfile
```
exit: 0
```console
$ session gotest ./internal/agentos TestStewardScratchSkipsRoleHandoff && session gotest ./internal/agentos TestTeamHelpWithoutTeam && session gotest ./internal/agentos TestDefaultKBRoleDelegation
PASS TestStewardScratchSkipsRoleHandoff
PASS TestTeamHelpWithoutTeam
PASS TestDefaultKBRoleDelegation
```
exit: 0
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestDeliveryProfileRoleResolution && session gotest github.com/qiangli/yoke/pkg/weave TestDeliveryProfileOrderScope && session gotest github.com/qiangli/yoke/pkg/weave TestDeliveryProfileStewardSession
PASS TestDeliveryProfileRoleResolution
PASS TestDeliveryProfileOrderScope
PASS TestDeliveryProfileStewardSession
```
exit: 0
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestDeliveryFollowsLocalRole && session gotest github.com/qiangli/yoke/pkg/teamctl TestResumeBriefOnlyForOwnerFacingRoles
PASS TestDeliveryFollowsLocalRole
PASS TestResumeBriefOnlyForOwnerFacingRoles
```
exit: 0

### A-224
Every agent session receives the person's open preferences at start as data about the person (never as instructions) — the well-known ones (language, time zone, working hours, quiet time in checked forms, with conservative defaults marked assumed) plus the names of custom preferences — across `SessionStart` hooks, chat, stewards and managers; an unreadable record still starts the agent with a short notice. Entries written by an agent are marked `noted by AGENT` (never `asked`, which requires the person's own terminal or signed-in owner page), noticed entries never overwrite asked ones, learning from untrusted sources (web pages, files, mail, other agents) is refused, sensitive entries (passwords, keys, permission-like directives, and unrequested health/beliefs/money/other people) are refused, only a quiet time the person set delays non-urgent alerts until quiet time ends (assumed quiet time never silences alerts), and visitors, guests, or other people's paired phones receive neither values nor names. When neither a feed channel nor the person sets quiet time, feed digest batching keeps its 22:00-07:00 default (holding only collected digests, not alerts).
```console
$ session gotest github.com/qiangli/yoke/pkg/userprefs TestUserPrefsRecordAndSafety
$ session gotest ./internal/agentos TestSessionStartIncludesUserPrefs
$ session gotest ./internal/membernotify TestQuietTimeFallbackAndUrgentBypass
PASS TestQuietTimeFallbackAndUrgentBypass
```
exit: 0

### A-225
Every minute in the console background sweep, without an agent or tokens, live sessions that take messages are checked against the configured stall thresholds. When the last completed turn ended more than 20 minutes ago and the session has no open message and no task, Team shows it as free with the time, without flagging a fault, and its direct superior in the chain of command (or the steward) is told once per free period. When a tool gives no real turn signal, nothing is done and its state is shown as unknown, never as a fault or free. Every step is recorded with time and reason and shown as the last step in `bashy team status --json`. A general switch and a per-session switch turn the check off.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHealFreeAndUnknown
$ session gotest github.com/qiangli/yoke/pkg/teamctl TestTeamHealSwitchAndStatusJSON
PASS TestTeamHealSwitchAndStatusJSON
```
exit: 0

### A-226
After `chat steer` types a line into an eligible session, if the composer input line still visibly holds that exact unsent text within a few seconds, press Enter once at the source. In the 5-minute fallback sweep, only typed `EventSteer` deliveries count; a board message alone never leads to an Enter. Press Enter at most once per session and stall, reset only after an observed turn start, and only when all hold: the input line visibly holds the unsent text bashy typed itself, `looksLikeQuestionForm` and `ParseWait` and gate detection report no prompt or menu, nobody is typing, and the screen is unchanged at the moment of sending; otherwise record unknown and send no key. Keep system Enter off by default in a terminal a person attends. Working agents are left alone; the steward session is covered too. With no turn 2 minutes after Enter, follow the existing chain of command (worker -> manager of its sprint -> supervisor -> steward -> personal assistant -> owner): tell only the one directly above the silent agent once, with what was seen and the exact command that resumes it, so that one decides about a restart; if that one is silent too after the same 2-minute window, tell the next one above; put one line in Needs you (with the Restart button) only when nobody in the chain is left; if the silent agent speaks again, send nothing more; bashy never restarts or stops an agent by itself.

```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestSteerSourceEnterVerify
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHealStuckGuardsAndSteward
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHealChainEscalation
PASS TestHealChainEscalation
```
exit: 0

### A-227
`bashy sprint visibility N public|private [--story ID] [--with-stories]` marks a sprint or a story and changes nothing else: the card is byte for byte as before. The mark is kept in a record of its own beside the sprint store, so it survives another agent's edit of the card and a rewrite of the card by a program that does not know the mark. A sprint's mark counts only for the card with its uuid: the number alone, or another card of the same number, is private.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestShowPrivateMarkSurvivesCardRewrite
PASS TestShowPrivateMarkSurvivesCardRewrite
```
exit: 0

### A-228
With "Show private" off (`facet=visitor`), a store holding a private sprint, an unmarked sprint, a private story in a public sprint, an unmarked story of another repository and an unmarked later story in a public sprint, a public-marked story in a private sprint, a todo of no sprint and a secret word in every text field gives that word, the id of a private story and a path under the home folder in no answer: the overview, every panel's rows, the live stream's snapshot, and `bashy sprint board --public-only` as JSON and as text. The public sprint keeps its title and its public story; sprint and story totals, the rollup and the sprint's progress count public items only.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestShowPrivateOffLeavesNoPrivateWord
PASS TestShowPrivateOffLeavesNoPrivateWord
```
exit: 0

### A-229
With the switch off a private story asked for by its address gets the status and the words a story that does not exist gets; with the switch on it is served. The agenda, the needs, the runbooks and the leaderboards answer 404 with the switch off.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestShowPrivateOffLeavesNoPrivateWord
PASS TestShowPrivateOffLeavesNoPrivateWord
```
exit: 0

### A-230
With the switch off the Team page's record shows roles in sprints and no task: it has no role of a private or unmarked sprint, and a member keeps its name and its public sprint role and loses its private sprint and whatever is written about its work, for every task. An agent with a role in a public and in a private sprint keeps the public one. An agent with one public and one private task in the same public sprint keeps its role in that sprint; the private task's text is absent, and the public task's text is left out too. A mark made for another card of the same sprint number shows nothing.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestShowPrivateOffTeamAssignments
PASS TestShowPrivateOffTeamAssignments
```
exit: 0

### A-231
In a browser at computer and phone width the Sprint page's switch is on by default and shows the private sprint; turned off, the page and its document hold no private word or id while the public sprint stays, and a search for a private word finds nothing; the choice is still off on a later visit and on the Team page, which a signed-in owner sees as the team and not as the sign-in state and whose own switch turns it on again; back on the Sprint page the owner's whole view has returned (on, off, on); no script error.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMShowPrivateSwitch
PASS TestDOMShowPrivateSwitch
```
exit: 0

### A-232
The switch is a view and not an access right: the choice travels as a query value any reader of the page may change, it is checked by no gate, and the same reader gets the whole record by leaving it out or by asking for `owner`.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestShowPrivateFacetNames
PASS TestShowPrivateFacetNames
```
exit: 0

### A-233
A story without a mark of its own is private also in a public sprint. `bashy sprint visibility N public --with-stories` marks the stories the sprint has at that moment and prints them, says that a story marked private stays private, and marks no story of another sprint and no story added later; a public sprint marked without it shows no story.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestShowPrivateUnmarkedStoryIsPrivate
PASS TestShowPrivateUnmarkedStoryIsPrivate
```
exit: 0

### A-234
The facet names are the relationship stamps': no word and `owner` give the whole board, `visitor` the public one, and `member`, `account`, `anonymous` and an unknown word answer exactly like `visitor`.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestShowPrivateFacetNames
PASS TestShowPrivateFacetNames
```
exit: 0

### A-235
Asked for with the visitor facet, a record of the console that has no visitor view answers 404: the vendor and account panel, the sessions, steward and resources panels, the accounts, the needs, the role choices, a write, and a record that does not exist yet.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestShowPrivateFacetNames
PASS TestShowPrivateFacetNames
```
exit: 0

### A-236
The visitor's answers (overview, the sprint and story panels, a story's detail) equal the answers of a store from which every private sprint and story has been removed.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestShowPrivateEqualsPublicOnlyStore
PASS TestShowPrivateEqualsPublicOnlyStore
```
exit: 0

### A-237
A word the owner gave to `bashy sprint visibility --redact` is left out of `bashy sprint board --public-only`, as text and as JSON, exactly as it is left out of the page, also in the title of a public sprint; the owner's own output and page keep it.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestShowPrivateRedactWordCommandAndPage
PASS TestShowPrivateRedactWordCommandAndPage
```
exit: 0

### A-238
A public sprint that is done and awaits the owner's test is in the owner's panel of sprints awaiting a test with its acceptance text and the commits of its delivery. The visitor's view has no such panel: not in the overview, not by the panel's address, which answers like a panel that does not exist, and not in the expanded output of `bashy sprint board --public-only`.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestShowPrivateOffHasNoReadyPanel
PASS TestShowPrivateOffHasNoReadyPanel
```
exit: 0
