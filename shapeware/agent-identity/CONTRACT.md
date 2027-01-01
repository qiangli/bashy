# Agent identity Contract (`CONTRACT.md`)

Behavioural specification for the `agent-identity` surface, based on bashy
`5a3db95e99e4f086d4c2869642b8399e869c150e`. Decision of 2026-12-16.

## Service rules

Who started the work determines who speaks. Follow the process tree.
A person who opens a vendor assistant speaks as that person through the
tool, including background work below the attended harness. A dispatcher
launch speaks as the roster member in the live launch record, even with
every launcher variable removed. A service started by the outpost's
service manager speaks as the outpost through the service channel.
A remote assistant speaks for the signed-in account identified by the
gateway's stamped author; where the host OS cannot carry that owner record
safely to a verb child (Windows), the record omits the owner's name and says
plainly that it came through an assistant (`assistant via gateway`).
On pull, the conductor checks the gateway event and current owner admission.
The command gate passes the owner's name and client label to one todo or
sprint command when it recognizes the conductor. A launched agent keeps
its own identity.
An agent started through the gateway inherits the gateway effect ceiling
(`BASHY_GATEWAY_CAP`), so it can never answer or confirm a decision, even as a
delegate. Everything else is unattributed.

Environment names and session IDs are display hints. They cannot establish
or replace the speaker. Attribution gives no authority to confirm a
person-only action. A decided request records the person's own answer
apart from every answer an agent gave for them, and an agent cannot write
that record (A-72). A session that another session starts gets its own
name or none: the starter's name, instance and session claim do not pass
to it in `BASHY_AGENT`, `BASHY_AGENT_ID`, `WEAVE_AGENT` or `BASHY_PRINCIPAL`,
so its messages name it and it does not sit in its starter's seat (A-73).
The person's name in `BASHY_PRINCIPAL` still passes. A session that an agent
starts without a name is the agent `unnamed-agent`: never the person, and no
seat, roster entry, contact rule, claim or message is held under that name
(A-74). The same holds at every other start: a sprint worker, its successor
after a takeover, a gateway worker and a background run, and for the name in
`WEAVE_CONDUCTOR` (A-75). The contact scope limits an agent whichever
signal names it, not `BASHY_AGENT` alone (A-76). The verbs that take or read
something under a name alone refuse `unnamed-agent` and say how to start a
session with a name, and the agent list does not take that name (A-77). A started session has an episode of its own,
never its starter's, also under its starter's name; two one-shots of one name are two holders, and only a session that is resumed or restored keeps its episode (A-78). A person who starts a tool without a name changes nothing. An ordinary shell without a harness stays usable.
Refuse a detached assistant on coordination verbs before recording anything.
Reopening it in a terminal must work. Help remains available. The existing
`BASHY_ADHOC_IDENTITY=off` switch keeps anonymous `claim list` available
without automatic naming. It supplies no speaker or approval and cannot
authorize taking a claim or posting a message.

A-02 through A-09, A-12, A-13 and A-24 are retired. They required synthetic
names, instances, claims or mailboxes derived from a vendor session or PID.
Those keys cannot say who launched the work. A-18 now checks the opposite
of self-declaration. A-10 still checks one-shot mail hints. A-20, A-21 and
A-23 cover explicit chat launch IDs for steering, separate from authorship.

## Definitions (input)

- **Coordination verbs** are exactly the set {`mb`, `messages`, `inbox`, `notify`, `meet`, `claim`, `sprint`, `todo`, `issue`, `weave`, `handoff`, `resume`, `delegate`, `coach`, `foreman`, `supervise`, `ask`, `bus`, `feed`, `herald`, `activity`}: a verb is a coordination verb when its name equals one of these, and is not otherwise. Boundary pair: `claim` is in the set and is refused for a detached assistant (A-14), while `instance` is not in the set and runs for the same session (A-16).
- A **request for help** is a verb followed by `--help`, `-h` or `help` before any `--`. It is never refused (A-17).

## How assertions are judged

Run in order in a disposable directory with fresh HOME and TMPDIR.
`session human` sets no markers. `unnamed` sets GEMINI_CLI=1 without
a harness. Suffixes +off, +exec and +inproc add BASHY_ADHOC_IDENTITY=off,
BASHY_ADAPTER_EXEC=1 and BASHY_ADAPTER_INPROC=1 respectively.
`attended` runs under a foreground vendor harness on a disposable terminal,
`background` runs its command in a background shell below that harness,
and `attended+name` adds BASHY_AGENT=robin. Its message probe posts the
example to the isolated board and prints the recorded author and body,
rendering the exact local account as PERSON. `service` runs a one-shot
unit under bashy service run and prints the child's output.
`session gotest PKG NAME` runs one exact test in the implementation or
its pinned dependency and prints PASS NAME only on a verified pass.

## Output rules

Compare plain stdout then stderr, ignoring hint lines. `...` matches any
text. Refusals have exit 2 and include the recovery instructions below.

### A-01
A plain caller under the bashy judge runs unnamed and unrefused.
```console
$ session human claim list
claim: nobody is working on this host
```
exit: 0

### A-10
A pending message triggers one hint without its body.
```console
$ session gotest ./internal/agentos TestUnreadHintReachesANativeAgentSession
PASS TestUnreadHintReachesANativeAgentSession
```
exit: 0

### A-14
A detached caller is refused before coordination, including during adapter dispatch.
```console
$ session unnamed claim list
bashy claim: unattributed agent session: an agent id is required: no attached gemini harness
Reopen the assistant in your terminal or launch a registered member through the dispatcher. For an outpost service, use bashy service restart NAME under bashy supervisord. Environment variables cannot establish a speaker.
```
exit: 2

### A-15
A detached caller is refused before coordination, including during adapter dispatch.
```console
$ session unnamed mb post x
bashy mb: unattributed agent session: an agent id is required: no attached gemini harness
Reopen the assistant in your terminal or launch a registered member through the dispatcher. For an outpost service, use bashy service restart NAME under bashy supervisord. Environment variables cannot establish a speaker.
```
exit: 2

### A-31
A detached caller is refused before coordination, including during adapter dispatch.
```console
$ session unnamed+exec claim list
bashy claim: unattributed agent session: an agent id is required: no attached gemini harness
Reopen the assistant in your terminal or launch a registered member through the dispatcher. For an outpost service, use bashy service restart NAME under bashy supervisord. Environment variables cannot establish a speaker.
```
exit: 2

### A-32
A detached caller is refused before coordination, including during adapter dispatch.
```console
$ session unnamed+inproc claim list
bashy claim: unattributed agent session: an agent id is required: no attached gemini harness
Reopen the assistant in your terminal or launch a registered member through the dispatcher. For an outpost service, use bashy service restart NAME under bashy supervisord. Environment variables cannot establish a speaker.
```
exit: 2

### A-16
A non-coordination verb runs and no instance was minted.
```console
$ session unnamed instance list
UUID  LABEL  FAMILY  STATE  AGENT / STARTED BY
```
exit: 0

### A-17
A request for a coordination verb's help is not refused.
```console
$ session unnamed claim --help
---
name: bashy-claim
...
```
exit: 0

### A-18
The posted message names the person even with a roster name in the environment.
```console
$ session attended+name mb post "$(cat examples/message.txt)"
PERSON: ping from two
```
exit: 0

### A-19
The same detached caller with the switch off can list claims.
```console
$ session unnamed+off claim list
claim: nobody is working on this host
```
exit: 0

### A-20
The resolved launch of `bashy claude` states the per-launch session form.
```console
$ session human claude --dry-run
tool: claude
model: (vendor default)
binding: claude
session: claude-<8 hex>, new per launch
argv: ...
Steer it: bashy chat steer claude "..."   (watch: bashy chat attach claude)
```
exit: 0

### A-21
The tool's help states it too, with how to reach one session among several.
```console
$ session human claude --help
Usage:
  bashy claude [--model MODEL] [--yolo|--no-yolo] [PROMPT...]
...
bypass on. Each launch gets its own session id, claude-<8 hex> (shown in the
launch banner and by bashy chat sessions). While one claude session is live,
the tool name reaches it: bashy chat steer claude "...".
...
  session:  claude-<8 hex>, new per launch
...
With several live, use the full id: bashy chat sessions
```
exit: 0

### A-22
The shell itself is not part of this surface: an unidentifiable session runs it.
```console
$ session unnamed -c 'echo plain shell'
plain shell
```
exit: 0

### A-23
A live `bashy TOOL` session takes its id from the UUID its instance opens with (cited test, yoke `pkg/chat`).
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestJoinAdHocDerivesTheIDFromTheInstanceUUID
PASS TestJoinAdHocDerivesTheIDFromTheInstanceUUID
```
exit: 0

### A-25
Reopening the assistant in a terminal fixes A-14 without declaring a name.
```console
$ session attended claim list
claim: nobody is working on this host
```
exit: 0

### A-26
A background command from that session remains admitted.
```console
$ session background claim list
claim: nobody is working on this host
```
exit: 0

### A-27
A live dispatcher record identifies robin without launcher variables and preserves agent restrictions.
```console
$ session gotest github.com/qiangli/yoke/pkg/bus TestStampAdHocIdentityUsesLiveDispatcherRecord
PASS TestStampAdHocIdentityUsesLiveDispatcherRecord
```
exit: 0

### A-28
A supervised service can coordinate on a clean outpost.
```console
$ session service claim list
claim: nobody is working on this host
```
exit: 0

### A-29
The gateway polling entry (weave conduct) under supervisord and service run has an outpost speaker and service channel.
```console
$ session gotest github.com/qiangli/yoke/pkg/bus TestSupervisedServiceSpeaker
PASS TestSupervisedServiceSpeaker
```
exit: 0

### A-30
The signed-in gateway author controls access even when the payload claims the owner.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestGatewayMemberApproval
PASS TestGatewayMemberApproval
```
exit: 0

### A-33
Both foreground and background use the local account and vendor channel.
```console
$ session gotest github.com/qiangli/yoke/pkg/bus TestAttendedHarnessBackgroundSpeaker
PASS TestAttendedHarnessBackgroundSpeaker
```
exit: 0

### A-34
A closer detached harness cannot borrow service ancestry.
```console
$ session gotest github.com/qiangli/yoke/pkg/bus TestDetachedHarnessCannotClaimService
PASS TestDetachedHarnessCannotClaimService
```
exit: 0

## Which agent acted, and who started it (added 2026-12-23, Sprint 964)

Every authored record answers two questions in one form, printed by one
printer (`principal.Identity.String`): the AGENT as `tool:model` with its
session id, and STARTED BY as `KIND:NAME` — the owner, another person, or
an agent with its role (sprint manager, steward, personal assistant,
supervisor, worker) — keeping every link of a starter chain. The speaker
rule above does not change: an attended session still speaks as the
person who opened it; these fields say through which agent. They are
attribution and give no authority: they never satisfy a person-only
action. The starter comes from the process tree and the launch record,
never from an environment name or the agent's own claim. A model bashy
cannot see is recorded with its source — observed, declared or unknown —
and never guessed; a model outside the catalog is shown as declared.
Records written before these fields existed stay readable and are not
rewritten.

### A-42
The one printer renders every case in the same form.
```console
$ session gotest github.com/qiangli/yoke/pkg/principal TestIdentityStringOneForm
PASS TestIdentityStringOneForm
```
exit: 0

### A-43
A board post saves the agent and who started it, from the launch record.
```console
$ session gotest github.com/qiangli/yoke/pkg/bus TestPostStampsAgentIdentity
PASS TestPostStampsAgentIdentity
```
exit: 0

### A-44
A false environment name changes nothing, an unseen model says unknown, and an old post still prints.
```console
$ session gotest github.com/qiangli/yoke/pkg/bus TestIdentityNeverFromEnvironment
PASS TestIdentityNeverFromEnvironment
```
exit: 0

### A-45
A sprint comment carries the same identity form as a board post.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintCommentStampsIdentity
PASS TestSprintCommentStampsIdentity
```
exit: 0

### A-46
The session list shows each session's model (observed, declared or unknown) and who started it.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestSummarizeSessionsIdentity
PASS TestSummarizeSessionsIdentity
```
exit: 0

### A-47
The instance list shows the same identity, in text and --json.
```console
$ session gotest github.com/qiangli/yoke/pkg/instance TestInstanceListShowsIdentity
PASS TestInstanceListShowsIdentity
```
exit: 0

## Team changes from a terminal

The person's attended session can manage the reporting tree anywhere the
person can graft a role. Record the account and tool on the write. This
does not authorize an owner-seat transfer or a person-only approval.
A detached session must be given a usable way back. Run these in order.

### A-35
No write without attribution.
```console
$ session unnamed team add release-check --reports-to steward
team: no attached speaker for a team change
  fix: reopen the assistant in your terminal or launch a registered member through the dispatcher
```
exit: 1

### A-36
The terminal remedy succeeds.
```console
$ session attended team add release-check --reports-to steward
add: release-check
```
exit: 0

### A-37
Edit the role.
```console
$ session attended team set release-check --budget 3
set: release-check
```
exit: 0

### A-38
Seat a member.
```console
$ session attended team assign release-check --to robin
assign: release-check
```
exit: 0

### A-39
Release the seat.
```console
$ session attended team vacate release-check
vacate: release-check
```
exit: 0

### A-40
Remove the role.
```console
$ session attended team rm release-check
rm: release-check
```
exit: 0

### A-41
Verify the recorded author and channel, and preserve owner-only authority.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestAttendedTeamWrite
PASS TestAttendedTeamWrite
```
exit: 0

### A-48
Show the actual sender and starter on a steer, its board copy and timeline. Cover a terminal user, registered agent, unregistered agent, dispatched worker and unknown sender.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestSteerSender
PASS TestSteerSender
```
exit: 0

### A-49
Show the same actor and starter in a board record, live delivery and timeline for all five sender cases. Unknown senders stay unknown.
```console
$ session gotest github.com/qiangli/yoke/pkg/bus TestBoardSender
PASS TestBoardSender
```
exit: 0

### A-50
A pinned sprint instance and its terminal may have separate cards. Only a unique control socket on the same living process with the same verified start time identifies the session.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestSeatSessionProcess
PASS TestSeatSessionProcess
```
exit: 0

### A-51
An opened instance without a vendor marker keeps its claim across calls and respects other holders on Git writes. This guard grants no authorship or approval rights.
```console
$ session gotest ./internal/agentos TestInstanceGitGuard
PASS TestInstanceGitGuard
```
exit: 0

### A-52
Named agents in one harness may claim separate projects. Their claims still conflict on the same project.
```console
$ session gotest github.com/qiangli/yoke/pkg/policy/coord TestSiblingAgentsInOneHarness
PASS TestSiblingAgentsInOneHarness
```
exit: 0

### A-53
A signed-in owner prepares a story through an assistant. The record names both.
```console
$ session gotest github.com/qiangli/yoke/pkg/todo TestPrepareThroughGatewayIsTheOwners
PASS TestPrepareThroughGatewayIsTheOwners
```
exit: 0

### A-54
A named agent keeps its launch identity even when a gateway record is present.
```console
$ session gotest github.com/qiangli/yoke/pkg/bus TestGatewayRecordKeepsNamedAgent
PASS TestGatewayRecordKeepsNamedAgent
```
exit: 0

### A-55
A circle member keeps the member relationship and cannot run owner commands.
```console
$ session gotest ./internal/agentos TestGatewayRecordCaller
PASS TestGatewayRecordCaller
```
exit: 0

### A-56
A local command still records the local preparer.
```console
$ session gotest github.com/qiangli/yoke/pkg/todo TestLocalPrepareKeepsCaller
PASS TestLocalPrepareKeepsCaller
```
exit: 0

### A-57
A sprint start with instructions waits for approval of that command.
```console
$ session gotest ./internal/agentos TestGatewaySprintStartInstructionWaitsForApproval
PASS TestGatewaySprintStartInstructionWaitsForApproval
```
exit: 0

### A-58
A sprint comment names the signed-in owner and assistant. A missing lease token remains visible.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintThreadNamesTheGatewaySpeaker
PASS TestSprintThreadNamesTheGatewaySpeaker
```
exit: 0

### A-59
An assistant cannot answer or delegate a decision for the person.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestGatewayCallerFailsPersonOnlyChecks
PASS TestGatewayCallerFailsPersonOnlyChecks
```
exit: 0

### A-60
A launched manager and its worker each have their own identity.
```console
$ session gotest github.com/qiangli/yoke/pkg/agentlaunch TestLaunchedAgentAndChildKeepOwnName
PASS TestLaunchedAgentAndChildKeepOwnName
```
exit: 0

### A-61
Approval covers only the command and effects the person reviewed.
```console
$ session gotest ./internal/agentos TestGatewayApprovalBindsTheExactArgv
PASS TestGatewayApprovalBindsTheExactArgv
```
exit: 0

### A-62
The command receives attribution only on a verified owner call.
```console
$ session gotest ./internal/agentos TestGatewayRecordOnlyOnSignedRunTool
PASS TestGatewayRecordOnlyOnSignedRunTool
```
exit: 0

### A-63
A local MCP server discards inherited attribution and runs local verbs without an owner record.
```console
$ session gotest ./internal/agentos TestLocalMCPRecordIsolation
PASS TestLocalMCPRecordIsolation
```
exit: 0

### A-64
A separate host grant stays out of the approved sprint child's effect cap.
```console
$ session gotest ./internal/agentos TestGatewayApprovedChildExcludesHostGrant
PASS TestGatewayApprovedChildExcludesHostGrant
```
exit: 0

### A-65
On Windows the gateway sends no extra descriptor or owner record, and todo and sprint records state plainly that they came through an assistant.
```console
$ session gotest ./internal/agentos TestGatewayRecordWindowsBranch
PASS TestGatewayRecordWindowsBranch
```
exit: 0

### A-66
A real outpost MCP server process records the signed-in owner and assistant on todo and sprint cards, while unverified callers record no owner.
```console
$ session gotest ./internal/agentos TestGatewayRecordRealOutpostServer
PASS TestGatewayRecordRealOutpostServer
```
exit: 0

### A-67
A server started through a symlink and a verb child started by the resolved executable path still match as the direct MCP parent.
```console
$ session gotest github.com/qiangli/yoke/pkg/bus TestDirectMCPParentSymlink
PASS TestDirectMCPParentSymlink
```
exit: 0

### A-68
Pull carries the admitted owner of a gateway event and the client label to one todo or sprint command for display only.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestGatewayPullRecord
PASS TestGatewayPullRecord
```
exit: 0

### A-69
Git reads on pull require a live connection. A merge request belongs in a sprint comment.
```console
$ session gotest ./internal/agentos TestGatewayPullGitAdvice
PASS TestGatewayPullGitAdvice
```
exit: 0

### A-70
A pull command keeps audit records out of the answer even when local audit logging is off.
```console
$ session gotest ./internal/agentos TestGatewayPullAuditOutput
PASS TestGatewayPullAuditOutput
```
exit: 0

### A-71
Handoff notes, board mail and chat shell shims follow BASHY_HOME unless an explicit directory overrides it. If you already set BASHY_HOME elsewhere, your old board mail and handoff notes remain in ~/.bashy/mb and ~/.bashy/handoff and are not moved automatically.
```console
$ session gotest github.com/qiangli/yoke/pkg/handoff TestTrialHome && session gotest github.com/qiangli/yoke/pkg/bus TestTrialHome && session gotest github.com/qiangli/yoke/pkg/principal TestTrialHome && session gotest github.com/qiangli/yoke/pkg/chat TestTrialHome
PASS TestTrialHome
PASS TestTrialHome
PASS TestTrialHome
PASS TestTrialHome
```
exit: 0

### A-72
An agent's answer is never recorded as the person's own: not a delegate's, not the assistant's on the person's words, not with the record supplied by the caller.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestPersonAnswerIsThePersonsOwn
PASS TestPersonAnswerIsThePersonsOwn
```
exit: 0

### A-73
A session started by an agent carries its own name or none, at a one-shot start, an interactive start and a team session start. Started with a name, it posts under that name and is not its starter at the starter's seat; started without one, it carries the one name of A-74 and nothing of its starter. The person's name passes unchanged.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestStartedSessionCarriesItsOwnNameOrNone && session gotest github.com/qiangli/yoke/pkg/chat TestStartedAgentSpeaksAndSitsAsItself
PASS TestStartedSessionCarriesItsOwnNameOrNone
PASS TestStartedAgentSpeaksAndSitsAsItself
```
exit: 0

### A-74
A session that an agent starts without a name is never taken for the person. It is the agent `unnamed-agent` to the caller resolvers, contacts, secrets, the knowledge base and the board, and nothing is held under that name: a seat, a contact rule (also one for every agent), a claim and a restricted value recorded for it stay closed, and rosters and contact rules refuse the name. A person who starts a tool without a name gets no name added.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestSessionStartedWithoutANameIsNeverThePerson && session gotest github.com/qiangli/yoke/pkg/chat TestPersonStartingABareToolIsUnchanged
PASS TestSessionStartedWithoutANameIsNeverThePerson
PASS TestPersonStartingABareToolIsUnchanged
```
exit: 0

### A-75
Every start builds the started session's names with the one function of A-73: a sprint worker, its successor after a takeover, a gateway worker and a background run carry their own name or the one name of A-74, and nothing of their starter in `BASHY_AGENT`, `BASHY_AGENT_ID`, `WEAVE_AGENT`, `WEAVE_CONDUCTOR`, `BASHY_PRINCIPAL`, the instance or the session claim.
```console
$ session gotest github.com/qiangli/yoke/pkg/agentlaunch TestStartedSessionNameAtEveryStart && session gotest github.com/qiangli/yoke/pkg/weave TestWeaveChildEnvDropsLauncherBashyAgentWithoutWorkerIdentity && session gotest github.com/qiangli/yoke/pkg/cligw TestEveryOtherStartDropsTheStarterName && session gotest github.com/qiangli/yoke/pkg/sdlc TestBackgroundStartDropsTheStarterName
PASS TestStartedSessionNameAtEveryStart
PASS TestWeaveChildEnvDropsLauncherBashyAgentWithoutWorkerIdentity
PASS TestEveryOtherStartDropsTheStarterName
PASS TestBackgroundStartDropsTheStarterName
```
exit: 0

### A-76
The contact scope applies to a caller that is an agent by any signal: `BASHY_AGENT`, another name variable, an agent `BASHY_PRINCIPAL`, an instance or a detected harness. Such a caller reaches only the contacts a rule opens to it and cannot run the owner commands. A person at their own terminal, with no agent signal, stays unrestricted.
```console
$ session gotest github.com/qiangli/yoke/pkg/contacts/book TestScopeAgentIsNamedByAnyAgentSignal && session gotest github.com/qiangli/yoke/pkg/contacts TestContactBook
PASS TestScopeAgentIsNamedByAnyAgentSignal
PASS TestContactBook
```
exit: 0

### A-77
Nothing is taken or read under the one name of A-74: sprint take and story claim refuse it as an owner, the lease token saved under it is not read by a name match, and the inbox is not read under it, also when the name is registered as an agent or given by hand. `agent add` refuses it as a name, a nickname or an alias, typed or imported. Each refusal says how to start the session with a name of its own.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestNothingIsTakenUnderTheNameOfASessionStartedWithoutOne && session gotest github.com/qiangli/yoke/pkg/inboxcmd TestInboxIsNotReadUnderTheNameOfASessionStartedWithoutOne && session gotest github.com/qiangli/yoke/pkg/fleet TestAgentAddRefusesTheNameOfASessionStartedWithoutOne
PASS TestNothingIsTakenUnderTheNameOfASessionStartedWithoutOne
PASS TestInboxIsNotReadUnderTheNameOfASessionStartedWithoutOne
PASS TestAgentAddRefusesTheNameOfASessionStartedWithoutOne
```
exit: 0

### A-78
A session started through chat (a one-shot, an interactive session, a team or standing session) has an episode of its own in `BASHY_EPISODE` and its starter's in `BASHY_PARENT_EPISODE`, as a sprint worker has. It is not its starter to a holder comparison that accepts an equal episode, also when it is started under its starter's own name. Only a session that is opened again keeps its episode whoever starts it: a session with an instance has the episode of that instance, and a standing session restored under its name has the episode of that name. Every other start gets a fresh episode: a one-shot and a team session are never resumed, so two of them under one name are two holders, whoever starts them. Whatever the start, an episode that would equal the starter's is replaced by a fresh one.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestStartedSessionHasItsOwnEpisode && session gotest github.com/qiangli/yoke/pkg/chat TestResumedSessionKeepsItsOwnEpisode && session gotest github.com/qiangli/yoke/pkg/chat TestSessionsOfOneNameAreSeparateHolders && session gotest github.com/qiangli/yoke/pkg/chat TestSessionStartedUnderItsStartersNameIsNotItsStarter && session gotest github.com/qiangli/yoke/pkg/policy/coord TestStartedEnvGivesAnEpisodeOfItsOwn && session gotest github.com/qiangli/yoke/pkg/policy/coord TestStartedEnvNeverGivesTheStartersEpisode
PASS TestStartedSessionHasItsOwnEpisode
PASS TestResumedSessionKeepsItsOwnEpisode
PASS TestSessionsOfOneNameAreSeparateHolders
PASS TestSessionStartedUnderItsStartersNameIsNotItsStarter
PASS TestStartedEnvGivesAnEpisodeOfItsOwn
PASS TestStartedEnvNeverGivesTheStartersEpisode
```
exit: 0
