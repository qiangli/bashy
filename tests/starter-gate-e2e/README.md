# Starter gate

From the bashy checkout, with the umbrella workspace active:

```sh
STARTER_GATE_EVIDENCE=/absolute/fresh/evidence.json bashy dag -f tests/starter-gate-e2e/dag.md native
```

Run the single member journey from the same checkout with warm build caches.

```sh
bashy dag -f tests/starter-gate-e2e/dag.md native-members
```

`members.json` supplies both parties, the starter,
the need, the request, a hosted vendor edit and the expected result.
The existing gate also runs this row once on the gate host as `members`.
Each named subtest reports PASS or FAIL. A failed prerequisite leaves its
dependent check red. Independent checks still run. Set `STARTER_GATE_EVIDENCE`
to a fresh absolute path to keep JSON evidence after native cleanup.

The fake satellite creates the second account only at sign-up. The anonymous
home never receives a pairing. Both assistants use the hosted vendor program.
The signed-in buyer confirms the publisher through the independent issuer.
The owner shapes and approves a revision, then the buyer installs and serves
that exact signed copy. Anonymous contact still has to name the sign-up step.

For contracting, run the existing `recipe-published` and `recipe-paid-work`
rows. They cover applications, invitations and contractor selection through
delivery. GitHub onboarding with an existing repository has separate
`TestPaidWorkOnboarding` coverage. A raw chat receipt, a detached agent
claim and automatic team creation are outside the member installation flow.

## Published apps

Run `bashy dag -f tests/starter-gate-e2e/dag.md native-published` for a
preflight. On the isolated Linux lane, select `STARTER_GATE_ONLY=recipe-published`
with the container task and a fresh absolute `STARTER_GATE_EVIDENCE` path.
The report contains the build, a cold start and seven checks for each of
three trackers. The same runner uses the rows in `recipe/published.go`.
Each publication records its candidate ID under `decisions` and its exact
approved revision under `commits`.

The offline assistant supplies a workspace through `shape wish --from`.
The directory, issuer, Git host and accounts are local fixtures. An existing
no-mail invitation and acceptance model the hosted membership edge. Timed
access uses its alias, with separate consent for the consultation address.
A signed pack contains the public data and terms. Each owner adds records
outside the public folder and pulls a compatible update. The test checks
the reapplication in Git, reads the wish through teamspace, and books the
professional starter. A fresh development checkout with the same publisher
identity supplies a release with a wider effect declaration. The buyer must
hold that update. A hosted report stand-in withdraws the listing. The last
working revision must still serve its data and retain its local records.

## General preflight

The native DAG builds the workspace bashy/yoke pair and required adapters with
`$BASHY go`. It runs starter preparation, circle setup, the base and before-change
contracts, director configuration, chat delivery, vacant-seat refusal, and
starter isolation. Seated cases and four workflow mutations are explicitly
`NOT_RUN` with reasons in the evidence. **Native PASS is preflight only.**
Evidence is created exclusively at runtime.
No account or external model is used. Each run gets private owner homes, a fake
control plane, circle Git storage and an in-process model endpoint.

`STARTER_GATE_STARTER` selects a `starter.yaml` (the sole installed starter is
discovered by default). `STARTER_GATE_LOCAL_CLONE` selects an existing clone
containing both pinned revisions instead of cloning the public URL. Provisioned
tools and their dependency caches must already exist for an offline run.
`STARTER_GATE_MODE=native` enables preflight; `seated` selects the full workflow
inside an isolated container account. Unset skips integration tests. The manager
owns container execution on the Linux gate host.

R6i requires the configured director to hold the live steward seat. Private
`HOME` directories cannot isolate the OS-account-rooted steward registry.
The native refusal case checks `[not-steward]`, vacant liveness, no director
record, no harness receipt, unchanged configuration, and zero model calls.

In the seated lane, the Go `seat-host` fixture embeds the shipped
`steward.NewStewardCmd` authorize/claim commands with a fake-owner capability
verifier. Before opening any store, it requires the OS account home to be
`/gate/account` and the registry's enclosing mount to be the container's
`/gate` tmpfs. It records the fake owner's approval through the normal grant
and claim journal. The shipped `bashy steward start --agent owner-genie`
foreground supervisor runs an inert Go chat agent and invokes the director on
its normal message tick. The fixture observes that loop's output and never
launches a successful director pass directly or injects the pass's identity.
The production identity handoff is required; R6k is not worked around here.

The director launches a Go stand-in through the registered harness binary. It
applies the data-selected patch to an isolated copy of the pinned reference.
The real shape service imports the candidate, verifies it and gates activation.
Its fixture verifier builds through the starter's own spec DAG and executes
both conform contracts. Its fixture activator publishes the verified binary to
the served tree only after approval. This tests the shape lifecycle and actual
app behavior; it does not certify production deployment transports.

The fake person grants delegation through `bashy approve delegate` from an
environment with no agent, instance or harness identity. The contractor raises
the approval; genie answers it with its distinct configured agent identity,
through a controlled model tool call to `bashy approve allow`. The gate requires
the stored decision's `by`, `on_behalf_of`, and `via=delegate` before shape
approval. The no-identity mutation removes the observed decision identity to
prove the attribution assertion fails. With approval withheld, the
served reference binary stays unchanged and the same after-contract fails.
The start-cap mutation sets cap 1 with `bashy director`, sends a second chat
request, and requires the supervisor to report its pass's `[start-cap-reached]`
failure.

The harness also raises an information need. The director answers on the
controlled model, records the delegated answer, and resumes the harness, which
requires that exact answer before writing its continuation receipt. In the
no-delegation mutation, the fake person revokes the grant after the need is
raised and before the director handles it. The gate requires forwarding to the
owner, genie's subsequent tool-call refusal with its cause, no decision, and no
harness continuation. No needs `route` or `delegate` compatibility field is
asserted.

`TestStarterNamesStayInData` prevents starter-specific names from entering the
generic gate. `TestNegatives` rejects failures in unrelated setup steps.

The `container` DAG task uses a Go launcher and `bashy oci` (Podman) on the
Linux gate host. It builds from the Bashy base image and digest in
`tools/bashy-build/image.lock`, mounts the complete umbrella clone and evidence
directory, and runs the seated DAG in five sequential containers: the main
workflow and each of the four negatives. Each has a fresh account scope and
tmpfs registry; no host registry is mounted. The launcher validates the main
seated case inventory and reuses `TestNegatives` in evidence-only mode to
check the intended failure case and assertions for each negative. It uses the
public starter clone. Go build, Go module and tool-provisioning caches are
mounted warm from the lane (`STARTER_GATE_CACHE`, default the user cache
directory keyed by the locked base digest); account state stays on each
container's tmpfs, so a rerun pays only for what changed. `STARTER_GATE_STARTER` selects fixture data.
Container execution requires network access for provisioning. The launcher
refuses native preflight evidence as a seated Linux PASS. Native remains the
default.

## Pack recipes

The same container launcher also runs `recipe-aoc`, `recipe-solo` and
`recipe-owner-admin`, then `recipe-solo-no-owner-delegation`. The original
seven workflows retain their inputs and verdict grouping. Recipe failures are
reported by stage and do not stop later workflows. An unsupported self-request
or owner dispatch is a product finding, never bypassed by the fixture.

Recipes select the starter's `pack` and the named seats row in place. Missing
admin/contractor roles use the owner's existing HOME and account configuration;
no additional transport, sandbox or runner is introduced. The pack `request`
target supplies the actual chat text. After activation and `after_change`, the
asking seat loads the shop and price sheet, the pack `judge` target must return
38 and 7 passing checks, and a measured result row is retained. The actual
command record is passed through the pack `scrub` target (which invokes
`scrub.bsh`) and `publish-scratch` with `PUBLISH=scratch`; published bytes must
match the scrubbed artifact. Evidence retains that artifact, the selected seats,
all pack file hashes, named stages and explicit fake-layer disclosure.

Every invocation uses `-count=1`, and pack targets use `--force`. Every regular
pack file contributes to the digest; a mid-run edit refuses evidence and asks
for a rerun. The answer-key patch is used only by the existing gate stand-in.
The pack never reads it. Full recipe PASS requires the Linux container lane;
launcher unit tests and native preflight are insufficient.
# Four-seat visitor recipe

`recipe-visitor-aoc` selects only the v0.4 row source from the real-run pack;
the price rows retain v0.3. Its stand-in patch lives in starter fixture data.
The visitor opens the shipped website shaping layer, then calls `site_request`
on the direct loopback site MCP with kind `feature` and no stamp. The row
checks that the app's issue list contains one fenced visitor report linked
to the request receipt. It also checks that the linked triage request reaches
the fixture agent seated at `admin:autofix` and that `team-triage run
--dry-run` selects delegation under the fixture's label rule. A real
`team-triage run` then uses the contractor stand-in to apply the Saturday patch. The row checks
that `shape verify` passes on the candidate linked to the filed todo.
The triage decision and todo note record the owner rule ID. With app autonomy
set to `approve`, the owner stand-in activates the verified revision and
resolves the todo. The visitor reads the reply through `site_request_status`,
and the evidence records the elapsed time between filing and closure.
A second feature request asks for a 20 percent discount under an owner-only
label rule. It stays pending and produces no candidate.
The server uses `--outpost` and an isolated offline public-app registration to
identify the caller as anonymous. No daemon or satellite ingress is exercised. All seven
shape tools must refuse that caller. The request status read uses that same unsigned visitor transport.

`recipe-visitor-aoc-questions-off` must fail at `visitor_question`, with the
specific opt-out refusal, unchanged circle-store HEAD and no visitor room.
The manager runs both rows in the container lane; local package tests are
input/launcher checks, not end-to-end evidence.

## Paid work

`STARTER_GATE_RECIPE=paid-work` selects the paid-work row in the native
or seated DAG. The container launcher records it as `recipe-paid-work`.
Each leg gets a private story repository, sprint board, paired fake accounts
and loopback Freelancer and PayPal endpoints. The solo leg binds both seats
to the same named agent and tool. It retains the two role accounts so that the
contractor can receive the owner's invitation.

Named chat agents run the registered paid-work recipe. The two bidder
accounts prepare and approve their own proposals through workflow. The
loopback site stores the actual bids and counts provider writes. It checks
the selected bidder and milestone and rejects repeated awards. Directory
applicants use the open team page. The owner screens the applicants and
invites the winner. The solo leg explicitly selects self-work.

For contracted work, an award leaves the story unavailable until the
selected account has accepted the circle invitation and the owner has
bound the agreed terms. The gate retries onboarding, denies a losing
account and verifies the real submitted Git branch in the owner's checkout.
Seat-local builds use the same prebuilt tool adapters as the initial check.
The owner reviews the change and authorizes payment. The ledger must
contain one receipt, and committed files must exclude private amounts.

The separate TestPaidWorkOnboarding in examples/paid-work checks GitHub
consent and recovery from a lost pull request response with command
stand-ins. The seated recipe uses local Git. Neither test contacts GitHub
for collaborator changes or opens a live pull request.

Native preflight builds the starter, checks the base and before-change
contracts and stages the fixtures. The gate host runs delivery and payment.
The submit-assignee case records `NOT_RUN` with the S4 reason when the tested
yoke history lacks that story. Every other seated step must pass.
