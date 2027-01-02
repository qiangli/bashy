# bashy docs index

- [What Bashy can do in your own browser](browser-features.md) — one plain sentence, one example to ask your assistant, and the agent command for each browser and copy-sheet feature, plus three-line setup for Chrome and Edge and what Bashy never does.
- [How chat and meet work](chat-meet-workflow.md) — the pieces, the chat paths, where the time goes, and what needs which outpost on; chat and meet exist for agents collaborating through bashy tools on outposts.
- [dhnt and bashy with vendor agent tools: what is tested](vendor-integration-status.md) — verified, should work, won't work, per vendor and surface, with evidence (2026-12-09)
- [Vendor agent tools by surface](vendor-agent-tools-by-surface.md) — Anthropic, OpenAI, Google, Meta Muse, OpenCode and Z.ai GLM across terminal, desktop, browser and mobile (2026-12-09)
- [bashy v1.0.0-rc.49 release notes](releases/v1.0.0-rc.49.md)
- [bashy v1.0.0-rc.48 release notes](releases/v1.0.0-rc.48.md)
- [Shipped tools on first use](plan-shipped-tool-first-use.md) — Sprint 958: a bare `bashy NAME` for a shipped but unregistered tool sets it up from the release source with its own register.sh or bashy-defaults row, then runs it; derived embedded index, per-tool lock, managed-Go shim; evidence from a fresh HOME without go.
- [Thin core, commands on demand](decision-thin-core-command-delivery.md) — P5 (Sprint 692) decision record: the scratch image ships the thin core; adapters build on demand (toolchain + source pin), with prebuilt-per-release as the fallback; before/after size and package counts, adapter first-use latency, and what stays linked and why.

- [S575 POSIX engineering baseline](s575-posix-engineering-baseline.md) — completed 117-target separated-source measurement, exact source/artifact marker, preserved residual results and verified evidence retention.

- [Moving the boxes](retro-s575-package-separation.md) — the Sprint 575 package-separation anecdote and lessons on scope, build order, preserved baselines and concrete handoffs.

- [Full POSIX Profile D playbook](kb/pages/full-profile-d-posix-runbook.md) — public kit application links and the proven S575 separated-source procedure: isolated native setup, full 117-target launch, pure-Go provider checks, evidence retention, owned venue retirement and annual renewal.

- [Sprint 634 text evidence](sprint-634-text-evidence.md) — recorded local film prose: shared Ollama client, scoped writes, fixture gate and Windows test-host live verification.
- [Sprint 634 text plan](sprint-634-text-plan.md) — implementation and verification sequence for story #3232.

- [S8 clip delivery evidence](clip/docs/s631-s8.md) — Sprint 631 S8: async clip library built as `examples/clip` (command `clips`); build decision, license, targeted tests and the shaping demo (wish → verify → preview → approve → undo, requester-scoped; negative candidate refused).

- [Sprint 627 M5 API rods](plan-s627-m5-api-rods.md) — generic typed HTTP media binding, Replicate rod delivery, offline verification and remaining paid smoke.

- [Boundary control](boundary.md) — S583.1 design of record: owner by default, circles are member attributes from the Cloudbox list, grants checked only at egress; egress inventory and decisions (circle, mutuality, offline list).
- [UI–CLI parity](ui-cli-parity.md) — S606: every cloudbox/satellite/outpost web-console action mapped to its bashy verb; missing verbs filed as parity-labelled todos; S614 adds the collaboration-app audit (S1) and the desk page-action verbs (S11).
- [Memos decision](memos-decision.md) — S614 S7 spike: Memos assessed against Notepad + KB; adapter design recorded, PARKED by the operator (no follow-up).
- [Calendar decision](calendar-decision.md) — S614 S8 spike: self-hosted `examples/calendar` from Desk primitives; ICS and Google import/export; CLI parity matrix and draft follow-up.
- [Sprint 614 collaboration evidence](s614-collaboration-evidence.md) — S6 per-tool journey results on the Linux test host at the candidate; fixes found, pre-existing failures and deferred items.
- [Klatch participant sandbox E2E](plan-klatch-participant-sandbox-e2e.md) — S597: run.py owns the bashy oci container lifecycle, participant.py is the imported helper/sealed/attachment/wrapper journey; measured results.
- [Sprint 591: README as agent bootstrap](plan-s591-readme-agent-bootstrap.md) — the README is a human hook plus an agent skill with one consent gate (a / a+b); cold-start evidence and follow-up bugs.
- [install.md](install.md) — every install route: one-liners, tarballs, signing, from source, offline container image (moved from the README).
- [usage.md](usage.md) — invocation, flags, shell-mode selection, Bash 5.3 compatibility notes, development (moved from the README).
- [overview.md](overview.md) — layers, tiers, o-zone, the workplace, bashy/outpost/cloudbox, shaping promotion path (the long-form README).

- [Software Shaping Flow identity](software-shaping-design/README.md) — Sprint 564 H6: selected B Flow mark, badge/action wording, violet screen and monochrome treatments, preserved PNG/ICO assets and validation limits.

- [Clean-baseline campaign: sprints 561–563](plan-clean-baseline-campaign.md) — KISS/MVP foundation certification readiness, fence corpus repairs and clean-install UAT; current execution direction with legacy work retained as reference.

- [Sprint 561 master execution plan](plan-s561-master-execution.md) — Foundation A engineering closed; frozen-candidate evidence retained, certification decisions continue in S571.
- [Sprint 561 certification evidence identity](s561/evidence-identity.md) — Linked input closure digests, artifact hash rule, and revision comparison.
- [Sprint 562 master execution plan](plan-s562-master-execution.md) — Fence corpora B: consolidated by-example corpora from Sprints 391–396 made green first, then the fence × platform × provider inventory, baselines, repairs and one frozen-candidate full-matrix verification.
- [Sprint 570 live handoff plan](plan-live-handoff.md) — offer/accept handoff of sprints, stories, todos, claims and runs between humans and agents; local bashy layer under Sprint 568's routing design.
- [Software shaping](software-shaping.md) — the canonical definition: one-line promise, the loop, eight rules, one finished example, the layers that make it safe, what ships and its evidence, and the "Shapeable with Bashy" checklist.
- [Sprint 564 master plan](plan-s564-master-execution.md) — one Software Shaping model with two front-ends: the existing /shape/ web UI and a bashy shape CLI mirroring /api/shape on the shared yoke/pkg/shape engine; adds CLI (bashy) and service (Klatch) app kinds, per-host activation and submit into the sprint flow.
- [Agentic blocks and shaping](agentic-block-shaping.md) — Sprint 564 documentation spike: explicit source/CLI composition, existing scope boundary and follow-up gaps.
- [Sprint 564 validation](s564-validation.md) — exact H2 census baseline comparison; two unchanged failures, not a passing test.
- [Sprint 562 manager handoff retro](retro-s562-manager-handoff.md) — what worked and what hurt in the S562 warm handoff; input to Sprints 568 and 570.
- [ClassGo sprint 743 evaluation](sprint-evaluations/classgo-sprint-743-evaluation.md) — how the two managers of the ClassGo shapeware-lift sprint did: time per phase (11h17m of a 6h box), quality (6,448/6,448 mutants killed), scope, acceptance and fleet metrics, and recommendations.
- [ClassGo sprint 743 side note](sprint-evaluations/classgo-sprint-743-side-note.md) — the short version: a poor first manager and an outstanding successor that finished the sprint in about 4 hours; links to the ClassGo repo and stories.
- [ClassGo sprint 743 evaluation book (HTML)](sprint-evaluations/classgo-sprint-743-evaluation-book.html) — the two pages above exported from the bashy viewer as one self-contained HTML file.

- [Sprint 560 and selected 539 master execution plan](plan-s560-s539-master-execution.md) — bounded post-migration repairs, sandbox and guard follow-ups, protected conformance investigation, architecture decisions, and evidence-based acceptance.

- `transcribe-contract.md` — Sprint 503 S503.1: public transcription command, replaceable stage JSON v1 contract, existing infrastructure seams and unfinished adapter prerequisites.
- `service-rod-contract.md` — Sprint 627 M1: the song/image/animate/narrate rod contract behind the service door: per-role request fields, door→rod handoff env, `bashy-svc-rod-v1` result, `bashy-svc-v1` outputs, effects per route with `--yes`, and `--doctor` install hints for unavailable providers.
- `transcribe-adapter-authoring.md` — Sprint 503 S503.8: setup, registration, extension walkthrough, offline use and dependency licensing for source and decoder authors.
- `transcribe-seed-adapters.md` — Sprint 503 S503.4: local acquisition, PCM/media decoding, offline CPU whisper.cpp and transcript export; implementation gates and separate native acceptance requirements.
- `sprint-503/S503.8-runner-identity.md` — the six-label GitHub Actions runner identity preflight, its JSON artifacts, and the boundary between preflight and native transcription evidence.
- `sprint-503/python-external-policy-review.md` — exact Python.org installer candidates, macOS framework and Windows VC runtime terms, and the remaining operator-host admission decisions.
- `why-bashy.md` — why bashy, and for whom: the page to hand to whoever approves adoption. Layers (bash everywhere · Bash# polyglot repos · agentic userland A–G · sphere), a persona map, recipes for one-tool/many-session and multi-vendor teams (claim/resource leases first), honest comparisons, shipped/prototype/planned status.
- `bashy-service-design.md` — Sprint 418 S16: `bashy supervisord` as the service monitor over every enabled `bashy service` unit (process provider, delegated internal provider, health/restart/start-limit policy, live reload, control socket, `--pid1`), the runtime verbs and the acceptance evidence; S19 retires `supervisord DAG.md TARGET` in favour of a dag-root unit (`exec: bashy dag DAG.md TARGET`), with the scratch image entrypoint `bashy supervisord --pid1`. The unit schema and provider contract are yoke's S15 doc.
- `plan-ycode-yolo.md` — Sprint 415: explicit Genie YOLO profile selection, recipe propagation and regression checks.
- `plan-s407-carrier-fd-ownership.md` — Sprint 407 Story 1947: Linux descriptor leak reproduction, split carrier/interpreter ownership fix, and Profile D scheduler attribution.
- `plan-s407-startup-cost.md` — Sprint 407 Story 1949: lazy runewidth fork, Linux startup gate, before/after timings, and certification replay boundary.
- `plan-s407-agent-exec-latency.md` — Sprint 407 Story 1951: execution-history graph replay profile, delta-write fix, macOS/Linux timings, and gate evidence.

- `plan-interactive-depth.md` — Sprint 379 Story 1511: shared PTY/ConPTY assertions, native execution evidence and declared interactive limitations.

One line (or a short paragraph) per load-bearing doc under `docs/`, moved verbatim from `CLAUDE.md` §Doc index on 2026-09-20. `CLAUDE.md` only points here; when you add a doc, add its entry here.

- `agent-adoption/sprint-379-proof.md` — Story 1527: live agent-shell transcripts and blockers, exec-wrapper fix, `out` graduation and recovery contract.

- `plan-linux-runner-any-amd64.md` — Sprint 522 Story 2823: `bashy linux` — probe/plan/up/run a Linux execution environment on any amd64 host (native|wsl|podman), elephant's live findings, and the privileged-step guardrail.
- `plan-peer-reverse-egress.md` — Sprint 343 Story 370: loopback reverse forwarding, remote exec proxy environment, usage and validation.
- `plan-bashy-proxy-socks5.md` — Sprint #343 Story #368 scope, CLI, remote DNS,
- `docs/http-proxy.md` — bashy proxy http: HTTP/1.1 forward proxy + HTTPS CONNECT tunnelling (Sprint 343).
  protocol limits, cancellation, licensing, and interoperability tests.
- `plan-proxy-environment.md` — Sprint #343 Story #371: standard proxy environment
  handling for binmgr, native git, and Go module downloads, including ALL_PROXY,
  SOCKS5/SOCKS5H, and NO_PROXY.

- `licensing-supply-chain-policy.md` — **the license rule of record:** compiled-in /
  embedded / linked / vendored → BSD/MIT/Apache-2.0 only (`THIRD_PARTY_LICENSES.md` at
  the repo root records them); download + exec is not bundling; build from permissive
  source rather than ship a non-permissive prebuilt.
- `fence-toolchain-licenses.md` — **Bash# fence toolchains, inventory of record
  (2026-10-02):** per fence language the provisioner, pin, and the license of the
  actual downloaded archive including bundled non-permissive parts (Bun links LGPL
  JavaScriptCore; Node bundles npm under Artistic-2.0, permissive but not in the policy's trio; Zig bundles LGPL glibc / ZPL mingw
  libc trees); `bash`/`sh` fences are bashy's own engine; the planned PowerShell/C#
  posture (Sprint 358). Seed of the Sprint 350 runtime-acquisition inventory.
- `contracts.md` — **Bash++ contracts (design by contract), Sprint 203:**
  `Require:`/`Ensure:`/`Effects:` on a dag target, `@require`/`@ensure`/`@guard`
  on a function; require → body → ensure, exit 3 naming the clause, a check is a
  SHELL COMMAND run in the call's own frame via `Call.Run` (`$1..$n`, the
  callee's variables, `STATUS`/`RESULT`; assignments discarded — single-quote
  it). An
  agentic yield (exit 6) propagates with no `ensure` run; the fixture is
  `test/contracts/` (`run.sh [bashy]` replays it on any binary). Natives live in
  `internal/agentos/contracts.go`, source-only like `@retry`.
- `function-attestation.md` — **Sprint 216 B18:** a decorated Bash# function
  or `agentic function` completing appends ONE `skills.AttestRecord` to the
  EXISTING yoke skills/craft ledger (`<store>/attest/<name>.jsonl`, read back by
  `bashy craft history`) — clause verdicts as `<clause>:<check>`, exit status,
  coordinate, `bashy@<version>` tier, store revision. A yield (exit 6) is a
  HANDOFF (`status: 6`, `valid: false`, counted `yielded`, never `FAIL`). The
  outermost native rung on a call appends, inner rungs contribute; advice puts
  the pass-through `attest` rung on every agentic registration. `BASHY_ATTEST=0`
  off; Bash OFF / `--posix` / `cmd/bash` structurally silent. The yoke seam
  (`AppendAttest`, `Status`, `StoreRevision`, `Stats.Yielded`) is pinned there.
- `effect-derived-confirmation.md` — **`@confirm` (B16, Sprint 216):** PowerShell's
  `SupportsShouldProcess` without the shell. A Bash# function declared `@confirm()`
  gains a generated `--what-if` (describe every governed operation, run none) and a
  per-operation confirmation of high-impact operations (declared `destroy`/`spend`/
  `cred`/`priv`, or unclassified — fail closed), derived from the Command Atlas /
  registered-command effects only, decided at the same ExecHandler rung as the `@guard`
  cap. The human is reached through `bashy ask`; when no channel reaches one the call
  YIELDS exit 6 with the resume form `--confirm=TOKEN:yes|no` (token = the operation's
  argv), the contract `rfcs/0001-agentic-yield.md` (B19) pins: a harness pauses, asks,
  and replays — never a fabricated yes/no. `test/yield/run.sh` is the recorded
  harness fixture. Bash OFF is identity.
- `agentic-action-example.md` — Sprint 134's bare `agentic` action examples:
  typed function/method, shell function, executable script and native tool
  embedding through the existing handler context and governed chat invocation.
  `tools/agentic-example` is an example binary, not a new standard bashy verb.

- `philosophy.md` — **the thesis: LOCAL FIRST.** "bashy is all an agent needs" — the whole
  SDLC loop (issue → weave → gate → judge → dag) closes on ONE machine with NO network,
  and that claim is *enforced*, not asserted: `pkg/atlas/localfirst_test.go` fails the
  build if a loop verb starts declaring the `net` effect. The air-gapped room is a TEST,
  not a market (if it works there it works on the plane, in the outage, and on hotel
  wifi). Three pillars (compatibility → capability → agency — a DIFFERENT axis from the
  three substrates in §Name; pillars I+II both land in Classic), six venues (venue 1 is a
  complete product, not a fallback), and what the philosophy FORBIDS. Read before any
  feature that reaches for a hosted service.
- `TODO.md` — phase checklist + current PASS/FAIL/SKIP headline. Always read first.
- `sprint-355-core-optional-design.md` — four-tier one-download Bashy design:
  certifiable base, stable fence/CRUD core, first-party builtin records, and
  optional payloads; pins, collision rules, POSIX impact decisions, and
  migration from hardcoded polyglot/toolchain tables.
- `report-bash53-test-status.md` — per-fixture status snapshot from the bash 5.3 suite.
- `sprint-253-windows-locale-service-blocker.md` — Story #711's earlier
  fail-closed native-provider survey: MSYS/Cygwin service six corpus encodings
  but not Big5-HKSCS; Windows ICU has that converter but lacks POSIX messages.
- `plan-windows-wsl-locale-provider.md` — Story #711's production resolution:
  provision all seven corpus locales in Ubuntu/glibc under WSL, bridge them
  through a native PE provider, and fail closed when the prerequisite is absent.
- `handoff-bashy-2026-06.md` — most recent session-handoff notes (read when picking up cold).
- `bash-gap-analysis.md` — ungated bash semantics gap analysis behind the failing fixtures.
- `plan-bashy-drop-in.md` / `plan-cmd-bashy.md` / `plan-bash53-roadmap-agentic.md` — phase plans; each phase lands as a checkbox in `TODO.md`.
- `followup-signal-death-message-format.md` — #25/#26 merged conformant (gating correct); byte-exact stderr WORDING is a tracked non-POSIX-mandated follow-up + how to handle it in the POSIX conformance suites.
- `scope-jobcontrol-fc-behaviors.md` — feasibility scoping of the remaining POSIX-mode job-control (#23–27,#49) + fc (#54–57) behaviors: TRACTABLE vs VERIFY vs CEILING, with the next two-issue fleet round.
- `plan-dynvar.md`, `plan-error-format-pass.md`, `plan-punted-builtins.md` — scoped sub-plans for specific clusters of fixture failures.
- `json-output.md` — bashy's opt-in `set --json` / `declare --json` structured-output extensions.
- `plan-bashy-release-t0.md` — **`bashy release`**: the distribution verb (what bytes leave this machine, under what name — the one thing no orchestration verb owns). T0 = the local-first half in-process over `coreutils/pkg/release`: `bashy release --snapshot` builds → archives → checksums a `.goreleaser.yaml` subset and emits a `bashy-release-v1` ledger, with no network, no credentials and no tag. The whole GoReleaser CLI is NOT imported (measured: +77.3 MB, 277 new modules, 6 new MPL-2.0 deps); the tail (sign/sbom/publish/packages) stays binmgr-managed externals and is refused **by name** when a config declares it, never silently skipped. Records why the atlas group is `toolchains`, and why a snapshot's version is stated (`--version`) rather than guessed from a tag.
- `plan-merge-gate.md` — Sprint 850: the per-merge contained gate on the gate host (`bashy dag contained-gate`) and its poller (`tools/mergegate`, `bashy dag merge-gate`): why the dist preflight needs a four-repo source root, which git commands the poller is limited to, the ledger, and what is left for the gate host to prove. Operator guide: `tools/bashy-build/README.md` "Merge gate".
- `plan-self-build-dag-targets.md` — Sprint 227: the self-build path (image runner, roll, dist, receipt) as Bash# `dag.md` targets run by `bashy dag` instead of `#!` script chains; the step chains a dry run prints, the build context shared between steps, why `image-run` writes its exit status to a file, and what the preflight inventory reads now.
- `release-runbook.md` — Candidate/promotion handoff. Install channels (Homebrew/Scoop/winget) are not yet supported and are skipped; the channel sections are retained as future work.
- `plan-release-signing.md` — Sprint 407 sequence for native signing, signed-byte packaging, status receipts, and QA.
- `agent-bands-and-nicknames.md` — the shipped **band** (L1–L4 capability peg, normalized across providers — a vendor's own tier ladder is never mapped positionally) + **nickname** system on `bashy agent`/`bashy model`. Bands live on the model and are inherited by the agent; `--min-band N` selects a roster (`bashy meet start --min-band 3` seats its own table and reports who it skipped). Canonical model names are version-explicit (`opus5`) and the family name (`opus`) is a *derived* alias that re-points itself on release — so a record never rots. Nicknames are assigned deterministically from the binding (same agent, same name, every host). Rules: speak the alias, record the address; a binding is canonicalized however it was spelled; a derived name never shadows a declared one. Read before any fleet-registry / agent-selection / routing work.
- **`bashy craft` + `bashy define`** — the living skill graph and the
  what-is-this-word resolver, both in `coreutils/pkg/{craft,lexicon}`. `craft` is
  the layer OVER the skills catalog: `find` asks for a capability in plain words
  (matching on what a skill GUARANTEES, so a query resolves a skill whose prose
  never used those words), `compose` renders it on demand at a **band** (0 = a
  runnable script needing no model, 4 = pure intent), and `learn`/`facts`/`fold`
  accumulate what running things taught. `define` answers "what is this word on
  THIS system" across verbs, agent bindings, skills, env vars, local commands,
  path segments, interfaces and mounts — reporting a command's resolved path and
  an alias's expansion, and classifying a credential WITHOUT echoing it.
  bashy contributes `internal/agentos/learn.go`, the ExecHandler middleware that
  records what each successful invocation taught. Two rules that bite: `define`
  must never gain a subcommand (its argument is an arbitrary user token, so a
  subcommand steals that word — `bashy define study` once made "what is the word
  study" unaskable), and `lexicon emit` must never render a `Location` (paths
  carry the operator's home dir, and emit writes into committed files). Both
  ratcheted. Design of record: `../docs/skill-graph-design.md`.
- `bashy-invariant-core.md` — invariant command classes, source lookup, and commands JSON v2 field changes.
- `commands-utils-tools.md` — the command/util/tool vocabulary (Sprint 746): util = shell builtins + Bash# + POSIX 116 + the 14 core verbs (derived from the invariant class, GNU-only coreutils excluded); tool = everything else by source (core/optional/example/toolchain/custom); the yoke commands built in today; owner ruling 2026-11-28: target core verbs = `model tool agent commands help version`, the rest optional, `custom/` adapters only (umbrella Sprint 749, backlog).
- `command-atlas.md` — the Command Atlas: the multi-axis agent-facing catalog of the whole command surface (classical group + execution tier + capability + idiom axes). Tables live in `coreutils/pkg/atlas` (coverage-test-ratcheted against `tool.Names()`); the bashy merge layer is `internal/agentos/atlas.go`; views via `bashy commands --view class|tier|group|capabilities|effects|web|origin|posix|external|portable`, `--os <goos|any>` (default: this host) and `--portable` filters, `--tier/--group/--cap` filters, `--idioms`, `--atlas` (`bashy-atlas-v2`). Adding a verb/tool = add its atlas entry (the tests name what you forgot). **Since Sprint 167 (1.0.0) the default listing is featured-first** (35 featured in seven rows + visible extras + userland counts) and every record carries an `origin` (bash · gnu · unix · external · bashy, exclusive) plus a `posix` tag — the bashy-added group is the **yoke commands** (`commands` minus yoke = classic; yoke = built for agentic tools, and agentic ≠ needs a model — deterministic rungs count); Some yoke commands are **curated-hidden as `experimental`** (`curatedHiddenVerbs` in `agentos.go` — shims and dispatch untouched, `--all` lists them, a gate graduates them). `sandbox`/`peer` are the taught names of the hidden `podman`/`sphere`. See `command-atlas.md` §2.6. **Since Sprint 179 (2026-09-14) the operator can add commands of their own:** `bashy commands add|set|rm|edit|verify|show|list|schema` write a `kind: command` record (exec argv · pinned download · inline script; `BASHY_COMMANDS_DIR`/`_PATH`, no embedded ring) whose atlas entry is DERIVED (`atlas.RegisteredEntry`, origin `registered`) and which resolves through the innermost ExecHandler rung on both `wireExec` branches — POSIX and agentic alike, `VSC_PROFILE=cert` excepted — at the front door, and under `agentic` with the native rules; `internal/agentos/registered.go` is the index, the collision filter (a name bashy ships is refused by holder), and the rung. A CRUD word counts only when a NAME follows it; `command` is the hidden no-shim alias. See `command-atlas.md` §2.9 and the umbrella's `docs/bashy-commands-registry.md`.
- `space-time-advisor.md` — the shipped space-time advisor: non-intrusive error-time hints (cwd/network/compute/disk + doomed-loop + network-fingerprint host memory) that steer agentic tools off doomed retries. Self-contained feature doc (dimensions, env vars, `bashy-advice-v1` JSON schema, scope/non-goals).
- `today-supported-surfaces.md` — where Brief works (person-facing): supported in assistants that show web apps inline (ChatGPT, Claude: web, desktop and mobile); everywhere else bashy tools only, Brief as plain text; more surfaces later (Sprint 814). Per-vendor use of dhnt, for people and agents: kb page `use-dhnt-from-your-vendor-assistant`.
- `one-agent-control.md` — **the one control surface** every command that drives an agent CLI now steers through (`invoke` · `weave` · `meet` · `foreman`). `chat.Session` (Start/Say/WaitIdle/Turn) is the primitive — *Invoke is a question, Session is a conversation* — and it lives in `chat` because that is where `agentChildEnv` (secret scrub · single granted API key · shell-forcing · principal identity) lives. `agentpty` owns the wire (`TextFrame` = a sentence typed; `VerbatimFrame` = a keystroke), collapsing three divergent copies of one protocol. Why `meet --steerable` is a flag and not a default (a live turn under a THIRD-PARTY CLI has no boundary — it ends on silence, so it pays a quiet period out and a TUI startup in). **A tool that declares `events_arg:` escapes that**: it reports `turn.end` and bashy believes it, because that is a fact the agent asserted rather than a silence bashy interpreted — today only `ycode` does (see `first-party-harness.md`). Also: `foreman interrupt` (ESC as a real keystroke) — a queued message never reaches an agent stuck in a tool loop, because it reads its queue only between turns and that turn is never going to end. Read before any steering / `say` / `tell` / agent-launch work.
- `activity-events.md` — **the shared activity-event contract**: one compact envelope
  (`bashy-activity-v1`), one interest-routing matrix, one delivery path onto bashy#10's
  EXISTING durable notification and wake primitives — no second mailbox. The envelope
  CANNOT carry a body (there is no body field; 96-byte caps; control characters and
  credential prefixes refused; closed action/status vocabularies), and the event id is a
  time-free hash because a clock in a key degrades at-least-once to once-per-retry.
  Routing is by named relationship only, reported with the delivery, in a fixed
  precedence (mention > assignment > ownership > subscription > dependency > membership);
  reads are never broad-broadcast; the actor is never a recipient. Delivery is
  journal → publish → wake, in that order, so a failed wake costs latency and never the
  event; coalescing and rate limiting DEMOTE, NEVER DROP. Package
  `internal/agentos/activity`, verb `bashy activity`, adapter API consumed by bashy#11.
  Read before wiring any subsystem to notify anybody.
- `plan-inbox-windows-notifications.md` — Sprint 379 / Story 412: missing-store ancestor watch reproduction, direct-store registration fix, and native test evidence.
- `unified-inbox.md` — **`bashy inbox` is the one receive-side view** over MB, Meet boards, Bus notifications, and stable role addresses. It adds no store, preserves per-source cursors, watches all sources, and injects one budgeted block only at verified Bashy-owned turn boundaries; externally-started sessions remain explicit pull-only.
- `cross-session-messaging-sendmessage-and-mb.md` — Claude Code `SendMessage` (live, Claude-only, wakes a session) vs bashy `mb`/`inbox` and the sprint card (durable, cross-vendor): how release train 2 used both, the observed timeline (cross-session sends from 2026-11-12), and the rules that follow.
- `chat-interactive-launcher.md` — **`bashy chat` as the governed front door** for launching a third-party agent CLI *interactively*: the tool's NATIVE UX (agentpty's raw-mode local-TTY passthrough, not a bashy REPL) but with the fleet-selected model, full `agentChildEnv` governance, and a live-sessions registry (`~/.bashy/sessions/`) that makes the launched agent ADDRESSABLE — `chat sessions`/`steer`/`interrupt`/`attach`, later coach/meet. Selection: `--agent NICK` (specific) or `--band N`/`--tool T` (any operable one, reusing `SeatByBand`). `invoke` stays the one-shot (*Invoke is a question, Session is a conversation* — finally implemented). ycode is special-cased (already bashy-native → just launches it with the resolved `--model`). Companion to `one-agent-control.md`. Read before any interactive-launch / session-registry / chat-mode work.
- `unified-agent-assignment-visibility.md` — **`bashy agent` is the canonical live-work view.** Every managed launch, including short one-shot invoke work, publishes room membership while live; the roster reconciles room, weave, and sprint state without duplicates and exposes named/ad-hoc attribution to humans and JSON consumers. Read before changing any agent launch or assignment surface.
- `absence-of-evidence.md` — **the day's real product, and the codebase's characteristic failure.** SEVEN instances in one day of ONE shape: *a success state reached by the absence of evidence.* Declared fields nothing writes (`ConversationMessage.Usage`, `ExemptFromMasking`, `StreamOptions`, `SessionTotalCost`, 3 config fields), caps that bind and exit 0, a pricing fallback that bills an unknown model at Claude's rate. Every one produced a PLAUSIBLE ANSWER THAT WAS NOT TRUE, and four of them nearly got recorded as facts about a MODEL. Also: the four times my own instruments lied (`cmd | head && echo OK` chains off head's exit; `rm` on a receiver's open file; a bad `pgrep` pattern; an OTLP receiver silently dropping span events). Read before trusting any green check.
- `agentic-history-and-space-graph.md` — **the shipped agentic replacement for the `history` builtin, and the entity graph learned from it.** Two planes from one observation at the ExecHandler seam: TIME (`pkg/execlog`, every dispatched command, ordered, prunable) and SPACE (`pkg/spacegraph`, hosts/endpoints/accounts and the relations between them, bi-temporal, `0600`, **no export path — every node is identity**). `graph learn` pipes what the corpus supports into kb as **candidate** pages carrying an ADDRESS into the stream, not a copy; `graph evidence` walks it back, and reports honestly when the records have been pruned (the claim outlives its evidence). Load-bearing rules: time is never in a key (put a clock in one and the store silently fills with n=1 singletons); FAILURE TEACHES NOTHING (a transport failure is unattributed — correction is by supersession on positive evidence); every read verb prints its coverage. **Read `../docs/knowledge-substrate-reconciliation.md` first** — it demotes these two from "stores" to a stream and a view, with kb as the one truth.
- `observability.md` — the shipped OTel plane. bashy could RUN a collector (`bashy otel`) and fed it NOTHING — it was the one tier of the whole stack missing from the umbrella's `service.name` set. Two primitives, chosen from what six hours of debugging could not see: **Provenance** (a value next to WHERE IT CAME FROM — the only bug caught by a signal was caught by `from_provider=false`) and **BoundHit** (a limit records when it BINDS — especially when the run recovers). Plus a span per command at the ExecHandler chokepoint, including the EXIT CODE. Stack trimmed 286 MB → 109 MB (−61%) by going stores-only: jaeger (2,240 deps) → the OTel trace store, perses (1,478) → vmui, collector (833) → three proxy map entries, prometheus (556) → the OTel metrics store. Pure standard OTEL env vars; unset endpoint is a total no-op; `cmd/bash` links none of it.
- (umbrella) `docs/bashy-action-model.md` — the action contract: skill, agent, command and script are one `run(input) → output | error` shape; tool is the executor, model a resource; the `kind: skill` record rule and the generic `--set`/`schema` CRUD contract behind `bashy skill|tool|model|agent`.
- `audit-log.md` — the shipped compliance audit trail: a tamper-evident, hash-chained, secret-redacted record of every dispatched command with agent attribution and Command-Atlas effects (`bashy-audit-v1`; NIST AU-3/AU-9). Opt-in via `BASHY_AUDIT`, off by default, never in `cmd/bash` / `--posix`. Read side is `bashy inspect audit {status,tail,verify,export,path}`; core is `coreutils/pkg/policy/audit`, the ExecHandler middleware is `internal/agentos/audit.go`. Records; does not block (policy engine) or contain (OS sandbox) — the un-bypassable record of the agentic+interactive command path, composes with auditd/EDR. Deferred: OTel export, signed checkpoints, gitleaks-grade redactor.
- `fips-140.md` — the shipped FIPS 140-3 build mode: `make build-fips` (`GOFIPS140=v1.0.0`) builds both binaries against the Go Cryptographic Module (CMVP #5247); Go cryptography without BoringCrypto; Darwin releases still link the inherited-signal C constructor via CGo. Use `GODEBUG=fips140=on` (the build-fips default — keeps `md5sum` working), NOT `fips140=only` (rejects MD5) for a general shell. State surfaced in `bashy inspect doctor` and `bashy inspect context --json` (`runtime.fips140`). A FIPS-built `bin/bash` still passes 86/86. Pairs with the audit log for the FedRAMP/CMMC procurement story.
- `plan-bashy-ask-human-input.md` — **`bashy ask`**: get an ad-hoc value from the
  HUMAN from inside an agent session, over a channel the agent does not own
  (controlling terminal → GUI askpass → out-of-band rendezvous), returning a PATH
  rather than the value. Exists because a command run by an agentic CLI does not
  own its stdin or stdout — measured: Claude Code `setsid`s its children, so
  `/dev/tty` is ENXIO and the obvious implementation cannot work. Replaces the
  `/tmp/x` habit. Engines are `coreutils/pkg/{ctty,ask}`; bashy contributes the
  four registration points. Design of record: `../docs/bashy-ask-human-input-design.md`.
- `bash.md`, `agentic-extensions.md` — background references, not active plans.

POSIX-conformance frontier (the active layer now that bash-5.3 is 86/86 — driven via `suites.md` + `dag.md`):

- `plan-posix-conformance.md` — plan of record for the POSIX-mode conformance push (the differential suites + yash scoreboard).
- `conformance-statement.md` — the standing conformance claim; `shell-conformance-comparison.md` / `cross-shell-conformance-baseline.md` — bashy vs other shells.
- `posix-mode-behaviors.md` — catalogued `--posix` behaviors; `builtin-vs-external-conformance.md` — builtin/external divergence notes.
- `posix-cert-handoff-runbook.md`, `posix-cert-preflight-status.md`, `fidelity-ceiling-assessment.md` — VSC-PCTS certification runbook + status + the hard-ceiling assessment.
- `yash-conformance-gap.md` — the yash-scoreboard failure analysis behind the headline number in `docs/TODO.md`.
- `zsh-scoreboard.md` — the zsh Tier-0 own-suite baseline (`make test-zsh`, `tools/ztst` runner); INFO metric, not a gate.
- `chunked-fleet-conformance-plan.md` — the chunked/fleet/container conformance lanes in `dag.md` (`test-bash-chunks*`, `yash-chunks*`): chunk count is a corpus property pinned in a committed manifest, and the authoritative run stays single-host + unchunked (`make test-bash-gate` runs both modes serially in sealed images) — campaign mode never speaks for it.
- [Bash 5.3 sealed gate evidence](plan-bash53-gate-evidence.md) — provenance, fixture-name baseline comparison and targeted validation for the two-mode release gate.
- `isolated-test-lanes.md` — the multi-agent container/runbook: weave workspace → lane → independent OCI container/result namespace; public self/Bash53/Yash commands, private POSIX A/B/C/D lanes, repeated-profile concurrency, swappable base-image adapters, capacity, status, and cleanup.
- `repair-profiles.md` — Sprint 549 Story 3070 (S549.R4a): `ci/repair-profiles.dag.md` + `tools/repairprofile` — one command per core component (bashy, outpost) runs its full repair profile natively on the host it runs on and writes the `bashy-repair-profile-v1` evidence the `src pr` repair gate consumes; killed/partial/truncated runs never pass, the GPL fixtures come from the SHA-pinned offline cache, uutils only in the Linux oci lane (skipped-lane wording, never pass).
- `ci-failure-autorepair-plan.md` + `config/ci-failure-fixer.env` + `scripts/ci-failure-{router,fixer,gate}.sh` — the `.github/workflows/ci-failure-report.yml` lane that routes a CI failure to a **fixer** run (the band-selected agent that repairs one failing gate — a lighter role than the SDLC `conductor`, which is the escalation target for a fix that needs orchestration).
- `bashy-v1.0.0-readiness.md` — the release-readiness ledger.
- `agent-adoption/matrix.md` — which agentic CLIs are verified running on bashy as their shell (the `force-agent-shell` skill's evidence base).
- `first-party-harness.md` — **why ycode is in the fleet, and what it actually buys; also the "Genie preview workflow" (install, pick a model, one-turn task, preview-tier meaning; `scripts/genie-preview-workflow.sh`).** All four "still owed" items shipped 2026-07-14. The differentiator is NOT that it wins a bake-off (it lost — slowest, most code): it is the **event channel**. `--events` emits `turn.start`/`tool.call`/`turn.end` as NDJSON on both the one-shot and TUI paths, so a turn's end is a FACT THE AGENT REPORTS rather than a silence bashy interprets (`WaitIdle`, 25s). `turn.end.text` equals `--print` stdout exactly. Not yet reached: server mode (the agent loop lives in the server process, which never sees the client's `--events`). Read before any harness-selection or `chat.Session` work.
- `plan-agent-harness-positioning.md` — gap analysis and phased plan for positioning
  bashy as a **harness kit**, not a privileged Go-coded harness: governed substrate,
  conductor, authoring kit, and bidirectional peer. Records the plain-bash worked-loop
  gate, the later Bash++ port, and why front-door verbs need the same P0 governance seam
  as shell-resolved commands.
- `plan-bashy-llm.md` — P0.5 design of record for the missing stateless model-call
  primitive: one JSON request/response, model resolution through the fleet catalog,
  Ollama + OpenAI-compatible T0 providers, no tool execution, and record/replay. Read
  with the positioning plan before any native model-call or harness-authoring work.
- `band-ladder.md` — **the L1–L4 ladder across every provider**, with the two open questions now ANSWERED by running both as conductors: `gemini3.1` demoted L3→L2 (9.4× repeat ratio, never converged — a coder, not a lead; confound recorded), `deepseek-v4-pro` CONFIRMED L3 (1.2×, decomposed and delegated unprompted). The loop metric — total tool calls ÷ distinct — is the cheapest conductor health check there is. Read before any band re-peg or conductor selection.
- `fleet-live-verification.md` — `bashy agent verify --live`: why a STRUCTURAL check (both halves of a binding resolve in the catalog) is not evidence that an agent can speak, and how five dead bindings hid behind one that looked healthy. The origin of "a verifier that passes on the ABSENCE of a known failure is not a verifier."
- `harness-ab-deepseek.md` — **the three-harness A/B** (ycode vs opencode vs aider, one model, one task, one gate). All three converge; the differences were in the HARNESS, and two were ours. Headline finding: **all three exit 0 when they fail** — a harness's exit code carries no information, so run the gate. Also why aider is retired from the API-key lane (it cannot discover the files a task needs — architecture, not quality) and why opencode is KEPT (the cross-check against a first-party bug). Read before any harness-selection or fleet-routing decision.

Per-fixture cluster analyses + blocker ledgers (snapshots — diff line-counts and PASS/FAIL claims in them are dated, re-measure before trusting):

- `ARITH-ANALYSIS.md`, `ARRAY-ANALYSIS.md`, `ASSOC-ANALYSIS.md`, `DBG-SUPPORT-ANALYSIS.md`, `NAMEREF-ANALYSIS.md`, `NEWEXP-ANALYSIS.md` — failure-cluster breakdowns for the named fixtures.
- `NEWEXP-RESIDUE-R2.md`, `ERRORS-ANALYSIS-R2.md` — round-2 residue analyses.
- `ERRORS-BLOCKERS.md`, `HEREDOC-BLOCKERS.md`, `HISTORY-BLOCKERS.md`, `QUOTEARRAY-BLOCKERS.md`, `VARENV-BLOCKERS.md` — per-fixture blocker ledgers.

Weave-round verification + retro reports (historical, not load-bearing):

- `QA-REPORT-R10.md`, `JUDGE-REPORT-R6.md`, `JUDGE-REPORT-R7.md`, `SPRINT-R10-RETRO-DRAFT.md`.

- [`claim who` — the four-source path-owner join](plan-claim-who.md) — composes coord claims, live room cwds, weave holders and unpushed-commit trailers into one honest answer, plus the roster's new `cwd` field.

- [Product startup signal contract](plan-startup-signal-contract.md) — pinned runtime overlay, asynchronous ignore scope and deterministic gates.

- [Sprint 413 sprint watch / inbox-ack diagnostics](plan-sprint-413-sprint-watch-inbox-ack-diagnostics.md) — why `sprint --watch` and `inbox-ack` exited 1 with no stderr, the bashy half of the sprint tree's self-reporting contract, explained watch exits, and the yoke stale-heartbeat render patch reported for integration.
- [Prima first-party CMake build](plan-prima-verified-build.md) — pinned MIT source, four hosted targets, dependency audit and exact signed artifact contract; runtime CI evidence pending.
- [Shared fork-build-sign pipeline](plan-shared-fork-build-pipeline.md) — `builds/render.sh` renders every verified-build fork from one `tool.env` + shared skeleton; `builds/check.sh` is the regenerate-and-diff gate.
- [The `go` build kind and the Go service declarations](plan-builds-go-kind-services.md) — `builds/_shared/kinds/go` (pinned setup-go from the upstream go.mod, upstream CGO per leg, reproducible ldflags, reachability-gated govulncheck) and the victoria-logs/metrics/traces, gitea, kopia and zot declarations; why the Windows legs are blocked (act_runner and seaweedfs are no longer — see the second-forge plan below).
- [OTel store fork CI: one shared egress verdict, and pins that clear govulncheck](plan-otel-store-fork-ci-green.md) — `builds/_shared/egress-verdict.sh` (AF_UNIX is local IPC) + `SHARED_FILES`, the OTel store pin bumps to v1.154.0/v1.53.0/v0.12.0, and the gated `GO_TOOLCHAIN_SECURITY_OVERRIDE`.

- [A second forge, bare release tags, and the module half of the security override](plan-builds-second-forge-and-module-overrides.md) — `UPSTREAM_TAG_FORM` (seaweedfs tags bare `4.48`), a derived non-GitHub forge that `git clone`s the pinned tag (act_runner lives on gitea.com), and `GO_SECURITY_OVERRIDES` with its go.mod-diff gate; the `builds/seaweedfs` and `builds/act_runner` declarations.
- [An audit toolchain of its own, and the EOL-minor security override](plan-builds-audit-toolchain-and-eol-minor.md) — `GO_AUDIT_TOOLCHAIN` (the audit tools' own pin, because govulncheck v1.9.0 needs go>=1.26), `GO_SUPPORTED_MINORS` and the EOL-minor shape of `GO_TOOLCHAIN_SECURITY_OVERRIDE`, the go/toolchain directive gate, and `GO_AUDIT_TAGS` with the audit scoped to the shipped package; the gitea, zot and kopia declarations.
- `public-claims-evidence.md` — current public-claim sources, platform boundaries, yash measurement units, registry counting rule, and RC recheck commands (Sprint 379 B6).

- [Prima two-rank timeout](plan-prima-two-rank-timeout.md) — candidate -4 authenticated evidence, bounded producer diagnostics and required first-party shutdown repair; gate remains red.

- [Official Ollama runner recipe plan](plan-official-ollama-runner-recipe.md) — Sprint 436 source pin, native matrix and release holds.

- [Official Ollama native gate plan, Story 1920](plan-ollama-native-gate-1920.md) — hosted protocol, confinement and evidence; dev-host limited to harness validation.

- [Ollama compiler evidence repair, Story 1927](plan-ollama-compiler-evidence.md) — compile-time content capture, native Windows compiler discovery, diagnostic uploads and bounded validation.

- `local-multimodal-model-hardware.md` — Sprint 382 Story 356: measured per-model memory, elapsed-time, and admission matrix (Qwen3-VL 8B vision/text, FLUX.2/ACE-Step/Wan2.2 storage admission, Whisper, SAM2), windows-host AMD/no-CUDA negative admission, editor coexistence arithmetic, recommended host/fallbacks, license posture, and the built-in MCP no-prerequisite rule.

- [Sprint 446 schema and vocabulary audit](sprint-446-schema-lint.md) — derived Cobra flag metadata, report-only common-options lint, and Part B verification.

- `plan-sprint-446-s6-adapt.md` — S6 native invocation adapters, validation evidence and S2/S3/S19 integration limits.
- `plan-sprint-446-s19-graph-streams.md` — S19 bashy-graph-v1 `--json` for sprint/todo/agent/claim/mb/meet and `-` address input on sprint claim and mb send.

- `database-memory-recipes.md` — Sprint 453 recipes: `db caps`/MCP discovery, the eight-category capability table, complete Bash scripts for the SQL lifecycle and lexical `kb memory`/`kb context` in both storage modes, owner sessions, epoch-fenced holds, and advisory vs enforced boundaries.
- [setup.md](setup.md) — set up a new Windows/macOS/Linux machine: manual or AI agent, local or remote

- [WebM/Opus transcription adapter plan and outcome](plan-transcribe-webm-opus.md) — S503 bounded synchronous demux, exact Pion codec, fixture gates and native acceptance boundary.
- [Matrix chat Cloudbox account shim](plan-matrix-chat-cloudbox-shim.md) — S513.4a appservice-scoped `@cb_` accounts, vault-held credentials, shim contract and gate status.
- [Relative script operands](plan-s531-relative-script-operand.md) — S531 story 2840 cwd resolution, focused red/green evidence and pending native Windows reproduction.
- [Desk family look](plan-desk-family-look.md) — S537.D1 launcher-derived kit tokens, family accents, one app shell + renderer for every desk tool, contracttest kit conformance and light/dark gallery.
- [Desk viewer](plan-desk-viewer.md) — S537.V1 view-only books of agent reports: template + JSON data (never HTML) through the kit renderer, sprint/session books, changed-since-previous highlight, self-contained export, contracttest ViewOnly.
- [Layer delineation](plan-layer-delineation.md) — A Classic (bash+coreutils, certification candidate) · B Bash#/fenced runtimes · C Yoke; stories L1–L5, S561 freeze lifted

- [Current POSIX campaign status](vsc-pcts-run-status.md) — S561 full-run evidence, 67 residual non-passes and S571 authority/manual-resolution ownership.

- [Hello World shaping plan](plan-hello-world-shaping.md) — minimal example and Sprint 564 acceptance fixture.

- [Software shaping validation follow-up](plan-shaping-validation-followup.md) — Sprint 579 carries H5/H7 unchanged from implementation Sprint 564.

- [Sprint 816 T3 chat plan](plan-s816-t3-chat.md) — visible on-behalf attribution and family conversation summaries.

- [Artisan starter plan](plan-artisan-starter.md) — examples/artisan, the craft-led creator starter beside the storefront.
- [Brief: the person's side of every starter](plan-today-person-side.md) — starter receipts kept in the person's bashy home, listed by apps orders and Brief.
- [Pi Roam and dhnt bashy, side by side](pi-roam-comparison.md) — feature comparison (2026-12-22), with the sources.
- [Shopify Shell and dhnt bashy, side by side](shopify-shell-comparison.md) — feature comparison (2026-12-23), with the sources.
