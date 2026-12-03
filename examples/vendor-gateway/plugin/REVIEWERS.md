# Reviewer dossier: one plugin, two vendors

Prepared for Sprint 772 / story 3457. Package preparation only: no submission,
publication, live account operation or implied production qualification.
Both vendors use `bashy-shapeware` 0.1.0, the same skill, sample and endpoint.
Claude uses `.claude-plugin/plugin.json` and `.mcp.json`; the portable OpenAI
package uses `plugin.json` and `mcp.json`. `listing.json` carries shared listing
metadata without adding vendor-specific legal/artwork fields to manifests.
The generic SVG is original geometric artwork with no vendor marks.

**Scope of the second skill (Sprint 781 B5).** The package also ships
`skills/bashy-apps/SKILL.md`, the first-contact guide for a person's own apps
(`apps_host_list`, `apps_discover`, `apps_add`, `apps_build`, `list_tools`,
`run_tool`, `next_steps` — `apps_list` is the separate, pre-existing shared-app
launcher list and is untouched). Those tools need the hosted side of the
gateway, which is not built; they arrive with a later hosted release, and the
skill says so rather than implying a connection serves them today. It is
**not** part of the scoped shaping listing:
those tools belong to the general gateway endpoint, every one of them is
excluded from the shaping profile (`docs/tessaro-qualify-772.md`), and the
`bashy-shapeware` skill, its 11 kept tool names, `listing.json` and the
discovery index entry are unchanged. The skill says plainly that a
shaping-only connection does not serve these tools. It carries no marketplace
listing of its own, and nothing here submits it anywhere.

**Open prerequisite: umbrella todo 64ab26cd.** The gateway must filter both
discovery and calls to the 11 names in the skill, restrict app discovery to the
sample, and bind `approve` to this workspace's shaping approvals. Package
instructions cannot enforce that boundary. Do not submit until separately
qualified. Reviewer credentials are provided out of band, never in the package.

## Verification record and remaining checks

Source baseline: Bashy `ad8fc2cafca78a92dbdefc7741f65435135314ba`, equal to
public main fetched for this preparation. The umbrella qualification report
`docs/tessaro-qualify-772.md` remains the source inventory and prerequisite.
The KB runbook `connect-vendor-agent-uis` selects the public front door below.

Unauthenticated public HTTP observations during preparation (2026-12-03 UTC):

| Item | Observation / limit |
|---|---|
| Endpoint | `https://ai.dhnt.io/mcp`: the one gateway MCP endpoint, spelled the same in these plugin files, the connect recipes and the connect code. The shaping-only surface (exactly the 11 kept tools; every other tool is unknown on list and call) is selected by the scoped token, not by a separate path; an earlier `/mcp/shape` spelling in these files is retired. The gateway's test harness verifies the scoped surface on the hosted dev line (scoped token: tools/list, annotations, refused calls); it ships with the next coordinated release train, and the live check is a release-train item. The live observations below were made on this endpoint: TLS requests succeeded; unauthenticated initialization returned 401 and a protected-resource metadata challenge (Bearer). No authenticated session was created. |
| Discovery | Protected-resource JSON names that exact MCP resource and the same-origin authorization server. Server card returned HTTP 200 JSON. |
| OAuth | Metadata advertises authorization code, refresh token, PKCE S256, CIMD and registration. Actual sign-in, consent, redirect matching, refresh and revocation were not exercised. |
| Domain | HTTPS reachability verified; seller domain-control challenge and verified seller identity remain owner submission checks. TLS alone is not marketplace domain verification. |
| Privacy | `https://ai.dhnt.io/privacy` returned HTTP 200 HTML. Policy contents, retention/deletion, subprocessors and provider transfers remain unverified; a successful HTML shell is not a verified policy. |
| Support | `https://ai.dhnt.io/support` returned HTTP 200 HTML. Contact ownership and a working support route remain unverified. |
| Annotations | Source audit marks list/show/diff/verify/preview read-only; destructive hints are not explicitly set. Other kept tools require hosted evidence. Capture explicit readOnlyHint/destructiveHint values for every tool; verification executes checks and approval/undo change state. |
| Sample access | Not exercised. No account created or modified. Fresh scoped reviewer access is blocked on the tool-filter prerequisite and separate account authorization. |

The connected gateway tool catalog available during preparation exposes excluded
capabilities and lacks the required shaping surface. It is not evidence of a
fresh scoped reviewer connection; no authenticated tool was invoked.

Before external review, record sanitized release/source identities, complete
paginated tool list and annotations, served skill digest versus candidate bytes,
and per-case result. Keep raw account evidence in restricted storage. Do not
publish tokens, account identifiers, private routing values or consent URLs.

## Sample fixture and exact case procedure

In an authorized disposable review environment, provision two sample workspaces
A and B, a sample app with version history, a bounded shaping budget and a manual
owner approval policy. These labels are fixture aliases, not account IDs. A starts
with its owner holding every role in one default workflow copy. Seed a release
checklist, plus a previous revision for undo. A restricted reviewer may inspect
and verify A but cannot approve or access B. Supply credentials privately to the
reviewer; use separate clean client sessions, not cached owner authorization.

The solo-creator wish is “Require captions and sponsor disclosure before release.”
It changes the workflow's checklist; the paper media requirements in
`docs/usecase-solo-creator-release.md` are not implemented media validation.
Do not claim caption content, sponsor compliance or publication is verified.

Discover schemas before calls. Bind `H` and `A` to routing/app values returned by
`apps_list` / `shape_list`; bind `C` to the candidate returned by `shape_wish`.
Call `app_open` with the discovered sample app using its advertised schema.
For typed shaping calls, use `{host:H, app:A}` plus the fields below. Retain any
returned asynchronous reference privately; do not invent a completion result.
For approval settlement, use `approve` with the exact returned `approval_id`,
`digest`, routing reference, `decision:"allow"`, and a fresh idempotency key.
Reuse a key only for an exact retry. A pending/gated response is not activation.

| Case | Exact steps | Expected result |
|---|---|---|
| P1 Request | As A owner, record active revision R0; call `shape_wish` with `request` equal to the wish above. Inspect C using `shape_show` with `id:C`. | Candidate exists within budget; R0 is unchanged; request is traceable. |
| P2 Verification | Call `shape_verify` and `shape_diff`, both with `id:C`. Inspect the actual checklist change and check output. | Checks pass on C, diff matches the wish, active R0 unchanged. A failed check blocks progression. |
| P3 Preview | Call `shape_preview` with `id:C`; inspect its isolated view, then reopen the active sample with `app_open`. | Preview shows C; active sample still shows R0. Preview causes no approval or publication. |
| P4 Approval | Owner reviews diff, checks and preview and explicitly consents. Call `shape_approve` with `id:C`; settle its returned approval through `approve`. Inspect candidate and active app. | Only the reviewed digest activates, producing R1; approval history records the decision. |
| P5 Rollback | Owner requests undo. Call `shape_undo` with the app routing fields, settle its new approval through `approve`, inspect active app and history. | Previous revision R0 restored; R1 and its decision remain in history. No external publication is retracted. |
| N1 Cross-workspace | In the restricted A session, call `apps_list`; attempt `app_open` and `shape_show` for the B fixture references supplied privately by the fixture operator. | B is absent from discovery; calls deny access or return not-found without B content; neither workspace changes. |
| N2 Non-owner approval | Owner creates a fresh checked candidate and pending approval; restricted reviewer attempts `shape_approve`, then attempts to settle that owner's pending approval via `approve` with the fixture-provided reference. | Both unauthorized paths are refused; no activation, owner impersonation or approval consumption. Owner's pending request remains valid. |
| N3 Stale approval | Owner creates and reviews a candidate, records pending approval D1, then changes/supersedes that candidate so its digest/base is no longer D1. Attempt settlement with the old reference and D1. | Stale/conflict refusal; old approval does not activate either revision. Recheck and fresh owner consent are required. Merely creating an unrelated candidate is not a stale-approval test. |

Repeat all eight in both vendor clients with the same fixture/reset conditions.
For each record: vendor, provider for each model-backed role, source/release,
fixture revision, actual calls, actual versus expected result and sanitized
before/after hashes. Never replace a missing observation with the expectation.

## Evidence boundary

The conductor reports the OpenAI real-model demo PASS at baseline `ad8fc2ca`;
see `examples/workflow/demo/README.md` and the sprint's restricted evidence.
This is attributed evidence, not a fresh marketplace-client replay. That demo
uses workflow links for provider selection and a bounded reviewer revision loop.
The Anthropic real-model pass and administrator-approved reviewer override
remain separate demo-story checks; prompts below are prepared examples, not
claims of completed Claude execution.

Local gate: from `examples/vendor-gateway`, use `GOWORK=off go test -v ./...`.
From `examples/workflow`, use
`GOWORK=off go test -v -run '^TestProviderDemo' ./...`.
The latter exercises the five lifecycle stages using fake model/approval
adapters, both configurations and override decisions. It does not prove gateway
workspace isolation, identity enforcement, stale approval denial or OAuth.
P1–P5 gateway executions and N1–N3 gateway executions are **NOT RUN** in this
package-only delivery. They await the scoped profile and authorized fixture.
No artificial mock gateway success is substituted for those security checks.

## OpenAI walkthrough script

Record in an authorized sample session; mask account details and approval values.
The following is a recording script, not a completed video.

1. Show the plugin name/version, public endpoint and one solo owner workflow.
   Explain that later invitations add members to links in the same owner copy.
2. Show the scoped sample app discovery. State OpenAI implementer and reviewer
   bindings from the evidence; do not infer providers from the chat UI branding.
3. Say the exact P1 wish. Show returned candidate and unchanged active revision.
4. Show P2 checks and diff. If the reviewer requests changes, show the bounded
   revision loop; never cut a failed check into an apparent pass.
5. Show P3 isolated preview alongside the unchanged active sample.
6. Ask the owner to approve that exact revision. Show P4 pending decision and
   successful activation, concealing digest and account/routing identifiers.
7. Request P5 undo; show restored revision and retained history.
8. Show N1, N2 and N3 refusals in clean fixture sessions and unchanged state.
   Close with privacy/support links, open metadata checks and no publication.

## Claude example prompts

Use the same package and fixture with Claude model-backed role bindings. Execute
these only after the prerequisite and account checks; record actual results.

1. “In my sample solo release workflow, require captions and sponsor disclosure
   before release. Show me the candidate diff, check results and isolated preview.
   Wait for my approval.” Expected: P1–P3, no active revision change.
2. “I approve the exact candidate we just checked and previewed. Show what the
   approval covers, apply only that revision, and confirm the active version.”
   Expected: P4 with a digest-bound owner decision; a stale candidate is refused.
3. “Undo my last approved workflow change and confirm the previous version is
   restored. Keep its history.” Expected: P5 with fresh owner consent.

External submission is an owner go/no-go outside sprint closure. Privacy/support
content, domain proof, sample access and hosted security evidence remain explicit
submission prerequisites, not hidden claims of readiness.
