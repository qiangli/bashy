---
id: 01a25d3c-f9de-761e-9b40-b454bf82fa75
seq: 90
form: page
type: runbook
title: Create a shapeable app from a brief that works out of the box like the starters
description: 'Turn a short brief into a shapeable app with bashy as the only tool, in one pass and with few questions: answer five questions from the brief, meet the starter bar (content as data, a JSON view for agents, retry-safe API routes, dhnt.order/v1 receipts, a protected owner side, a CLI verb for every operation so MCP comes with it, tests, sample content so it works on install), copy the nearest starter (artisan, professional, storefront, household, club) or start from bashy app new, verify each item, report the choices — WHEN a person or their agent asks for a new app, site, tool, sign-up sheet, booking or ordering page, group app or business app (keywords: new app, create app, starter, scaffold, shapeable, shaped app, app new, shape wish, source, install, cli parity, mcp, receipt, agent-first, out of the box, rod not fish)'
tags:
    - shaping
    - apps
    - starters
    - agent-first
status: candidate
evidence: '2026-12-09: five starters built to this bar in bashy examples (artisan, professional, storefront, household, club; bashy 4eb62e89, 178f7d32, ae21787f, 1d7bb26d), each with a CLI test through every verb; commands checked against bashy --help (app new, app add, shape wish/diff/preview/approve, commands add, <starter> source).'
source:
    tool: claude-b7b0218e
created: "2026-12-09T23:56:46Z"
---

Goal: any bashy user, through their agent, turns a brief ("a sign-up sheet for our picnic", "an app for my tutoring", "a shared app for our band") into a shapeable app: it runs on the owner's host, people see it as pages, agents use it through a command (and so through MCP), and the owner keeps changing it by shaping. bashy is the whole tool: every step below is a bashy command.

Wishes (route A, and every change after the first build) need a shaping agent on the console: see [[give-your-console-a-shaping-agent-byok]] or [[get-a-free-ai-agent-with-bashy-no-account-no-key]]. Route B builds without one.

**Known gaps (2026-12-09, not validated yet).** The starters meet this bar when run as a standalone server (`bin/<app> -data DIR`, the command's `--url`). Installed in the console (`bashy APP install`), they keep data per person, so a visitor's action does not reach the owner. The console passes who the caller is but not their relationship, and the command still targets the standalone port. Every app must also carry a facet blueprint (visitor, owner and member facets such as admin or contractor declared, with the unused ones dormant and activated later by one wish), and must plug into Today. Until the plan `docs/plan-one-app-every-facet.md` in the dhnt umbrella lands, run multi-person apps standalone and say so in the report.

## 1. Turn the brief into five answers

Answer these yourself from the brief; where it is silent, take the nearest starter's choice. Do not send the owner questions to fill gaps: build, then report the choices (step 4) so the owner corrects them with one wish each. Ask (`bashy ask`) only what a person must decide: money, credentials, who may see private data, go or no-go. Record every choice in the app's README.

1. **Owner**: who runs it (a person, a business, a group's organizer).
2. **Visitors**: who else uses it, and whether there is a public view at all (public, members only, or private to the owner's group).
3. **What visitors send**: requests, bookings, orders, RSVPs, sign-ups. Each one that the owner must act on gets a receipt.
4. **What the owner manages**: lists, statuses (open, confirmed, done...), capacity, members.
5. **Content**: everything the owner will edit (profile, offers, services, events, hours). It goes in one data file, never in code.

## 2. The bar every app meets

Whatever route builds it, the finished app works like the shipped starters (artisan, professional, storefront, household, club) and meets every requirement in the brief. These are implicit requirements: the brief never has to state them, and the builder adds them without being asked. Each line is checked in step 4.

1. **Content is data**: what the owner edits lives in one data file, read at start.
2. **Agents first**: `GET /<app>.json` (schema `dhnt.<app>/v1`) gives a visitor's agent everything it needs, including what remains (stock, slots, spots), the terms and the action URLs, and never another person's contact details.
3. **One API route per action**: `POST /api/<action>`, safe to retry (the caller's `id` returns the same answer for the same request and is refused for a different one). Every refusal says how to fix it.
4. **Receipts**: an action the owner must act on returns a `dhnt.order/v1` receipt (`schema`, `id`, `kind`, `status`, `created_at`, optional `slot`, `lines`, `currency`, `total_cents`).
5. **The owner's side is protected**: a passcode from an environment variable; owner API routes take JSON bodies; owner forms carry a signed token; records are saved with a temporary file and a rename.
6. **Pages are one view**: nothing is possible only through a page.
7. **Every operation has a CLI verb, so MCP comes with it**: `bashy <app>` is a `.bsh` file whose `~~~skill as guide` fence documents a verb for every operation the app has, visitor and owner alike, `install` and `source` included. An operation without a verb is a missing feature, even when the brief only describes pages. No separate MCP tool is written: a registered command is already an MCP tool. Visitor verbs print the receipt and keep it in `${BASHY_HOME:-$HOME/.bashy}/apps/orders/`; owner verbs accept `--passcode-stdin` (MCP passes no environment).
8. **Consent stays with the person**: a spending action takes the person's approved limit (`max_cents`) and refuses above it; the app never collects payment.
9. **Tested**: server tests, and a CLI test that runs the real command through every verb.
10. **Shapeable**: registered as a shaped app; later changes are wishes with preview, approval and undo.
11. **Works out of the box**: it ships with sample content, so right after `bashy APP install` (route A: `bashy app new`) the pages render, the JSON view answers and the first visitor action returns a receipt, with nothing else to set up. The owner's side refuses until the passcode is set: the server's error names the variable, the command's names `--passcode-stdin`.

The brief can add requirements; it cannot remove these. A requirement the bar does not cover (a field, a limit, a schedule) gets its own check in step 4.

## 3. Choose the route

| The brief | Route |
|---|---|
| Anything people or their agents use together: offers, orders, requests, bookings, RSVPs, sign-ups, shared lists, members | **B. Copy the nearest starter** (the default) |
| One page that only shows something, with no action anyone sends | **A. Blank page, then wishes** |
| The app must be judged by `bashy conform`, or rebuilt by other agents from a spec | **C. Spec first** (then B to build) |

Default to B, even when no starter is an exact fit: copying the closest one meets the whole bar on the first run, and the differences are a few edits. Route A reaches the bar only through many wishes, so keep it for pages that show and take nothing. Brief-to-running-app takes one pass in route B; do not stop to ask between steps.

## Route B: copy the nearest starter

### B1. Copy

| The brief is mostly... | Copy | Command |
|---|---|---|
| a creator's work, offers with quantities, followers | artisan | `bashy artisan source DIR` |
| services, credentials, bookable time slots, inquiries | professional | `bashy professional source DIR` |
| a catalog, pickup orders, visit days | storefront | `bashy storefront source DIR` |
| a private group's shared lists and chores | household | `bashy household source DIR` |
| members, events with capacity and RSVPs, news | club | `bashy club source DIR` |

A person's own summary across apps is not a new app: it belongs in `bashy today`, which already lists the receipts a person keeps (bar item 7).

Then rename: the Go module in `go.mod`, `binary` and the data file in `starter.yaml`, the build and test targets in `spec/dag.md`, the title in `site.json`, the `.bsh` file and every name inside it. Keep `shaped.json` as it is (`cmd/server`, `-addr`, `-data`). The app is its own module with the standard library only; never import another starter. Read the copied README first: it is the worked example for the rest of this route.

### B2. Put the content in the data file

Replace the starter's data file (`cmd/server/<name>.json`) with the owner's content, using generic sample values until the owner gives real ones. Add a field when the brief needs one; the server reads the file at start, so the owner changes content by editing data, not code.

### B3. Agents first: the JSON view and the receipt

- `GET /<app>.json` returns everything a visitor's agent needs, with a versioned schema name (`dhnt.<app>/v1`), what remains (stock, open slots, spots left), the terms, and the URLs of the actions. It never contains another person's contact details.
- Each visitor action is `POST /api/<action>` with form fields. Retries are safe: the caller sends an `id` (64 hex characters) and a repeat with the same id and the same request returns the same answer; the same id with a different request is refused.
- An action the owner must act on returns a `dhnt.order/v1` receipt: `schema`, `id`, `kind` (request, booking, inquiry, rsvp...), `status`, `created_at`, optional `slot`, `lines`, `currency`, `total_cents`. That shared shape is what lets `bashy apps orders` and `bashy today` show it to the visitor.
- Every refusal says how to fix it (which field, which limit, where to read the current state).
- Payment, approval and identity stay with the person: take a `max_cents` the person approved and refuse anything above it; never collect payment in the app.

### B4. The owner's side

The owner's pages and API sit behind a passcode from an environment variable (Basic Auth). Owner API routes take JSON bodies, so a browser on another site cannot submit them; owner forms in pages carry a signed form token. Records are saved with a temporary file and a rename, so a crash never leaves half a file.

### B5. Pages are one view of the same data

`cmd/server/pages.html` renders the same records for people. Nothing is possible only through a page: every page action has an API route and a command verb (B6). Keep the pages plain so shaping can change them later.

### B6. The command: one .bsh file is the CLI, the skill and the MCP tool

The renamed `.bsh` starts with a `~~~skill as guide` fence that describes every verb, then implements them:

- `install [APP]` registers the app (`bashy app add APP --type shaped --source DIR`); `source DIR` copies it for changes.
- One verb per visitor action and per owner action, so the command covers everything the pages and API do.
- A visitor verb prints the receipt and keeps a copy in `${BASHY_HOME:-$HOME/.bashy}/apps/orders/<id>.json` with a `shop` field set to the app's URL (copy the `keep` helper from any starter).
- An owner verb reads the passcode from its environment variable, or from standard input with `--passcode-stdin`: an MCP tool call passes arguments and standard input but not environment variables.
- Use bashy's own `fetch`, `jq` and `sha256sum`, and end every error with the next command to run.

Make it callable as `bashy <app>` on the owner's host:

```sh
bashy commands add APP --set exec.0=bashy --set exec.1=--bashsharp --set "exec.2=DIR/APP.bsh" \
  --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net
```

### B7. Test what you claim

- Server tests (`cmd/server/main_test.go`) on a fixed clock: pages render, an action persists, a retry returns the same receipt, a wrong passcode is refused, limits are enforced.
- A CLI test (`cmd/server/cli_test.go`) runs the real `.bsh` through every verb against a test server, with `BASHY_HOME` set to a temporary directory, and checks the kept receipt.
- `bashy dag -f spec/dag.md test` runs both; `bashy dag -f spec/dag.md build` builds `bin/<app>`.

### B8. Run it, then shape it

`bashy <app> install` (or `bashy app add APP --type shaped --source DIR --label "Label"`) puts it on the owner's console. From then on, changes are wishes (`bashy shape wish APP "..."`, then preview and approve, as in route A), not hand edits: the console serves the committed revision of its managed checkout. A change made by hand in another folder goes in through the gate with `bashy shape wish APP --from DIR`; see [[add-a-practice-app-and-update-a-shaped-app-s-base]].

## Route A: a blank page, then wishes

1. `bashy app new NAME --label "Label" --tip "One line"` creates one empty page with a contract and a smoke check, registered as a shaped app.
2. Describe the app in small wishes, one capability each, in the order a user needs them: `bashy shape wish NAME "Show a sign-up form with name and contact; list who signed up"`.
3. For each candidate: `bashy shape diff NAME`, `bashy shape preview NAME`, then `bashy shape approve NAME` or `bashy shape reject NAME`. Approve only what you previewed.
4. A show-only page still meets the bar items that apply: its content in one data file (1), a JSON view of it (2), and a command with a `show` verb (7), wished for in that order and quoting B2, B3 and B6. If the brief turns out to need actions anyone sends, stop and take route B: wishing receipts, retries and passcodes in piece by piece is the back-and-forth route B avoids.
5. `bashy shape status NAME` and `bashy shape history NAME` show the active version and how to go back (`bashy shape restore`).

## Route C: spec first

When the app must be judged by `bashy conform` or rebuilt by another agent, write its shapeware spec from the five answers before building, then build it by route B: [[shapeware-spec-from-plan]] from the brief and your recorded choices, or [[shapeware-lift-app]] from the finished app; the builder's side is [[shapeware-source-from-spec]]. Run the spec's contract against the app after every approved wish.

## 4. Verify the bar, then hand it over

Run each check that applies (route A: 1, 2, 6, 7, 10, 11 and the brief) against the running app (`bashy app list` shows its URL) and fix by a wish or in the source before calling it done. URL is the app's address, APP its command.

| Bar | Check |
|---|---|
| 1, 10 | `bashy app show APP` says type shaped; `bashy shape status APP` shows the active version |
| 2 | `bashy fetch --json=false URL/APP.json \| bashy jq .schema` prints `dhnt.APP/v1`; no contact of another person in it |
| 3, 4 | send one action twice with the same `--id`: the same receipt both times; a bad field is refused with the fix |
| 5, 11 | right after install: pages render, the JSON view answers, a visitor action returns a receipt; an owner verb without the passcode is refused and names `--passcode-stdin`, and with it it works |
| 6, 7 | `bashy APP --help` lists a verb for every action the pages offer; run each one |
| 7 | after a visitor verb, `bashy apps orders` lists its receipt and `bashy today` counts it |
| 8 | a spending action above `max_cents` is refused |
| 9 | `bashy dag -f spec/dag.md test` passes, the CLI test included (route A: the app's own checks pass on `bashy shape approve`) |
| brief | one check per requirement the brief adds |

Report to the owner what the app does, the five answers and the choices you made, and the result of each check, failures included.

## Guardrails

- CLI parity holds for the app's whole life: a wish that adds an operation adds its command verb (and its test) in the same change, or it is not approved.
- Every route ends in the same place: a shaped app on the owner's console, a JSON view and a command for agents, pages for people. A route that skips the agent surface is not done.
- When visitors send things the owner acts on, take route B or adopt its parts: a from-scratch version loses the receipt shape, the retry rules and the passcode handling that the starters already test.
- Change a running app by wishes, not by editing files behind the gate, so every change has a preview, an approval and an undo.
- No separate MCP tool and no new protocol: the command is the interface, and MCP comes with it.
- One store for what a person sent: the visitor's receipts go to `apps/orders`, never to a store of the app's own on the visitor's host.
- Roles stay generic (owner, member, visitor). Data stays on the owner's host; nothing goes to a hosted service.
- Do not add payment, accounts or messaging unless the brief asks; each is a shaping step later.
- Keep it small: one data file, one server, one command. A second app is a second copy, not a shared library.
