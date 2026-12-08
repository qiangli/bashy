---
id: 01a24071-d52b-7c4c-969b-8880397f2ef2
seq: 56
form: page
type: runbook
title: Add an agentic tool to bashy
description: 'Take a vendor agentic tool bashy does not support yet from nothing to a verified connection: scope its native tools, add one catalog row and one surface profile per native surface, run the schema test, wire the remote and local doors (bashy install-agent AGENT --all or a new writer row), pair first, climb the L0-L5 verification ladder, run the per-surface pilot checklist, and re-check monthly with vendor-recheck. OpenAI and Anthropic are the worked defaults. WHEN adding a new vendor tool, or piloting the next vendor such as Google or Meta tools (keywords: add tool, new vendor, catalog, connect_recipes, surfaces, not_targeted, install-agent, pilot, vendor-recheck, L0, L5)'
tags:
    - vendor-gateway
    - mcp
    - connect
    - catalog
    - pilot
status: candidate
evidence: 'Sprint 785 R7 (story 919a92067146): catalog header and R1 surfaces/not_targeted rows in internal/agentos/connect_recipes.yaml, bashy connect --gateway --list and bashy install-agent --help --all read from HEAD 7b6a7eec; schema and writer tests named from connect_gateway_test.go and installagent tests.'
source:
    tool: muse-wonder-n
    episode: ep-02eac6e2a51cfd5a
    parent_episode: ep-b7b018a2789b3da7
created: "2026-12-04T09:45:31Z"
updated: "2026-12-04"
---

# Add an agentic tool to bashy

Use this page to take one vendor agentic tool that bashy does not support yet
from nothing to a verified connection, with no new vendor-specific code. The
worked defaults already in the catalog are OpenAI and Anthropic; they are
examples of the shape, never the list of supported vendors. The next pilots
that follow this page are Google's tools and Meta's tools.

Everything you add is data first: one catalog row, one surface profile per
native surface, and — only where a local writer is missing — one writer row.
Differences between vendors live in that data. If a step seems to need a code
branch on a vendor name, stop: that is a catalog field you have not written
yet, not a new code path.

Names used below: `VENDOR` is the new lowercase catalog key (one word, as in
the existing keys printed by the list command), `AGENT` is the vendor's own
terminal-agent command name, `YYYY-MM-DD` is today's date, and "the person's
computer" is the machine the person owns or can reach, by role — never record
a machine name, account name, home path or credential in the catalog, this
page, or a commit.

Linked pages own their procedures; this page links them and does not copy
them:

- Doors, consent and the read-only verification prompt:
  [[kb:connect-vendor-agent-uis]]
- Pairing, in order, with the three account states:
  [[kb:pair-first-then-connect-your-assistant]]
- Desktop apps per system:
  [[kb:install-a-vendor-assistant-s-desktop-app-dots-duet-spark-muse-an]]
- Adding and using a third-party app through bashy:
  [[kb:add-your-apps-from-your-assistant]]
- The map, for a person starting from nothing: [[kb:start-here]]

## 1. Decide which of the vendor's tools are in scope

Target only the vendor's **native** tools, and among them the latest ones
that are unlikely to be retired soon:

- its own terminal agent;
- its own desktop app, with each distinct mode (for example a chat mode and
  an agent mode) as its own surface;
- its web chat, in a browser (a browser is a general tool, so web chat
  counts as native);
- its own mobile apps.

Not in scope: the vendor's agent hosted inside a third-party product (an
editor extension, a chat-app integration, an office add-in), the vendor's own
browser extension if it admits no third-party server, legacy or superseded
install routes, deprecated transports, and preview features. A tool that
does something well on the far side of the gateway (an editor's debugger,
say) can still be reached later as an app through the app bridge; it is not
a surface here.

For every tool you exclude, add one `not_targeted` row in the catalog
(step 2) with a `reason` from the closed list the schema accepts —
`third-party host`, `superseded`, `deprecated`, `closed` or `preview` — plus
`verified` and at least one vendor `sources` URL. An exclusion with no row is
a decision nobody can re-check.

## 2. Add the catalog row and one surface profile per native surface

Edit `internal/agentos/connect_recipes.yaml` in the bashy repository. Read
its header comments first; they define each block. Copy the shape of an
existing worked-default row (OpenAI's or Anthropic's assistant and
terminal-agent rows) and change only the facts. One row per tool, keyed by
`VENDOR`, with at minimum:

```yaml
VENDOR:
  title: <the tool's public name>
  level: L0
  kind: assistant        # or cli, ide, desktop, service
  level_note: 'Catalog facts recorded; no live connect claimed. Docs YYYY-MM-DD.'
  settings: <vendor URL where the person adds a connector, if any>
  reference: <the vendor's own MCP or connector documentation URL>
  surfaces:
    - id: web            # terminal, desktop-chat, desktop-agent, web or mobile
      door: remote       # local, remote or both
      elicitation: unverified   # form, form+url, none or unverified
      cards: unverified         # yes, no or unverified
      push: "no"                # yes, preview or no
      install: <one sentence: how bashy is added on this surface>
      verified: docs YYYY-MM-DD
      sources: [<vendor documentation URL that says the above>]
  not_targeted:
    - tool: <each excluded tool from step 1>
      reason: third-party host  # closed list in step 1
      verified: docs YYYY-MM-DD
      sources: [<vendor documentation URL>]
```

Rules for every fact:

- Every block carries `verified` (`docs YYYY-MM-DD` from vendor
  documentation, `live YYYY-MM-DD` only after a real run) and `sources`
  (the vendor's own pages first). A fact with no source does not go in as a
  guess.
- Where the vendor's pages do not say, write `unverified` in the fields
  that allow it (`elicitation`, `cards`), `unknown` where the existing
  blocks use it (`free_tier.custom`, a desktop block's `local_mcp`), and
  leave an optional block out rather than inventing it. Silence recorded
  honestly is data; a confident guess is a bug the next pilot inherits.
- Add the other blocks the header describes when the vendor has them:
  `cli` (the vendor CLI's own add command, or its settings file, server map
  and entry), `steps` (the person's clicks in the vendor's settings UI),
  `free_tier` (whether a free account may add a custom connector),
  `automation` (whether bashy may drive the settings UI under the vendor's
  terms — only `ui: allowed` may set `browser: true`), `desktop` (the
  vendor's desktop app per operating system, `status: none` where there is
  no build) and `launch` (where the tool's own UI opens, from a live check
  only).
- One surface profile per native surface from step 1 — no more, no fewer.
  A surface the vendor has that you omit will never be piloted; a surface
  you invent will fail the pilot.

## 3. Run the schema test

```sh
GOWORK=off go test ./internal/agentos/ -run 'TestGatewayConnectCatalogSurfaceSchema|TestGatewayConnectCatalogLevels|TestGatewayConnectCatalogList' -count=1
bashy connect --gateway --list
bashy connect --gateway --list --json
```

The test refuses unknown surface ids, doors, elicitation, cards, push and
`not_targeted` reasons, missing or malformed `verified` dates, and sources
that are not URLs. Fix the data until it passes; do not relax the test. The
list must print `VENDOR` with its surfaces and its `Not targeted:` rows. This
is verification level L0 (step 6).

## 4. Wire the two doors

There are exactly two doors. A surface uses one or both, as its profile
says; the endpoint and consent rules for both are in
[[kb:connect-vendor-agent-uis]], and the desktop-app facts per system are in
[[kb:install-a-vendor-assistant-s-desktop-app-dots-duet-spark-muse-an]].

- **Remote connector — web, desktop and mobile.** The vendor's cloud calls
  the hosted gateway, so this door works with no program installed on the
  person's computer beyond the browser or app itself. Connect with:

  ```sh
  bashy connect --gateway VENDOR          # guided sheet or browser assist
  bashy connect --gateway VENDOR --guide  # the copy sheet only
  ```

  The person makes every trust, sign-in and approval decision; the agent
  never types or stores their credentials.
- **Local server — the terminal agent (and any desktop surface whose
  profile runs local servers).** The tool starts `bashy mcp serve` over
  stdio on the person's computer. Where an install writer exists, one
  command wires shell, local server, inbox hook and the bashy skill after
  one consent listing the changes:

  ```sh
  bashy install-agent AGENT --all --dry-run   # print the changes, write nothing
  bashy install-agent AGENT --all             # one consent, then wire
  bashy install-agent AGENT --all --check     # each part: wired, missing or not supported
  bashy install-agent AGENT --all --uninstall # remove exactly what --all added
  ```

  `bashy install-agent --help` lists the agents that have writers, and
  `bashy install-agent AGENT --mcp --dry-run` prints the exact local-server
  entry a writer would write. When both doors end up present, `--check`
  says so in one line and names how to prefer the local one; it never
  touches the person's account or connector settings — that choice is the
  person's, in the vendor's settings. Note that `--all --check` cannot yet
  see a connector synced from the person's vendor account (it reads the
  local config only), so absence of the two-doors line is not proof there
  is one door.

Where no writer exists (`install-agent: no MCP config writer for "AGENT"`,
or `AGENT` absent from `agentAllSpecs`), add one writer row — data-shaped
code in the one existing place, `internal/agentos/installagent.go`:

1. In `mcpWriters()`, add the `AGENT` key. If the vendor reads a JSON
   settings file with a top-level server map (the common shape), reuse
   `jsonMCPWriter(name, pathFn, serverFn, root)`: `pathFn` returns the
   vendor-documented config path for user and project scope, `serverFn`
   returns `stdioMCPServerEntry(...)` with only the extra entry fields the
   vendor's schema declares, and `root` carries only top-level keys the
   vendor's schema requires. If the vendor's own CLI adds servers, follow
   the existing CLI-backed writer instead, and record that same command as
   the catalog row's `cli.argv` with `{endpoint}` where the URL goes.
2. In `agentAllSpecs`, add the `AGENT` row listing only the parts the tool
   actually supports from `shell`, `mcp`, `hooks`, `skill`, with the
   vendor-documented `SkillRoot`. A part with no writer stays out of the
   row; `--all --check` then reports it `not supported` instead of guessing.
3. Only if the shell wiring itself is new, add the shell installer beside
   the existing ones in `agentInstallers()` (reuse the PATH-shim installer
   when the tool spawns a bare shell name). Nothing anywhere else branches
   on the vendor's name.
4. Prove it with the existing tests, extended with the new agent's entry
   shape in `internal/agentos/installagent_mcp_test.go`:

   ```sh
   GOWORK=off go test ./internal/agentos/ -run 'TestInstallAgentAllTableMatchesWriters|TestInstallAgentMCP|TestInstallAgentAll' -count=1
   bashy install-agent AGENT --all --dry-run
   bashy install-agent AGENT --all --check
   ```

   `TestInstallAgentAllTableMatchesWriters` fails until the parts table
   and the writers agree, which is the check that the row is complete.

## 5. Pair first

Before any surface can reach an app, the person's computer is paired with
the person's own account. Follow [[kb:pair-first-then-connect-your-assistant]]
in order — install, pair, connect — and come back here only when that page's
read-only `hosts` check shows a paired host online. If it shows no host
paired, or the paired host offline, do exactly what that page says for that
state and stop; no surface result recorded against an unreachable host
counts at any level below.

## 6. Climb the verification ladder, L0 to L5

Claim only the level you have evidence for, and record it in the catalog
row: `level:` plus a `level_note` that says what was checked, on which
surface, with its date. Never advance a level on a plan or a screenshot of
a settings page. These are the catalog's `level` meanings, the same ones
every existing row and `level_note` uses:

| Level | Meaning and evidence required |
|---|---|
| L0 | Catalog: facts recorded with sources and dates. The schema test passes and `bashy connect --gateway --list` prints the profiles and exclusions (steps 2–3); no live connect claimed. |
| L1 | Connects: the person adds the endpoint and the tool calls a bashy tool — the live read-only `hosts` check. Ask the connected tool to list the person's bashy hosts (read-only) and report exactly what it returned, per [[kb:connect-vendor-agent-uis]]; a paired host shows online. "Tool not available" means installed but not signed in — finish the sign-in, do not record a pass. |
| L2 | Zero-touch: connected in one step — install link, CLI command, plugin or guided sheet — shown on a fresh host. |
| L3 | In-chat UI: MCP Apps cards render, shown by a live render check. |
| L4 | Collaboration: its users take part in cross-vendor circles — rooms, share-docs, approvals, `next_steps`. |
| L5 | Listed in the vendor's own directory, only with the owner's explicit approval. |

## 7. Run the pilot checklist on every surface

The person does consent clicks only; the agent does the rest and records
what actually happened. For each surface profile, in the surface's own UI:

- [ ] **Connect** through the door its profile declares (step 4), with the
      host paired and online (step 5).
- [ ] **Call a tool**: the read-only `hosts` check, then one real tool
      call. The `hosts` check passing is the L1 evidence (step 6); record
      the dated result.
- [ ] **Approval by declared capability, with the fallback**: trigger one
      consequential action. It must be approved by the capability the
      profile declares (`elicitation: form` or `form+url`); if that prompt
      does not appear, complete it through the digest-bound `approve`
      fallback and record which path actually happened — the declared value
      in the profile changes only when a live run proves a different one.
      This is a pilot result, not a level: record it as its own dated
      result in `level_note`.
- [ ] **One third-party app through bashy alone**: add one of the person's
      everyday apps once, following [[kb:add-your-apps-from-your-assistant]],
      then use it from this surface. No other install and no hand-edited
      config; anything that needed one is a failed pilot item with the
      reason recorded, not a workaround. This too is a pilot result, not a
      level: record it as its own dated result in `level_note`.
- [ ] **Higher levels, only where claimed**: L2 shown on a fresh host,
      L3 by a live card render, L4 by taking part in a cross-vendor circle,
      and L5 only with the owner's explicit approval (step 6). Record each
      only with that evidence.

Record each dated result where the next pilot will find it:

- in the surface profile: `verified: live YYYY-MM-DD` once that surface
  has a live result (leave `docs YYYY-MM-DD` until then);
- in the catalog row: advance `level:` only to a level whose step 6
  evidence exists, and rewrite `level_note` as one dated sentence per
  surface — what passed, what fell back, what failed and why, including
  the approval and third-party-app pilot results above as their own dated
  results;
- a surface that admits no third party today stays at its recorded level
  with the reason in `level_note`; it is recorded, never worked around.

Re-run the schema test (step 3) after recording; the catalog is the pilot
report.

## 8. Re-check monthly with vendor-recheck

Vendor pages move; the catalog is only as good as its dates. Once a month,
and whenever a vendor announces a change to a targeted or excluded tool.
`vendor-recheck` is the skill-script in `examples/vendor-recheck`; where
`bashy vendor-recheck` is not registered on the machine, run that script
directly from the bashy source checkout instead:

```sh
bashy vendor-recheck --json > vendor-recheck-YYYY-MM-DD.json
bashy vendor-recheck --previous vendor-recheck-PREVIOUS.json --json > vendor-recheck-YYYY-MM-DD.json
bashy vendor-recheck            # the same report as Markdown
# when `bashy vendor-recheck` is not registered:
bashy --bashsharp examples/vendor-recheck/vendor-recheck.bsh --json > vendor-recheck-YYYY-MM-DD.json
```

The command is read-only: it fetches every catalog source, reference and
desktop download URL, flags facts as `CHANGED`, `UNREACHABLE` or `STALE`
(verified more than 31 days ago), and prints suggested catalog edits for a
person or agent to review — it never edits the catalog itself. Review each
flag against the vendor's current pages, update the fact and its `verified`
date (or write `unverified` where the vendor has stopped saying), re-run
the schema test, and keep the JSON report so the next run can compare
content digests. A fact nobody has re-checked is a fact at L0, whatever
level the row claims.

## Done means

- [ ] Scope decided; every excluded tool has a `not_targeted` row with a
      reason, a date and a vendor source.
- [ ] One catalog row, one surface profile per native surface, every fact
      sourced and dated or honestly `unverified`.
- [ ] Schema test green; the list prints the new vendor.
- [ ] Both doors wired as the profiles declare; `--all --check` green
      where a writer exists, or the writer row added and its tests green.
- [ ] Host paired first; L0–L5 claimed only with the step 6 evidence.
- [ ] Pilot checklist run per surface; dated results recorded in the
      catalog, with the approval and third-party-app results as their own
      dated entries in `level_note`; one third-party app used through
      bashy alone.
- [ ] First `vendor-recheck` JSON report saved for next month's compare.
