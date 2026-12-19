# Paid work Contract (`CONTRACT.md`)

Behavioural specification for the `paid-work` surface: an owner offers a
sprint's stories as paid work, a contractor is paid on approval, and dhnt keeps
the record and never holds or moves money (Sprint 926; plan
`docs/plan-paid-work-workflow-e2e.md` in the dhnt/bashy umbrella).

## Rule

The owner sets a dollar range on a sprint. Each open story gets a share of the
bid: equal shares by default, a percentage override per story, and 0 marks a
story unpaid. The owner accepts one bid inside the range; that fixes every
story's price as bid times share, rounded down, so the prices never add up to
more than the bid. A bid outside the range is refused, and so is a second bid.
Weights and the range are fixed once a bid is accepted.

A contracted sprint pins the owner's supervisor when setting the range.
That is its reviewer, or the owner's original seat before handoff. Only
that supervisor sets weights, accepts a bid, binds the engagement, accepts
submitted work and records payment. The contractor may manage the sprint
without earning any of those powers. Only the winning assignee may claim.
The owner must approve each delivery against the agreed checks. A waiver
or a contractor's review cannot take the place of that decision.

Payment goes through the venue where the contract was made: a milestone
released on a contracting site, a payout from the app owner's own payment
account, or the owner's recorded confirmation for any other venue. Every write
to a venue is one item, approved by the owner through `bashy approve` before
it is sent, and sent at most once for that approval.

After a direct job is posted, the owner's team page takes applications: any
signed-in account applies or proposes a meeting there, and only the owner
lists the candidates, each with a link to that person's page, to pick whom
to follow up. A closed team takes none.

Amounts stay on the owner's host: never in the committed todo store, the
sprint card's thread or a message.

## One contractor, one sprint

Owner decision, 2026-12-18. A sprint is the unit a contractor bids on and
delivers, and one sprint has one contractor. Work for several contractors
is split into several sprints, cut where the stories touch different code;
sprints that would touch the same code run one after the other. The
owner's agent supervises: it reviews the sprint before the handoff, fixes
its terms (cost, test level, an independent judge, a hard stop) and judges
the delivery. The contractor's agent manages the sprint.

A paid sprint fixes three things: what is delivered, by when, and how it
is judged. How the contractor's sprint manager gets there is its own
business. Nothing here tells it how to order the work, which agents or
tools to use, what to test along the way or whether to review; nothing is
checked on the way but the delivery. It has met the contract when the
delivery arrives by the hard stop and the owner's side accepts it.
Accepted means the delivery follows through on the whole of the sprint's
spec: every story does what its spec says, and its tests and the checks
of the contracts it touches are green when the owner runs them. The spec
and those tests are fixed in the terms before the work starts, so the
contractor knows from the first day what accepted will mean.

One contractor per story inside a
shared sprint is not offered: it puts the ordering and the conflicts on
the owner and costs time and tokens on both sides. Work on the owner's own
machines is merged on the main line with no pull request or branch; a
contractor's delivery crosses to the owner once per sprint.

The contractor is given the owner's tools. To avoid sending work back
and forth, everything the owner's judge will run on a delivery is offered
to the contractor's agent to run during the work: the story's own tests,
the contract's check for each surface the story touches, and the size
check. They are the same commands from the same commits, so a
delivery that passes them on the contractor's side fails on the owner's
only for a reason that can be named: a different venue, or something the
contractor did not run. Running them before submitting is in the
contractor's interest and is not required: a delivery is judged on what
it is, not on how it was checked. The owner runs them before judging
either way; a result from the contractor's machine is information, not
evidence.

Paid work is always judged by the owner's side. The owner's supervisor
reviews every story of a paid sprint and records its acceptance, whatever
the story is about: the doer is another party and acceptance releases
money, so tests and assertions inform that judgment and never replace it.
How deep the review goes follows the risk. For a story the assertions
cover, the supervisor runs the checks again on the owner's side and reads
the result. For a story that touches governance, security or data
privacy, it also reads the deciding code. A review the contractor's
sprint manager schedules for itself is its own choice and its own cost;
it does not count toward acceptance.

Use `sprint budget set --contract` for a contracted sprint. Bind the
selected agent and verified account to the app, work circle, spec, stories,
deadline and owner checks with `sprint budget onboard`. The same binding
may be retried. A different binding needs another sprint. Self-work keeps
the owner-managed budget without a contractor handoff.

## How assertions are judged

Each assertion runs one pinned go test through `session gotest PKG NAME`,
which prints exactly `PASS NAME` or `FAIL NAME` and fails on a missing or
skipped test. Packages under `github.com/qiangli/yoke` are the version the
implementation pins; `./examples/...` packages are nested modules of the
implementation. Tests use fake accounts and loopback fake venues only; no real
account and no real money.

## Output rules

Compare plain stdout with the indicated exit status.

### A-01
Equal shares by default, a percentage override, 0 unpaid; the accepted bid fixes prices that never exceed it; weights and a second bid are refused afterwards.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintBudgetPricesFollowBid
PASS TestSprintBudgetPricesFollowBid
```
exit: 0

### A-02
A bid outside the range is refused with the range and the fix, and leaves no bid.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintBudgetRefusesBidOutsideRange
PASS TestSprintBudgetRefusesBidOutsideRange
```
exit: 0

### A-03
A claim before acceptance is refused and says why; after acceptance only the winning assignee claims.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintBudgetClaimRefusedBeforeAcceptance
PASS TestSprintBudgetClaimRefusedBeforeAcceptance
```
exit: 0

### A-04
A story is paid once; the ledger holds who, which story, the price, accepted when, paid when and the venue.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintBudgetPaidOnce
PASS TestSprintBudgetPaidOnce
```
exit: 0

### A-05
Only the owner side sets the range, accepts a bid or records a payment.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintBudgetOwnerOnly
PASS TestSprintBudgetOwnerOnly
```
exit: 0

### A-06
No amount reaches a committed file or the card thread.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintBudgetKeepsAmountsOutOfCommittedFiles
PASS TestSprintBudgetKeepsAmountsOutOfCommittedFiles
```
exit: 0

### A-07
Contracting site: posting a job, awarding a bid and creating or releasing a milestone each wait for the owner's approval of that exact item; dry run and a pending or denied approval make no call; an approved item is sent exactly once.
```console
$ session gotest ./examples/freelancer TestFreelancerWritesNeedApproval
PASS TestFreelancerWritesNeedApproval
```
exit: 0

### A-08
Contracting site: reading the job and its bids needs no approval and returns the venue's records as JSON.
```console
$ session gotest ./examples/freelancer TestFreelancerReadsNeedNoApproval
PASS TestFreelancerReadsNeedNoApproval
```
exit: 0

### A-09
Payment account: a payout waits for the owner's approval showing amount and payee; dry run and a pending or denied approval make no call; a replay with the same approval sends nothing new.
```console
$ session gotest ./examples/paypal TestPayPalPayoutNeedsApprovalAndIsIdempotent
PASS TestPayPalPayoutNeedsApprovalAndIsIdempotent
```
exit: 0

### A-10
The runbook pays by venue: a contracting-site contract by releasing its milestone, a directory contract by a payout, any other venue by the owner's confirmation; each records the payment once.
```console
$ session gotest ./examples/paid-work TestPaidWorkPaysByVenue
PASS TestPaidWorkPaysByVenue
```
exit: 0

### A-11
After the post the team page takes applications from any signed-in account; only the owner lists the candidates with their page links; a closed team refuses them.
```console
$ session gotest github.com/qiangli/yoke/pkg/fleet TestTeamspaceCandidatesApplyAndOwnerPicks
PASS TestTeamspaceCandidatesApplyAndOwnerPicks
```
exit: 0

### A-12
Only the winning contractor can claim and submit after onboarding. Only the owner supervisor can accept and pay after handoff.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintContractAuthority
PASS TestSprintContractAuthority
```
exit: 0

### A-13
Check a bid before sending the award. A retry with the same external reference and identical terms records one bid.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestSprintBudgetPreflight
PASS TestSprintBudgetPreflight
```
exit: 0

### A-14
Approve one fixed-price bid for the selected account through workflow. Reject stale or mismatched bids and prevent duplicate sends after retries and interruptions.
```console
$ session gotest ./examples/workflow TestFreelancerBidLifecycle
PASS TestFreelancerBidLifecycle
```
exit: 0

### A-15
Check the [venue controls](venue.md) before award. Verify the project and winning terms, then reconcile an uncertain result without a duplicate write.
```console
$ session gotest ./examples/freelancer TestFreelancerAwardRecovery
PASS TestFreelancerAwardRecovery
```
exit: 0

### A-16

A paid award alone confers no work access. The owner resolves both dhnt.io
profiles and the active work-circle membership online before binding the
selected account, agreed checks and deadline to the sprint specification.
A retry resumes that award. Only then may the owner grant shape scope or
consent to a named GitHub collaborator on a selected existing repository.
The worker uses the bound account and existing shape promotion branch.
A retry must reconcile the pull request against the proposal revision.
The owner rechecks membership before acceptance and payment.

```console
$ session gotest ./examples/paid-work TestPaidWorkOnboarding
PASS TestPaidWorkOnboarding
```
exit: 0
