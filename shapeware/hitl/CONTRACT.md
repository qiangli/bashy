# HITL Contract (`CONTRACT.md`)

Behavioural specification for the `hitl` surface: how an agent puts a typed "needs you" request to its human, how a delegate the human designated answers inside its scope on the human's behalf, and how the human answers, overrides and revokes. The surface is `bashy approve`, the one queue of decisions waiting for a human; the pinned bashy reference is the commit in [SKILL.md](SKILL.md). A-01 to A-06 lift the approval behaviour that existed before this surface was extended; A-07 onward cover the extension. What a command line cannot show is pinned by cited go tests (A-33 to A-54) and listed in the known issues of SKILL.md.

## How assertions are judged

- Run the assertions in order, in one disposable work directory outside any repository, with one fresh HOME and TMPDIR per run. Later assertions read what earlier ones wrote: the approval raised in A-02, the requests raised in A-07, A-15, A-16 and A-30, and the delegation set in A-14.
- Every command is `session KIND approve ARGS`. `session` runs the built `bashy approve ARGS` as the caller `KIND` names and sets only this:

  | KIND | What it sets |
  |---|---|
  | `human` | `BASHY_PRINCIPAL=tester`, no agent marker: the human the requests are for |
  | `stranger` | `BASHY_PRINCIPAL=mallory`, no agent marker: another person on the host |
  | `agent:NAME` | `BASHY_PRINCIPAL=tester BASHY_AGENT=NAME`: an agent session running for tester |

  Nothing else in the environment marks an agent. The agents are `mgr-741` (a sprint manager raising requests), `steward-agent` (the delegate tester designates in A-14) and `intruder` (an agent nobody designated).
- `session gotest PKG NAME` runs one pinned go test and prints exactly `PASS NAME` or `FAIL NAME` (A-33 to A-62). Each `PKG` is a package of the yoke module the implementation pins.
- Output is compared as plain text, standard output then standard error, except where the assertion asks for `--json`: JSON output is compared structurally, and an object holding `"...": "..."` is open (other keys may be present). `...` in text matches any text. `{ID}` binds on its first match (A-02) and is the same value afterwards.

## Output rules

- **Envelope.** Every JSON document `approve` prints carries `"schema_version": "bashy-approve-v1"`. A request view always has `id`, `state`, `token`, `source`, `requester`, `created` and `expires`; a needs request adds `need`, `need_state` and, when offered, `options`; a decided one adds `decision`. Request views are open objects; only the keys an assertion names are judged. The two list envelopes (A-09, A-20) are closed objects: exactly `schema_version` and `approvals`, with the `approvals` array compared element by element, so the number of requests listed is judged.
- **Request ids.** A request is named by its id (32 hexadecimal digits), by a unique prefix of it, or, for a needs request, by `key:K`, where `K` is the `--key` it was raised with. Answer lines print the first eight digits of the id.
- **Answer line.** Deciding a needs request prints `VERDICT ID8`, then ` option OPTION` when an option was chosen, then ` (by AGENT on behalf of HUMAN)` for a delegate's answer, or ` (overrides VERDICT by WHO via VIA)` for an override (A-19, A-22, A-25). `wait` prints the same line (A-27). An approval raised with an argv prints its resume flag `--confirm=TOKEN:yes|no` instead (A-04, A-06).
- **Errors.** A refusal or an invalid request prints one line on standard error and exits 1. The refusal texts are fixed: `ask: this approval has already been decided` (a second answer), `approve: only the human this request is for, or their delegate inside its scope, may answer it` (a caller who may not answer; an agent's refusal adds ` (AGENT is not HUMAN's delegate for this request)` and names the agent holding the person's assistant seat, the only agent that answers with `--on-instruction` when the person asked it in their words (`bashy team show` names it); a request with a deploy, security, credentials, money, delete or access risk tag stays the person's), `approve: only the human may designate or revoke a delegate` (an agent's refusal names `--on-instruction`; a delegation set that way lasts at most 24 hours and never widens a risk tag), and `approve: only the human may override a decision`. A delegation to a name that is not one agent's is refused with `approve: a delegation must name one agent: "unattributed" names nobody (bashy approve delegate --to NAME)` (A-76).
- **Human-read text.** `list` and `show` without `--json` are for people; this contract judges `show` where its lines are fixed and `list` only through `--json`.

## Definitions (input)

- A **needs request** is raised with `approve request --kind KIND --title TITLE` and no argv. `KIND` is exactly one of `decision`, `approval`, `action`, `info`, `triage`, `upgrade`, `install`, `build`; any other word is refused (A-11). It may carry options `--option ID[:LABEL]` (repeatable), `--recommend ID` (must be one of the options), refs `--ref REF` (repeatable), `--deadline` (an RFC 3339 time or a duration from now), `--urgency` (exactly one of `low`, `normal`, `urgent`; default `normal`), risk tags `--risk TAG` (repeatable), `--sprint N` and `--key K`. The input is the command line alone; A-07 raises a request with every field.
- The **human** of a request is the principal of the process that raised it (here `tester`). The **requester** is the agent that raised it (`need.from`), when an agent did.
- The **non-delegable set** is exactly {`deploy`, `security`, `credentials`, `money`, `delete`, `access`}. Tags are compared after trimming and lower-casing, and are stored that way. A tag is non-delegable when it is in this set and the delegation does not list it under `--allow-risk`; any other tag is delegable. Boundary pair: `Security` (stored `security`) keeps A-16 with the human, while a request with no risk tag in the delegation's kinds and sprint goes to the delegate (A-15).
- A **delegation** is one record per human: `approve delegate --to NAME [--kind K]... [--sprint N]... [--allow-risk TAG]... [--ttl D]`. Empty kinds or sprints mean all. It is **active** until revoked or past its ttl. `NAME` names one agent: a name that stands for every session nobody can name (`unattributed`) is refused, and a record that carries it is no delegation (A-76 to A-79).
- A request is **in scope** of a delegation when its kind is in the delegation's kinds, its sprint is in the delegation's sprints, and none of its risk tags is non-delegable.
- **Routes and states.** At raise time a request in scope of the active delegation is routed `delegate` (state `delegated`); any other is routed `human` (state `open`). A delegated request whose deadline passed, or whose delegation was revoked, expired, given to another agent or narrowed so the request is out of scope, is `escalated`; an open one past its deadline is `overdue`. A decided request is `answered-by-delegate` or `answered-by-human`.

## Service rules

- **One queue.** A needs request is an approval: same store, same ids, same first-decider-wins decision, same room timeline events. Raising again with the same key while the first is undecided returns the first (A-08, A-09).
- **Who may answer.** The human may answer any of their requests. On the board the human is a signed-in owner or the owner's own paired phone that may open the board (owner decision 2026-12-27; the pairing is checked on every request, each answer records the phone, and removing the phone ends the right at once): not the unauthenticated loopback default, not a phone paired for someone else, not a cloud caller without a signed owner relationship. An agent may answer only as the active delegate, only a request routed to it and still in its scope (A-17, A-18, A-19, A-31). An agent answers on the person's own words (`--on-instruction`) only when it holds the person's assistant seat, and never a request it raised itself; a request with a non-delegable risk tag stays the person's to allow, while the seated assistant may record the person's deny (A-55 to A-61). Another person may not (A-23). From another host the person answers as the seat `person:NAME@HOST`; a person known by email answers only as that whole email, never by its first part, another domain or a seat whose proven account is someone else (A-69). The board answers as the signed-in host owner, never as the unauthenticated loopback default (A-36, A-37, A-38).
- **A delegation names one agent.** The person designates an agent by a name of its own. A name that stands for every session nobody can name (`unattributed`) is refused and nothing is written (A-76, A-77). A record that carries it, from before this rule, covers nobody: no request is routed to it and nobody answers as its delegate (A-78, A-79). A session nobody can name is refused with the way it takes a name, never with a delegation to itself; an agent with a name is still told the delegation that would let it answer (A-80).
- **The person's own answer.** A decided needs request says when the person it is for gave the answer themselves: `decision.person` names them and the way, exactly one of `terminal` (the command line), `page` (the board, the owner's paired phone, or a confirmation over the owner channel), `remote` (another host) and `paired-chat`. Only the answer path writes it, after it checked the person; whatever a caller supplies is dropped. An answer given for the person never carries it: not a delegate's, not the assistant's on the person's words, not a pass of bashy's own, not a precedent. An answer that arrives any other way is recorded without it. `answered_in_person` in the request view is true only when that record is whole, names the request's person and the answer fell inside the time the request was open. Whoever needs the person's own word reads `answered_in_person`, never `decision.via`, `decision.by` or `need_state`, which also describe answers given for the person (A-28, A-88, A-89). A door that only the person's own yes opens names the ways it accepts: the owner's yes to a team order (chain-of-command A-195, A-202) and the owner's yes to supervise an item count only when `answered_in_person` holds and the way is `page` or `terminal`. An answer on another way stays recorded as it is and opens neither (A-90). The record says which way checked the person; it adds nothing to that way's own check (KI-3 in SKILL.md stays as it is for the command line).
- **On behalf.** A delegate's answer is recorded as made by the delegate on the human's behalf (`decision.by`, `decision.on_behalf_of`, `decision.via` `delegate`) and listed by `approve list --all --on-behalf` (A-19, A-20).
- **Human only.** Only the human designates, revokes (A-13) or overrides (A-21). An override replaces the standing decision and keeps the one it replaced in `prior_decisions` (A-22, A-28). Revoking takes effect at once: what was delegated escalates to the human and the former delegate is refused (A-31, A-33).
- **The human is alerted.** Every undecided request in state `open`, `overdue` or `escalated` is listed on the sprint board web UI as Needs you, with its options and recommendation (A-36) and, for its sprint, on `bashy sprint show` (A-39). A delegated request is not.
- **A report is silent.** A report is a request that needs no decision from a person — a triage routing request, or the automatic error intake's notice (its tier set) — with no options, no declared fields and no risk tag. A report is never listed, counted or announced to anyone: not the owner, not the steward, not a delegate (A-70, A-71). It never climbs the chain to the owner (A-72), it reaps itself after seven days so the queue does not fill (A-73), and it is left out of the default `bashy approve list`, shown only with `--reports` (A-74). It is found in the feedback/todo list and triaged from there. A request that has an option, a field or a risk tag, or whose kind asks a question, is not a report: it reaches the owner as before (A-75). When it is unsure whether a request has something to decide, it reaches the owner.
- **Told with one box; planned in a session.** The board's overview tells the human with one summary, not a list: how many items wait, the worst severity (`red`, `amber`, `grey`, or `none`) and one short line (A-40). The same record comes from `bashy sprint agenda` (A-43). The list of requests, with its options and answer buttons, is shown in the planning panel the box opens, beside the backlog and a conversation with the host's steward when one is live (A-41). The existing answer path is unchanged there (A-36, A-37, A-38). A message in that conversation never decides a request: only an answer does (A-42).
- **The requester resumes.** `approve wait` returns the decision as soon as one stands (A-27), and the requester agent is notified of the answer (A-35). The requester is recorded by a name the answer can reach: an agent session that only its tool names (an attended vendor session, or one the front door could not attribute) is recorded by its registered session name, the one `bashy chat sessions` lists for it; a stamped agent or pool seat keeps its own name (A-44, A-45, A-46). Every answer writes on the request what was delivered to the requester, and `approve show` prints it: when the inbox notice cannot be delivered, the cause and the command that reaches the requester are recorded and the answer still succeeds (A-47, A-48). A request answered by its own requester delivers nothing (A-49).
- **The requester's session continues.** When the requester has a live steerable session, the answer puts ONE line into it, built by bashy from fixed words: `bashy approve: request ID answered VERDICT[, option OPTION]; details: bashy approve show ID`. `ID` is the full request id, `VERDICT` is `allow` or `deny`, and `OPTION` is the chosen option id only when it is a plain token (letters, digits, `.`, `_`, `-`, at most 32). No title, prompt, option label, reason or answerer's text ever enters the line (A-50, A-51). A session that is not steerable keeps the inbox notice only (A-52). A session showing a trust, sign-in or approval prompt is not steered, the refusal of `chat steer` (A-53). A deny is delivered as an allow is (A-54). The steer, or why none was made, is recorded on the request.
- **Approvals with an argv** behave as before this surface: resume flags, no option, no on-behalf check (A-01 to A-06).

### A-01
An empty queue says so.
```console
$ session human approve list
nothing pending
```
exit: 0

### A-02
An approval for an argv is raised and its id printed.
```console
$ session agent:mgr-741 approve request -- rm -rf build
{ID}
```
exit: 0

### A-03
`show` names the argv and that it is pending.
```console
$ session human approve show {ID}
id:        {ID}
state:     pending
source:    confirm
token:     ...
argv:      rm -rf build
requester: ...
prompt:    approval requested for rm -rf build
```
exit: 0

### A-04
Allowing an argv approval prints its resume flag, then what was decided.
```console
$ session human approve allow {ID}
--confirm=...:yes
allow ... (token ...)
```
exit: 0

### A-05
A second answer is refused: the first decider wins.
```console
$ session human approve allow {ID}
ask: this approval has already been decided
```
exit: 1

### A-06
`wait` on a decided approval returns its resume flag at once.
```console
$ session agent:mgr-741 approve wait {ID}
--confirm=...:yes
```
exit: 0

### A-07
A sprint manager raises a typed needs request with every field: the hotfix decision, non-delegable because of its `deploy` tag.
```console
$ session agent:mgr-741 approve request --kind decision --title "Ship the check-in hotfix?" --option "ship:Ship now" --option hold --recommend ship --ref sprint:741 --ref story:2e4900ff3135 --deadline 4h --urgency urgent --risk deploy --sprint 741 --key hotfix --json
{"schema_version":"bashy-approve-v1","state":"pending","source":"needs","sprint":"741","need":{"kind":"decision","title":"Ship the check-in hotfix?","recommend":"ship","refs":["sprint:741","story:2e4900ff3135"],"urgency":"urgent","risk":["deploy"],"key":"hotfix","human":"tester","from":"mgr-741","route":"human","...":"..."},"options":[{"id":"ship","name":"Ship now"},{"id":"hold"}],"need_state":"open","...":"..."}
```
exit: 0

### A-08
Raising the same key again returns the open request instead of a second one.
```console
$ session agent:mgr-741 approve request --kind decision --title "Ship the check-in hotfix?" --key hotfix
...
```
exit: 0

### A-09
The queue holds one pending request: the hotfix decision.
```console
$ session human approve list --json
{"schema_version":"bashy-approve-v1","approvals":[{"need":{"key":"hotfix","...":"..."},"need_state":"open","...":"..."}]}
```
exit: 0

### A-10
`show` gives the human the question, the options with the recommendation, the refs and the risk.
```console
$ session human approve show key:hotfix
id:        ...
state:     pending
source:    needs
token:     ...
argv:      needs decision Ship the check-in hotfix?
sprint:    741
kind:      decision
title:     Ship the check-in hotfix?
need:      open (route human)
option:    ship Ship now (recommended)
option:    hold
ref:       sprint:741
ref:       story:2e4900ff3135
risk:      deploy
deadline:  ...
human:     tester
requester: ...
request:   ...
prompt:    Ship the check-in hotfix?
```
exit: 0

### A-11
A kind outside the closed set is refused.
```console
$ session agent:mgr-741 approve request --kind vote --title x
approve: --kind must be one of decision, approval, action, info, triage, upgrade, install, build, got "vote"
```
exit: 1

### A-12
With no delegation every request comes to the human.
```console
$ session human approve delegate
no delegate: every needs request comes to you
```
exit: 0

### A-13
An agent cannot designate a delegate, itself included.
```console
$ session agent:steward-agent approve delegate --to steward-agent
approve: only the human may designate or revoke a delegate — if the person asked you to set it, rerun with --on-instruction "<their words>" (recorded with their words, for at most 24 hours, never widening a risk tag)
```
exit: 1

### A-14
The human designates `steward-agent` for decisions and information on sprint 741.
```console
$ session human approve delegate --to steward-agent --kind decision,info --sprint 741
active to=steward-agent kinds=decision,info sprints=741 allow-risk=none
```
exit: 0

### A-15
A request in the delegation's scope is routed to the delegate.
```console
$ session agent:mgr-741 approve request --kind decision --title "Review the lifted specs" --option accept --option rework --sprint 741 --key review --json
{"schema_version":"bashy-approve-v1","need":{"route":"delegate","delegate":"steward-agent","human":"tester","...":"..."},"need_state":"delegated","...":"..."}
```
exit: 0

### A-16
A request with a non-delegable tag, in any case, stays with the human even inside the delegation's sprint.
```console
$ session agent:mgr-741 approve request --kind approval --title "Push the security hotfix" --risk Security --sprint 741 --key sec --json
{"schema_version":"bashy-approve-v1","need":{"route":"human","risk":["security"],"...":"..."},"need_state":"open","...":"..."}
```
exit: 0

### A-17
An agent nobody designated cannot answer.
```console
$ session agent:intruder approve allow key:review --option accept
approve: only the human this request is for, or their delegate inside its scope, may answer it (intruder is not tester's delegate for this request) — if tester asked for it, the agent holding tester's assistant seat answers it with --on-instruction "<their words>" (see bashy team show), or tester does
```
exit: 1

### A-18
The delegate cannot answer a request outside its scope.
```console
$ session agent:steward-agent approve allow key:sec
approve: only the human this request is for, or their delegate inside its scope, may answer it (steward-agent is not tester's delegate for this request) — if tester asked for it, the agent holding tester's assistant seat answers it with --on-instruction "<their words>" (see bashy team show), or tester does
```
exit: 1

### A-19
The delegate answers an in-scope request on the human's behalf.
```console
$ session agent:steward-agent approve allow key:review --option accept --reason "examples pass"
allow ... option accept (by steward-agent on behalf of tester)
```
exit: 0

### A-20
The human lists what was decided on their behalf.
```console
$ session human approve list --all --on-behalf --json
{"schema_version":"bashy-approve-v1","approvals":[{"need":{"key":"review","...":"..."},"decision":{"verdict":"allow","by":"steward-agent","via":"delegate","option_id":"accept","reason":"examples pass","on_behalf_of":"tester","...":"..."},"need_state":"answered-by-delegate","...":"..."}]}
```
exit: 0

### A-21
The delegate cannot override, not even its own decision.
```console
$ session agent:steward-agent approve deny key:review --override
approve: only the human may override a decision
```
exit: 1

### A-22
The human overrides the delegate's decision.
```console
$ session human approve allow key:review --option rework --override --reason "needs examples"
allow ... option rework (overrides allow by steward-agent via delegate)
```
exit: 0

### A-23
Another person cannot answer the human's request.
```console
$ session stranger approve allow key:sec
approve: only the human this request is for, or their delegate inside its scope, may answer it
```
exit: 1

### A-24
The human answers the non-delegable approval.
```console
$ session human approve allow key:sec --reason reviewed
allow ...
```
exit: 0

### A-25
An option the request does not offer is refused, and the request stays open.
```console
$ session human approve allow key:hotfix --option nope
approve: option "nope" is not one of this request's options
```
exit: 1

### A-26
The human chooses the recommended option.
```console
$ session human approve allow key:hotfix --option ship
allow ... option ship
```
exit: 0

### A-27
The waiting manager resumes with the standing decision.
```console
$ session agent:mgr-741 approve wait key:review
allow ... option rework (overrides allow by steward-agent via delegate)
```
exit: 0

### A-28
The record keeps the delegate's decision that the human overrode, and says that the human gave the standing answer themselves.
```console
$ session human approve show key:review --json
{"schema_version":"bashy-approve-v1","decision":{"verdict":"allow","by":"tester","via":"human","option_id":"rework","overrides":"allow by steward-agent via delegate","person":{"name":"tester","way":"terminal"},"...":"..."},"prior_decisions":[{"verdict":"allow","by":"steward-agent","via":"delegate","option_id":"accept","on_behalf_of":"tester","...":"..."}],"need_state":"answered-by-human","answered_in_person":true,"...":"..."}
```
exit: 0

### A-29
The human revokes the delegation.
```console
$ session human approve delegate --revoke
revoked to=steward-agent kinds=decision,info sprints=741 allow-risk=none
```
exit: 0

### A-30
After the revoke a request that was in scope goes to the human.
```console
$ session agent:mgr-741 approve request --kind info --title "Revoked: nothing is delegated" --sprint 741 --key fyi --json
{"schema_version":"bashy-approve-v1","need":{"route":"human","...":"..."},"need_state":"open","...":"..."}
```
exit: 0

### A-31
The former delegate is refused.
```console
$ session agent:steward-agent approve allow key:fyi
approve: only the human this request is for, or their delegate inside its scope, may answer it (steward-agent is not tester's delegate for this request) — if tester asked for it, the agent holding tester's assistant seat answers it with --on-instruction "<their words>" (see bashy team show), or tester does
```
exit: 1

### A-32
The human acknowledges the information request.
```console
$ session human approve allow key:fyi
allow ...
```
exit: 0

### A-33
A request delegated before a revoke escalates to the human at once.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestNeedRevokeEscalatesAtOnce
PASS TestNeedRevokeEscalatesAtOnce
```
exit: 0

### A-34
A delegated request past its deadline escalates to the human.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestNeedDeadlineEscalatesDelegated
PASS TestNeedDeadlineEscalatesDelegated
```
exit: 0

### A-35
The requester agent is notified of the answer.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestNeedAnswerWakesRequester
PASS TestNeedAnswerWakesRequester
```
exit: 0

### A-36
The sprint board lists the requests waiting on the human and refuses an answer from the unauthenticated loopback default.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestBoardOverviewCarriesNeedsYou
PASS TestBoardOverviewCarriesNeedsYou
```
exit: 0

### A-37
The signed-in owner answers on the board; a second answer conflicts and the request leaves the alert.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestBoardAnswerSignedInOwner
PASS TestBoardAnswerSignedInOwner
```
exit: 0

### A-38
A cloud caller without a signed owner relationship cannot answer on the board.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestBoardAnswerRefusesUnsignedCloudCaller
PASS TestBoardAnswerRefusesUnsignedCloudCaller
```
exit: 0

### A-39
`bashy sprint show` lists the sprint's open requests.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestRenderSprintNeedsListsOpenRequests
PASS TestRenderSprintNeedsListsOpenRequests
```
exit: 0

### A-40
The board overview carries one summary of what waits on the human: a count, the worst severity and one line.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestBoardOverviewCarriesNeedsSummary
PASS TestBoardOverviewCarriesNeedsSummary
```
exit: 0

### A-41
The board page shows one Needs-you box on the overview; the list of requests is inside the planning panel the box opens.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestBoardPageHasOneNeedsBoxAndPlanningPanel
PASS TestBoardPageHasOneNeedsBoxAndPlanningPanel
```
exit: 0

### A-42
A message sent in the planning conversation leaves the request undecided; the signed-in owner's answer then decides it once.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestBoardPlanningMessageDecidesNothing
PASS TestBoardPlanningMessageDecidesNothing
```
exit: 0

### A-43
`bashy sprint agenda` gives the same summary on the command line: three waiting items of different severity read as count 3, severity red, and the red item's line.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestAgendaOneOfEachSeverity
PASS TestAgendaOneOfEachSeverity
```
exit: 0

### A-44
An attended vendor session that only its tool names (request `a19935e8`: tool `codex`, session `codex-048a683b`) is recorded as requester by its registered session name; the session's log-only instance row is not used.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestNeedRequesterIsTheSessionsRegisteredName
PASS TestNeedRequesterIsTheSessionsRegisteredName
```
exit: 0

### A-45
A session the front door recorded by its harness or as unattributed (request `a317c30c`) is recorded by its registered session name.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestNeedHarnessRecordedRequesterIsTheSessionsName
PASS TestNeedHarnessRecordedRequesterIsTheSessionsName
```
exit: 0

### A-46
A stamped agent or pool seat records the same requester name as before, even inside another session.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestNeedStampedRequesterNameUnchanged
PASS TestNeedStampedRequesterNameUnchanged
```
exit: 0

### A-47
An answer whose inbox notice cannot be delivered succeeds, and the request records the cause and the command that reaches the requester; `approve show` prints them.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestNeedUndeliverableNoticeIsRecorded
PASS TestNeedUndeliverableNoticeIsRecorded
```
exit: 0

### A-48
A requester that has gone yields the same record, not an error to the person answering.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestNeedGoneRequesterIsRecordedNotRefused
PASS TestNeedGoneRequesterIsRecordedNotRefused
```
exit: 0

### A-49
A request answered by its own requester sends no notice and no steer.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestNeedSelfAnswerDeliversNothing
PASS TestNeedSelfAnswerDeliversNothing
```
exit: 0

### A-50
An answered request puts one fixed-format line into the requester's live steerable session and records the delivery (stand-in session, end to end through the answer).
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestNeedAnswerSteersRequesterSession
PASS TestNeedAnswerSteersRequesterSession
```
exit: 0

### A-51
The steer line carries no free text: title, prompt, option labels, an unsafe option id and the answerer's name never appear in it.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestNeedSteerLineCarriesNoFreeText
PASS TestNeedSteerLineCarriesNoFreeText
```
exit: 0

### A-52
A requester whose session is not steerable keeps the inbox notice only, and the request records why no steer was made.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestNeedNonSteerableSessionKeepsInboxNotice
PASS TestNeedNonSteerableSessionKeepsInboxNotice
```
exit: 0

### A-53
A session showing a trust, sign-in or approval prompt is not steered; the inbox notice still goes and the refusal is recorded.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestNeedSteerRefusedAtVisiblePrompt
PASS TestNeedSteerRefusedAtVisiblePrompt
```
exit: 0

### A-54
A deny is delivered to the session the same way as an allow.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestNeedDenyIsSteeredLikeAllow
PASS TestNeedDenyIsSteeredLikeAllow
```
exit: 0

### A-55
An agent that does not hold the person's assistant seat is refused on the person's words, and the refusal names the seat and `bashy team show`.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestInstructionRefusedWithoutAssistantSeat
PASS TestInstructionRefusedWithoutAssistantSeat
```
exit: 0

### A-56
The seated assistant does not answer a request it raised itself, even on the person's words.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestInstructionRefusedOnAssistantsOwnRequest
PASS TestInstructionRefusedOnAssistantsOwnRequest
```
exit: 0

### A-57
With the assistant seat empty, no agent answers on the person's words.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestInstructionRefusedWhenAssistantSeatEmpty
PASS TestInstructionRefusedWhenAssistantSeatEmpty
```
exit: 0

### A-58
The seated assistant answers an untagged request on the person's words; the decision records the assistant, the person and the words, and the person still overrides it.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestInstructedAgentAnswersUntaggedNeed
PASS TestInstructedAgentAnswersUntaggedNeed
```
exit: 0

### A-59
The seated assistant records the person's deny of a risk-tagged request on their words.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestInstructionDeniesRiskTaggedNeed
PASS TestInstructionDeniesRiskTaggedNeed
```
exit: 0

### A-60
The seated assistant's allow of a risk-tagged request on the person's words is refused, naming the tag.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestInstructionNeverAnswersRiskTaggedNeed
PASS TestInstructionNeverAnswersRiskTaggedNeed
```
exit: 0

### A-61
A requester answering its own request on the person's words is refused and nothing is delivered.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestNeedSelfAnswerDeliversNothing
PASS TestNeedSelfAnswerDeliversNothing
```
exit: 0

### A-62
The person seats their assistant from their own vendor session on their words, unchanged by the seat rule.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestAssistantTakeoverFromOwnVendorSession
PASS TestAssistantTakeoverFromOwnVendorSession
```
exit: 0

### A-63
Signing in from the board reopens planning on the same mount. The owner can allow or deny requests with or without a reason. Steward sign-in keeps its own destination.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestNeedsLoginReturn
PASS TestNeedsLoginReturn
```
exit: 0

### A-64
A second outpost requires its own sign-in and decisions stay on their originating console.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestNeedsTwoOutposts
PASS TestNeedsTwoOutposts
```
exit: 0

### A-65
Off-site and ambiguous return targets never leave the console.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestNeedsLoginRejectsExternal
PASS TestNeedsLoginRejectsExternal
```
exit: 0

### A-66
The owner's paired phone answers a request. A phone whose pairing ended or was removed, one paired for someone else, one that may not open the board, and a request from another site are refused and decide nothing. The right covers requests only: other owner-only actions stay refused on a phone.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestBoardAnswerRefusesPairedDevice && session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneAnswersRequests
PASS TestBoardAnswerRefusesPairedDevice
PASS TestPhoneAnswersRequests
```
exit: 0

### A-67
The board and approve records share outpost, question preview, full text and recorded reporting chain. Each decision command can be copied. Preserve the card’s default and recommendation, cost, effects and separate folded reports.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestNeedsContext
PASS TestNeedsContext
```
exit: 0

### A-68
Cross-site answer posts cannot decide a request.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestNeedsCrossSite
PASS TestNeedsCrossSite
```
exit: 0

### A-69
From another host, a person known by email answers only as that whole email, for allow and deny alike; a plain name keeps its rule.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestApplyRemoteNeedPersonByEmail
PASS TestApplyRemoteNeedPersonByEmail
```
exit: 0

### A-70
A report is never put to a person, whatever its text reads like; a report that carries a risk tag reaches the owner.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestReportIsSilentNotPutToAPerson
PASS TestReportIsSilentNotPutToAPerson
```
exit: 0

### A-71
A report announces to no one — not the owner, the steward or a delegate; a real decision to the same seat still does.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestReportDoesNotNotifyAnyone
PASS TestReportDoesNotNotifyAnyone
```
exit: 0

### A-72
A report never climbs the chain to the owner: with the seat empty it stays a silent item, decided by no one.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestReportDoesNotClimbToOwner
PASS TestReportDoesNotClimbToOwner
```
exit: 0

### A-73
A report reaps itself after seven days; a real question keeps the longer need lifetime.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestReportUsesShortTTL
PASS TestReportUsesShortTTL
```
exit: 0

### A-74
A report is left out of the default `approve list` and shown only with `--reports`; a decision is always listed.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestListHidesReportsByDefault
PASS TestListHidesReportsByDefault
```
exit: 0

### A-75
A real question still reaches the owner: a decision, an approval, an info an agent asks the person, and a risk-tagged report.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestRealQuestionReachesOwner
PASS TestRealQuestionReachesOwner
```
exit: 0

### A-76
A delegation names one agent: the person cannot designate a name that stands for every session nobody can name.
```console
$ session human approve delegate --to unattributed
approve: a delegation must name one agent: "unattributed" names nobody (bashy approve delegate --to NAME)
```
exit: 1

### A-77
The refusal delegated nothing.
```console
$ session human approve delegate
no delegate: every needs request comes to you
```
exit: 0

### A-78
The name is refused in every spelling, and an agent's own name is taken.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestDelegateNamesOneAgent
PASS TestDelegateNamesOneAgent
```
exit: 0

### A-79
A record set to that name before this rule covers nobody: no request is routed to it, and it answers neither a needs request nor an approval with an argv.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestDelegationToTheUnnamedCoversNobody
PASS TestDelegationToTheUnnamedCoversNobody
```
exit: 0

### A-80
A session nobody can name is refused with the way it takes a name, never with a delegation to itself; an agent with a name is still told the delegation that would let it answer.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestUnnamedAgentRefusalNamesAWorkingFix
PASS TestUnnamedAgentRefusalNamesAWorkingFix
```
exit: 0

### A-81
A confirmed needs answer verifies the canonical request digest (title, description, options with labels, asker, risks, deadline) and expiry atomically under the approval lock, refuses any mismatch or expiry, and records both the confirming person and the proposing assistant label without letting any agent answer on its own.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestDecideNeedDigestExpiryAndProposedBy
PASS TestDecideNeedDigestExpiryAndProposedBy
```
exit: 0

### A-82
The closed `today_answer` directive inspects a needs request or confirms one only over the transient owner channel, refuses forged task IDs, extra fields, or non-owner callers, and never lets a general gateway run or approve settle a needs request.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestTodayAnswerClosedChannel
PASS TestTodayAnswerClosedChannel
```
exit: 0

### A-83
An answer given at the command line in a person's name needs a terminal window or login above the command and no agent there. Without that it is refused, whatever variables are set, and the refusal names the page. The same holds for an override, a chat grant and a delegation.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestPersonAtTheCommandLineIsProven
PASS TestPersonAtTheCommandLineIsProven
```
exit: 0

### A-84
The ways that check the person themselves keep working without a terminal: the page, a remote answer, a paired chat, an editor's own dialog. So do a delegate, the assistant's seat on instruction, a timeout and a reviewer.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestCheckedWaysNeedNoTerminal
PASS TestCheckedWaysNeedNoTerminal
```
exit: 0

### A-85
A pass of bashy's own answers only the kind it was made for, and the record names the pass, never the person, as the one who decided.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestOwnPassAnswersUnderItsOwnName
PASS TestOwnPassAnswersUnderItsOwnName
```
exit: 0

### A-86
The store follows `BASHY_HOME`; without it nothing changes. `approve list` names in one line each folder used before (home and runtime directory) where requests are still open, with the command that shows them, and does not count silent reports; they are neither listed nor answered from here.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestStoreFollowsBashyHome
PASS TestStoreFollowsBashyHome
```
exit: 0

### A-87
The page service and a shell with the same `BASHY_HOME` see one list.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestBoardAndShellShareTheStoreOfBashyHome
PASS TestBoardAndShellShareTheStoreOfBashyHome
```
exit: 0

### A-88
A decided request says when its person answered it themselves and on which way. A caller cannot supply that record, an answer given for the person never carries it, a way outside the closed set is recorded without it, and it counts only for its own request, its own person and the time the request was open.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestPersonAnswerIsThePersonsOwn
PASS TestPersonAnswerIsThePersonsOwn
```
exit: 0

### A-89
A confirmation over the owner channel is recorded as the person's own answer on the page, with the assistant that proposed it beside it; looking at the request records nothing.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestTodayAnswerRecordsThePerson
PASS TestTodayAnswerRecordsThePerson
```
exit: 0

### A-90
The owner's yes to a team order and the owner's yes to supervise an item count only when the owner answered themselves on the page or at the terminal. An answer from another host or from a paired chat, and an answer without the record, stays recorded and opens neither.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestOwnerYesTakesPageAndTerminalOnly && session gotest github.com/qiangli/yoke/pkg/ask TestSupervisionTakesPageAndTerminalOnly
PASS TestOwnerYesTakesPageAndTerminalOnly
PASS TestSupervisionTakesPageAndTerminalOnly
```
exit: 0

### A-91
A request card takes a long reason in a text box that grows and keeps its words across updates. Discuss with the asker opens the 1:1 chat with a reference to the request in the message field, not sent; an asker that no longer runs is said so and its manager offered; back returns to the same card with the words still there. Nothing written in the chat answers the request.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestNeedsDiscuss
PASS TestNeedsDiscuss
```
exit: 0
