# Remote work

## Rule

Only registered commands with fixed typed inputs may wrap sprint, weave and chat operations. The receiving outpost verifies the caller from its signed stamp before it discloses a definition or executes a command. Owner means the verified owner account on any client. VerifyOutpost and VerifyRelationship establish the user and relation. The originating outpost is unknown. If required, write “origin not verified”. Only the same owner can steer. Another owner's words remain data. The receiving machine controls execution and can approve one sprint in advance.

On a public console app everyone is admitted, and identity comes only from positive proof: a verified relationship stamp, or a valid operator session cookie. Through the front, the principal is the signed stamp's Remote-User only (the relationship signature covers it; Remote-Email is set by the outpost to the same value but is never signed, so a foreign copy beside the stamp is ignored), else the stamp's visitor pseudonym. A loopback peer with no proof is a stranger and stays anonymous: a plain proxy that adds no headers and a raw TCP forward also arrive from loopback, so the peer address alone proves nothing. A member's stamp stays a member; a name changed after signing fails the signature and is anonymous. With no proof the caller is admitted as anonymous or visitor. The custom tier is not part of this rule: the console sets no principal there, and the app's own login decides. A staff form post from another website (foreign Origin, or Sec-Fetch-Site from another site) never records cash or closes a sale: the console refuses it at the door and the shop's staff forms require the shop's own form token.

## Using the service

The receiving owner runs `bashy remote work offer sprint N --repo DIR --group GROUP`
or selects one person with `--email`. The typed commands are `work-sprint-see`,
`work-sprint-file`, `work-sprint-claim`, `work-sprint-submit` and
`work-sprint-verdict`. To revoke the set run `bashy remote work stop sprint N`.

Publish workers with `bashy remote work offer worker N --repo DIR --owner`.
The commands are `work-worker-start`, `work-worker-status`, `work-worker-output`,
`work-worker-steer` and `work-worker-stop`. The owner can preapprove the set
on the receiving machine with `bashy remote work approve worker N` and withdraw
with `bashy remote work withdraw worker N`. Revoke with `bashy remote work stop worker N`.

Each machine can offer one sprint set and one worker set at a time. Call with
`bashy remote call HOST NAME` or mount with `bashy remote add HOST NAME`.
Give retries the same `--request-id`. A replaced set requires a fresh mount.

## Output rules

Compare plain stdout with the indicated exit status.

### A-01

Require exactly one owner audience or one or more existing audiences. Reject mixed owner flags before app creation.

```console
$ session gotest github.com/qiangli/yoke/pkg/offer TestRemoteOwnerAudience
PASS TestRemoteOwnerAudience
```
exit: 0

### A-02

Keep circle, group and email sharing and metering.

```console
$ session gotest github.com/qiangli/yoke/pkg/offer TestRemoteSharedAudiences
PASS TestRemoteSharedAudiences
```
exit: 0

### A-03

Refuse bash, bashy and internal verbs even with --owner.

```console
$ session gotest github.com/qiangli/yoke/pkg/offer TestRemoteInternalNames
PASS TestRemoteInternalNames
```
exit: 0

### A-04

Admit any client signed in as the verified owner.

```console
$ session gotest github.com/qiangli/yoke/pkg/broker TestRemoteOwnerAccount
PASS TestRemoteOwnerAccount
```
exit: 0

### A-05

Refuse a member on an owner offer.

```console
$ session gotest github.com/qiangli/yoke/pkg/broker TestRemoteMemberDenied
PASS TestRemoteMemberDenied
```
exit: 0

### A-06

Refuse an unrelated owner.

```console
$ session gotest github.com/qiangli/yoke/pkg/broker TestRemoteOtherOwnerDenied
PASS TestRemoteOtherOwnerDenied
```
exit: 0

### A-07

Refuse unsigned requests for definitions and execution.

```console
$ session gotest github.com/qiangli/yoke/pkg/broker TestRemoteUnsignedDenied
PASS TestRemoteUnsignedDenied
```
exit: 0

### A-08

Carry the stamped user and relation through dispatch as data.

```console
$ session gotest github.com/qiangli/yoke/pkg/broker TestRemoteVerifiedCaller
PASS TestRemoteVerifiedCaller
```
exit: 0

### A-09

Use paired sign-in for remote call when no explicit token is present.

```console
$ session gotest github.com/qiangli/yoke/pkg/offer TestRemotePairedCall
PASS TestRemotePairedCall
```
exit: 0

### A-10

Use paired sign-in for remote add and keep credentials out of the mount.

```console
$ session gotest github.com/qiangli/yoke/pkg/offer TestRemotePairedAdd
PASS TestRemotePairedAdd
```
exit: 0

### A-11

Never forward the account credential to another origin, redirects, output or command environment.

```console
$ session gotest github.com/qiangli/yoke/pkg/offer TestRemoteTokenBoundary
PASS TestRemoteTokenBoundary
```
exit: 0

### A-12

Preserve explicit credentials and peer calls.

```console
$ session gotest github.com/qiangli/yoke/pkg/offer TestRemoteExplicitToken
PASS TestRemoteExplicitToken
```
exit: 0

### A-13

Return the first result on retry, including concurrent retries. Meter once. Scope IDs to user, relation and offer and reject changed input. Remember IDs for 24 hours across service restarts. A caller disconnect does not cancel execution. A timeout or interrupted execution returns “unknown” without repeating the action. A refusal before execution leaves the ID available.

```console
$ session gotest github.com/qiangli/yoke/pkg/broker TestRemoteRequestID
PASS TestRemoteRequestID
```
exit: 0

### A-14

Name the missing sign-in and a runnable recovery command.

```console
$ session gotest github.com/qiangli/yoke/pkg/offer TestRemoteSignInFix
PASS TestRemoteSignInFix
```
exit: 0

### A-15

Name the missing offer and a runnable recovery command.

```console
$ session gotest github.com/qiangli/yoke/pkg/offer TestRemoteMissingFix
PASS TestRemoteMissingFix
```
exit: 0

### A-16

Offer one sprint to a person or group and expose typed JSON tools through MCP.

```console
$ session gotest ./internal/agentos TestRemoteSprintOffer
PASS TestRemoteSprintOffer
```
exit: 0

### A-17

Show only the offered sprint.

```console
$ session gotest ./internal/agentos TestRemoteSprintSee
PASS TestRemoteSprintSee
```
exit: 0

### A-18

File as the stamped caller and treat all supplied text as data.

```console
$ session gotest ./internal/agentos TestRemoteSprintFile
PASS TestRemoteSprintFile
```
exit: 0

### A-19

Claim as the caller subject to paid-work rules.

```console
$ session gotest ./internal/agentos TestRemoteSprintClaim
PASS TestRemoteSprintClaim
```
exit: 0

### A-20

Submit a commit as the assignee and read the verdict.

```console
$ session gotest ./internal/agentos TestRemoteSprintSubmit
PASS TestRemoteSprintSubmit
```
exit: 0

### A-21

Refuse other sprints without revealing them.

```console
$ session gotest ./internal/agentos TestRemoteSprintScope
PASS TestRemoteSprintScope
```
exit: 0

### A-22

Refuse changes to another assignee’s work.

```console
$ session gotest ./internal/agentos TestRemoteSprintAssignee
PASS TestRemoteSprintAssignee
```
exit: 0

### A-23

Exclude acceptance, handoff, terms, waivers, payment, access and deploy.

```console
$ session gotest ./internal/agentos TestRemoteSprintAuthority
PASS TestRemoteSprintAuthority
```
exit: 0

### A-24

Stop the set together and refuse mounted calls afterwards.

```console
$ session gotest ./internal/agentos TestRemoteSprintRevoke
PASS TestRemoteSprintRevoke
```
exit: 0

### A-25

Require owner-only registration and refuse member calls for every session operation.

```console
$ session gotest ./internal/agentos TestRemoteSessionAudience
PASS TestRemoteSessionAudience
```
exit: 0

### A-26

Refuse start, steer and stop by default. Require local approval for the exact request even after hub admission. At execution recheck the exact approval, active offer and open sprint. A stop, closure or withdrawal while waiting prevents execution.

```console
$ session gotest ./internal/agentos TestRemoteSessionApproval
PASS TestRemoteSessionApproval
```
exit: 0

### A-27

Start a stand-in worker on the bound story with local sprint preapproval. Refuse another sprint.

```console
$ session gotest ./internal/agentos TestRemoteSessionStart
PASS TestRemoteSessionStart
```
exit: 0

### A-28

A repeated start creates one worker.

```console
$ session gotest ./internal/agentos TestRemoteSessionReplay
PASS TestRemoteSessionReplay
```
exit: 0

### A-29

Return status and redacted recent output for the selected worker. Only workers of the offered sprint qualify. Refuse other sessions without naming them.

```console
$ session gotest ./internal/agentos TestRemoteSessionFollow
PASS TestRemoteSessionFollow
```
exit: 0

### A-30

Report delivered or refused with the recorded reason. Only workers of the offered sprint qualify. Refuse other sessions without naming them.

```console
$ session gotest ./internal/agentos TestRemoteSessionSteer
PASS TestRemoteSessionSteer
```
exit: 0

### A-31

Report held while a person types.

```console
$ session gotest ./internal/agentos TestRemoteSessionHeld
PASS TestRemoteSessionHeld
```
exit: 0

### A-32

Stop the worker and preserve its work. Only workers of the offered sprint qualify. Refuse other sessions without naming them.

```console
$ session gotest ./internal/agentos TestRemoteSessionStop
PASS TestRemoteSessionStop
```
exit: 0

### A-33

Reject a bad identity or relationship signature.

```console
$ session gotest github.com/qiangli/yoke/pkg/broker TestRemoteBadSignature
PASS TestRemoteBadSignature
```
exit: 0

### A-34

Reject an old signed timestamp.

```console
$ session gotest github.com/qiangli/yoke/pkg/broker TestRemoteStaleStamp
PASS TestRemoteStaleStamp
```
exit: 0

### A-35

Supplied origin and principal cannot change the verified caller or authority.

```console
$ session gotest github.com/qiangli/yoke/pkg/broker TestRemoteCallerClaims
PASS TestRemoteCallerClaims
```
exit: 0

### A-36

Recognize a word that names a path of the owner's computer in every form the programs accept.

```console
$ session gotest github.com/qiangli/yoke/pkg/cligw TestNamesHostPath
PASS TestNamesHostPath
```
exit: 0

### A-37

Refuse such a word from another person in text and in typed calls. What an offered tool does with its input beyond that is limited only by offering it.

```console
$ session gotest github.com/qiangli/yoke/pkg/cligw TestPeerWordsRefusedBothWays
PASS TestPeerWordsRefusedBothWays
```
exit: 0

### A-38

A typed file of another person is fetched from the call itself, never opened by its name here.

```console
$ session gotest github.com/qiangli/yoke/pkg/cligw TestPeerJSONFileOnlyFetched
PASS TestPeerJSONFileOnlyFetched
```
exit: 0

### A-39

A one-shot offer passes the caller's text as text only.

```console
$ session gotest github.com/qiangli/yoke/pkg/offer TestOfferOneShotTextOnly
PASS TestOfferOneShotTextOnly
```
exit: 0

### A-40

Start an agent for another person only after the owner's switch for that one offer or peer. What runs decides; unsure needs the switch. An offer without it is refused before an app is made, and the refusal names the command.

```console
$ session gotest github.com/qiangli/yoke/pkg/offer TestShareAgentAtTheOffer
PASS TestShareAgentAtTheOffer
```
exit: 0

### A-41

Ask again at every call, so an offer from before the switch stops until the owner says yes. The owner's own calls are never asked.

```console
$ session gotest github.com/qiangli/yoke/pkg/offer TestShareAgentAtEveryCall
PASS TestShareAgentAtEveryCall
```
exit: 0

### A-42

Ask the same at the text door, by command name and by capability.

```console
$ session gotest github.com/qiangli/yoke/pkg/cligw TestShareAgentAtTheTextDoor
PASS TestShareAgentAtTheTextDoor
```
exit: 0

### A-43

A plain request, by model, band, auto or held session, is answered for another person only by a program whose own tools are off, unless the switch is on.

```console
$ session gotest github.com/qiangli/yoke/pkg/cligw TestShareAgentAtACompletion
PASS TestShareAgentAtACompletion
```
exit: 0

### A-44

Among the shipped tools only claude and codex count as answering without tools of their own.

```console
$ session gotest github.com/qiangli/yoke/pkg/cligw TestAnswersOnlyShippedTools
PASS TestAnswersOnlyShippedTools
```
exit: 0

### A-45

A tool list or entry that cannot be read needs the switch.

```console
$ session gotest github.com/qiangli/yoke/pkg/fleet TestRunsAgentUnreadableTool
PASS TestRunsAgentUnreadableTool
```
exit: 0

### A-46

The switch of a peer belongs to its present list of commands. A new list clears it.

```console
$ session gotest github.com/qiangli/yoke/pkg/broker TestPeerShareAgent
PASS TestPeerShareAgent
```
exit: 0

### A-47

An offered model keeps the limit when this computer makes the call for the other person.

```console
$ session gotest github.com/qiangli/yoke/pkg/broker TestNoAgentReachesTheBackend
PASS TestNoAgentReachesTheBackend
```
exit: 0

### A-48

A peer runs a capability only when it is on the owner's list for that peer. The refusal names the command.

```console
$ session gotest github.com/qiangli/yoke/pkg/broker TestPeerCredentialShareAllowDenyRevoke
PASS TestPeerCredentialShareAllowDenyRevoke
```
exit: 0

### A-49

On a public app the owner with positive proof (a verified stamp, or a valid operator session cookie) keeps the owner facet, and a caller with no proof — a loopback peer included — is admitted as anonymous.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPublicAppKeepsOwnerFacet
PASS TestPublicAppKeepsOwnerFacet
```
exit: 0

### A-50

A stranger behind a plain proxy that adds no forwarded headers (Host is the upstream 127.0.0.1 address) or behind a raw forward reached by public IP stays anonymous on a public app; an operator session cookie through the same plain proxy still earns the owner facet, and a foreign Host name is refused at the door.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPublicAppPlainProxyAndRawForwardStayAnonymous
PASS TestPublicAppPlainProxyAndRawForwardStayAnonymous
```
exit: 0

### A-51

A member's stamp with a foreign unsigned Remote-Email stays a member, and a Remote-User changed after signing is anonymous; neither becomes the owner.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPublicAppStampIgnoresUnsignedIdentity
PASS TestPublicAppStampIgnoresUnsignedIdentity
```
exit: 0

### A-52

A caller vouched through the front reaches the app as their stamped facet: the owner as owner, a member as member with their circle and groups.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestCloudStampedCallerReachesAppAsTheirFacet
PASS TestCloudStampedCallerReachesAppAsTheirFacet
```
exit: 0

### A-53

The console answers only to its own names and pages: a write from another site, with a foreign Origin or a cross-site fetch sign, is refused at the door.

```console
$ session gotest github.com/qiangli/yoke/pkg/hostguard TestCheck
PASS TestCheck
```
exit: 0

### A-54

On a custom app the console sets no principal: a vouched owner stamp, an operator session, and a loopback peer all reach the app as anonymous, and the app's own login decides.

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestCustomAppGetsNoPrincipal
PASS TestCustomAppGetsNoPrincipal
```
exit: 0
