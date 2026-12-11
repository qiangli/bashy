---
id: 01a25d3c-f9de-761e-9b40-b454bf82fa75
seq: 90
form: page
type: runbook
title: Create a shapeable app from a brief that works out of the box like the starters
description: 'Turn a short brief into a shapeable app with bashy as the only tool, in one pass and with few questions: answer five questions from the brief, meet the starter bar (content as data, a JSON view for agents, CRUD per record kind checked by the caller''s facet, dhnt.order/v1 receipts, every facet declared with the unused ones dormant and activated by one wish, Today rows per facet, a CLI verb for every operation so MCP comes with it, tests, sample content so it works on install), copy the nearest starter (artisan, professional, storefront, household, club) or start from bashy app new, verify each item, report the choices — WHEN a person or their agent asks for a new app, site, tool, sign-up sheet, booking or ordering page, group app or business app (keywords: new app, create app, starter, scaffold, shapeable, shaped app, app new, shape wish, source, install, cli parity, mcp, receipt, agent-first, out of the box, rod not fish)'
tags:
    - shaping
    - apps
    - starters
    - agent-first
status: validated
evidence: '2026-12-10 Sprint 824: bar items 14-18 (contract, perspective, owner decisions, view, open) added; all five starters meet them (contracts pass, shape-lint clean). 2026-12-09 Sprint 823 B3: a fresh agent with no other context built a community-garden volunteer-shift app from a one-line brief using only this page (route B, club copy), facet blueprint with a dormant lead group, records API, Today rows; every step-4 check passed (8 N/A). Its findings were fixed the same day (bashy 3541866e): source copies README and command, commands add synopsis, shape status --user, both retry-id styles, facet checks via standalone visitor and facet tests, BASHY_HOME not HOME in CLI tests.'
source:
    tool: claude-b7b0218e
created: "2026-12-09T23:56:46Z"
updated: "2026-12-10T10:30:00Z"
---

Goal: any bashy user, through their agent, turns a brief ("a sign-up sheet for our picnic", "an app for my tutoring", "a shared app for our band") into a shapeable app: it runs on the owner's host, people see it as pages, agents use it through a command (and so through MCP), and the owner keeps changing it by shaping. bashy is the whole tool: every step below is a bashy command.

Wishes (route A, and every change after the first build) need a shaping agent on the console: see [[give-your-console-a-shaping-agent-byok]] or [[get-a-free-ai-agent-with-bashy-no-account-no-key]]. Route B builds without one.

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
3. **Data is first-class CRUD**: every record kind the app keeps has `GET`/`POST /api/<kind>` and `PATCH`/`DELETE /api/<kind>/<id>`, each allowed or refused by the caller's facet (item 12). A visitor action may also have its own route, `POST /api/<action>`, safe to retry (the caller's `id` returns the same answer for the same request and is refused for a different one). Every refusal says how to fix it.
4. **Receipts**: an action the owner must act on returns a `dhnt.order/v1` receipt (`schema`, `id`, `kind`, `status`, `created_at`, optional `slot`, `lines`, `currency`, `total_cents`).
5. **The owner's side is protected**: in the console the app knows each caller's facet from the console (headers `X-Bashy-Facet`, `X-Bashy-Principal`, `X-Bashy-Groups`, trusted only when `BASHY_APP_ADDR` is set); run standalone, a passcode from an environment variable makes the owner and the headers are ignored. Writes take JSON bodies; page forms carry a signed token; records are saved with a temporary file and a rename.
6. **Pages are one view**: nothing is possible only through a page.
7. **Every operation has a CLI verb, so MCP comes with it**: `bashy <app>` is a `.bsh` file whose `~~~skill as guide` fence documents a verb for every operation the app has, visitor and owner alike, `install` and `source` included. An operation without a verb is a missing feature, even when the brief only describes pages. No separate MCP tool is written: a registered command is already an MCP tool. Visitor verbs print the receipt and keep it in `${BASHY_HOME:-$HOME/.bashy}/apps/orders/`; owner verbs accept `--passcode-stdin` (MCP passes no environment).
8. **Consent stays with the person**: a spending action takes the person's approved limit (`max_cents`) and refuses above it; the app never collects payment.
9. **Tested**: server tests, and a CLI test that runs the real command through every verb.
10. **Shapeable**: registered as a shaped app with one app-wide data directory (`"data": "app"` in `shaped.json`, so what a visitor sends reaches the owner); later changes are wishes with preview, approval and undo.
11. **Works out of the box**: it ships with sample content, so right after `bashy APP install` (route A: `bashy app new`) the pages render, the JSON view answers and the first visitor action returns a receipt, with nothing else to set up. Through the console the owner needs nothing more; standalone, the owner's side refuses until the passcode is set, and the error says how (`--passcode-stdin` for the command).
12. **Every facet exists, at least as a blueprint**: `cmd/server/facets.json` declares the facets in order (owner; each owner-defined member group, such as admin or contractor; member; visitor) with each one's create/read/update/delete letters per record kind, and the visitor options the owner offers. Facets the brief does not need are `dormant`: they answer as their fallback and name the wish that activates them, and activating one changes only its status. A refusal says who the caller is and how the operation becomes possible.
13. **Plugs into Today**: `GET /today.json` returns `{"schema":"dhnt.today.app/v1","rows":[{id,title,count,next}]}` for the caller's facet (a dormant facet gets its fallback's rows), and `bashy APP today` prints the same; `bashy today` shows the rows in its Apps section.

14. **Judged by a contract**: `spec/CONTRACT.md` (conform format: one `### ID` per assertion, a console block with `--json` output, `exit:`) covers every verb, the facet refusals, the agent document and the Today rows; `spec/features.yaml` maps each feature to its assertions and `spec/dag.md` has the lifecycle steps (source, build, test, install, run); `starter.yaml` names it as `base_contract`. Every starter ships one: copy it with the starter and edit it with the app. After every approved wish the contract still passes.
15. **Producer and consumer are declared**: `facets.json` carries a `perspective` map, `{"producer": [owner and the roles acting for the owner], "consumer": [those the service serves]}`, and `/<app>.json` tells the caller its side in `you.perspective`. Producers shape and offer the app; consumers use it and shape only their own view (the visitor options and their view file).
16. **Owner decisions go through the chain of command**: a request the owner must decide (confirm a booking, accept an inquiry) is listed at `GET /decisions.json` (`dhnt.decisions/v1`: id, title, options, recommend, fields such as `total_cents=N:cents`) and answered at `POST /decisions/{id}` with `{"option": ID}`, owner only. The bashy console raises each one to the owner's chain and posts the answer back. The owner decides by default; `facets.json` `"decisions": {"at": ROLE}` delegates them to a role the owner scoped to the app (`bashy team add ROLE --reports-to steward --scope app:APP`). The professional starter is the reference (`cmd/server/decisions.go`).
17. **A view comes free**: `bashy APP show --json` prints the agent document, so `bashy show-app APP --view` renders the app for any assistant and `--open` puts it in the desk viewer; no page is needed for that.
18. **Open, not closed**: a new operation is a new verb in the `.bsh` (register a separate tool with `bashy commands add`); a third-party service or runtime is reached only from a Bash# fenced block in a skill-script, and every package it uses is pinned in the app's `go.mod`/`go.sum`. The server stays Go.
19. **Data and view are separate**: every operation yields data (items 6, 7 and 17), and a page, a card in an assistant's chat or a `show-app` rendering is a view drawn on the receiving side from that data. What crosses between hosts, through the gateway and between vendors' assistants is data (a JSON result, a receipt, a candidate, a request), never one person's rendered page. A member who shapes their own view changes nobody else's view and needs no approval; a change to the shared data or the shared behaviour goes to the owner's approval line. Full shaping needs the member's own host; from a phone a wish or an approval can become a request to the owner.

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

Every starter carries the facet blueprint (bar item 12); club is the reference: read its `cmd/server/facets.go`, `facets.json` and `facets_test.go` first. Keep the facets the brief needs active, rename the groups to the brief's roles, and leave the rest dormant.

A person's own summary across apps is not a new app: it belongs in `bashy today`, which already lists the receipts a person keeps (bar item 7).

Then rename everything the starter is called, with the brief's own words: the record kinds and verbs follow the brief (a tutor's "questions" and `ask`, not the starter's "inquiries" and `inquire`), the same word in `facets.json`, the API routes, the CLI and the contract. The places to rename:

- `go.mod` (the module), `starter.yaml` (`binary`, the data file), `site.json` (the title), `spec/dag.md` (the build, test, install and run targets);
- the `.bsh` file name and every name inside it, including its `files=(...)` list, the environment variables (`PRO_PASSCODE`, `PRO_URL`, `PRO_APP`, `PRO_ROOM` become `APP_PASSCODE` and so on), the owner's sign-in user, and the default port;
- the server: the agent document's path and schema (`/pro.json` and `dhnt.professional/v1` become `/APP.json` and `dhnt.APP/v1`; the starters' agent documents are `/artisan.json`, `/pro.json`, `/catalog.json`, `/household.json` and `/club.json`), the top-level JSON key, the default data directory (`.professional`), the passcode variable, the sign-in user, the port and the page titles;
- the README: rewrite it for the new app, recording the five answers, your choices, the verbs and the facets;
- `spec/CONTRACT.md` and `spec/features.yaml`: keep the copied assertions as the pattern (server start and stop, one per verb, the facet refusals, the agent document, Today, the decisions), change names, data and expected output, pick a port and an assertion prefix of your own so it never collides with the starter's, and add one assertion per requirement the brief adds. `bashy conform spec check DIR/spec` prints nothing and exits 0 when the spec is sound.

Keep `shaped.json` as it is (`cmd/server`, `-addr`, `-data`). The app is its own module with the standard library only; never import another starter. Read the copied README first: it is the worked example for the rest of this route.

### B2. Put the content in the data file

Replace the starter's data file (`cmd/server/<name>.json`) with the owner's content, using generic sample values until the owner gives real ones. The copied tests and contract assert the sample content (ids, names, prices, counts, open slots derived from the hours): change them together with the data, one kind of content at a time, so a red test always points at one change. Add a field when the brief needs one; the server reads the file at start, so the owner changes content by editing data, not code.

### B3. Agents first: the JSON view and the receipt

- `GET /<app>.json` returns everything a visitor's agent needs, with a versioned schema name (`dhnt.<app>/v1`), what remains (stock, open slots, spots left), the terms, and the URLs of the actions. It never contains another person's contact details.
- Each visitor action is `POST /api/<action>` with form fields. Retries are safe, one of two ways: the caller sends an `id` (64 hex characters), and a repeat with the same id and request returns the same answer while the same id with a different request is refused (artisan, professional, storefront); or the id is derived from the request itself, so answering again updates the same record (club: event plus member).
- An action the owner must act on returns a `dhnt.order/v1` receipt: `schema`, `id`, `kind` (request, booking, inquiry, rsvp...), `status`, `created_at`, optional `slot`, `lines`, `currency`, `total_cents`. That shared shape is what lets `bashy apps orders` and `bashy today` show it to the visitor.
- Every refusal says how to fix it (which field, which limit, where to read the current state).
- Payment, approval and identity stay with the person: take a `max_cents` the person approved and refuse anything above it; never collect payment in the app.

### B4. Facets: who may do what

Edit `cmd/server/facets.json`, not code: the record kinds, each facet's letters from `crud` per kind, which facets are dormant (with a fallback and the activation text), and `visitor_options`. `facets.go` reads the caller from the console's headers (only when `BASHY_APP_ADDR` is set) or, standalone, from the passcode, and every route checks `allow(kind, op)`. Writes take JSON bodies, so a browser on another site cannot submit them; page forms carry a signed token (a random key when there is no passcode). Records are saved with a temporary file and a rename, so a crash never leaves half a file. Add `GET /today.json` with the rows each facet should see in Today.

### B5. Pages are one view of the same data

`cmd/server/pages.html` renders the same records for people. Nothing is possible only through a page: every page action has an API route and a command verb (B6). Keep the pages plain so shaping can change them later.

### B6. The command: one .bsh file is the CLI, the skill and the MCP tool

The renamed `.bsh` starts with a `~~~skill as guide` fence that describes every verb, then implements them:

- `install [APP]` registers the app (`bashy app add APP --type shaped --source DIR`); `source DIR` copies it for changes.
- Every other verb talks to the console's copy once the app is registered (`http://127.0.0.1:22749/APP`, `--app NAME`, `$BASHY_CONSOLE_URL`), else to a standalone server (`--url`); through the console the owner needs no passcode.
- `list KIND` reads any record kind the caller's facet may, `today` prints the Today rows, and `options [set ID...|clear]` keeps a visitor's chosen options in their own bashy home.
- One verb per visitor action and per owner action, so the command covers everything the pages and API do.
- A visitor verb prints the receipt and keeps a copy in `${BASHY_HOME:-$HOME/.bashy}/apps/orders/<id>.json` with a `shop` field set to the app's URL (copy the `keep` helper from any starter).
- An owner verb reads the passcode from its environment variable, or from standard input with `--passcode-stdin`: an MCP tool call passes arguments and standard input but not environment variables.
- Use bashy's own `fetch`, `jq` and `sha256sum`, and end every error with the next command to run.

Make it callable as `bashy <app>` on the owner's host:

```sh
bashy commands add APP --set exec.0=bashy --set exec.1=--bashsharp --set "exec.2=DIR/APP.bsh" \
  --set "synopsis=One line: what the app does, for agents" \
  --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net
```

The synopsis is the description agents see for the MCP tool. The command and app registries live in the user's own config (`~/.config/bashy`), whatever `BASHY_HOME` says, so a test must not register into them. A new bashy home gets `bashy today` and `bashy apps` from the defaults: run `bashy-defaults apply` once.

### B7. Test what you claim

- Server tests (`cmd/server/main_test.go`) on a fixed clock: pages render, an action persists, a retry returns the same receipt, a wrong passcode is refused, limits are enforced.
- A CLI test (`cmd/server/cli_test.go`) runs the real `.bsh` through every verb against a test server, with `BASHY_HOME` set to a temporary directory (never `HOME`: a fresh `HOME` rebuilds the Go caches, over 1 GB), and checks the kept receipt. A stand-in for the console (strip the mount, set the facet headers) lets it run the verbs as each facet.
- `bashy dag -f spec/dag.md test` runs both; `bashy dag -f spec/dag.md build` builds `bin/<app>`. The CLI test runs every verb and takes minutes on a busy machine; pass `-timeout 20m` to `go test` there.
- The contract: register the command first (B6) so `bashy APP` resolves, then `bashy conform run spec/CONTRACT.md --dir DIR`. Before registering, put a small `bashy` wrapper on the PATH for the run (`--path WRAPDIR`) that runs `bashy --bashsharp DIR/APP.bsh "$@"` when its first argument is `APP` and the real bashy otherwise. With `--fresh-home`, keep the Go caches: run it as `GOCACHE=$(go env GOCACHE) GOMODCACHE=$(go env GOMODCACHE) bashy conform run ... --fresh-home`.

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

Start with `bashy shape-lint DIR` (seconds, no server: it checks bar items 7, 12, 13, 14, 15 and 18 statically and names each fix). Run each check that applies (route A: 1, 2, 6, 7, 10, 11, 13 and the brief) against the running app (`bashy app list` shows its URL) and fix by a wish or in the source before calling it done. URL is the app's address, APP its command.

| Bar | Check |
|---|---|
| 1, 10 | `bashy app show APP` says type shaped; `bashy shape status APP --user os:$(id -un)` shows the owner's active version |
| 2 | `bashy APP show --json \| bashy jq .schema` prints `dhnt.APP/v1` (it reads the app's agent document, wherever B1 put it); no contact of another person in it |
| 3, 4 | send one visitor action twice (with the same `--id` where the command takes one): the same receipt both times; a bad field is refused with the fix |
| 5, 11 | right after install: pages render, the JSON view answers, a visitor action returns a receipt; an owner verb through the console works without a passcode, and standalone without the passcode is refused and names `--passcode-stdin` |
| 3, 12 | through a local console you are always the owner, so check the other facets two ways: against a standalone server (no passcode, so you are a visitor) `bashy APP list KIND --url URL` for an owner-only kind and a write on it are refused with the reason; and the app's facet tests (`go test -run 'Facet\|Blueprint\|Dormant' ./...`) prove each facet and that a dormant facet's refusal names the activating wish. `/APP.json` reports `you.facet` |
| 13 | `bashy APP today` prints rows for your facet; `bashy today` shows them under Apps |
| 6, 7 | `bashy APP --help` lists a verb for every action the pages offer; run each one |
| 7 | after a visitor verb, `bashy apps orders` lists its receipt and `bashy today` counts it |
| 8 | a spending action above `max_cents` is refused |
| 9 | `bashy dag -f spec/dag.md test` passes, the CLI test included (route A: the app's own checks pass on `bashy shape approve`) |
| 14 | `bashy shape-lint DIR` is clean, then `bashy conform run spec/CONTRACT.md --dir DIR` passes every assertion (with `--fresh-home`, keep the Go caches as B7 shows) |
| 15 | `/APP.json` as a visitor has `you.perspective` `consumer`; as the owner, `producer` |
| 16 | after a visitor action the owner must decide, `/decisions.json` (owner) lists it, a visitor is refused, and posting `{"option":"confirm"}` settles the record |
| 17 | `bashy show-app APP --view` prints a title, your side and a table per list |
| 18 | `bashy shape-lint DIR` reports no fence or pins error |
| brief | one check per requirement the brief adds |

Report to the owner what the app does, the five answers and the choices you made, and the result of each check, failures included.

## Guardrails

- CLI parity holds for the app's whole life: a wish that adds an operation adds its command verb (and its test) in the same change, or it is not approved.
- Every route ends in the same place: a shaped app on the owner's console, a JSON view and a command for agents, pages for people. A route that skips the agent surface is not done.
- When visitors send things the owner acts on, take route B or adopt its parts: a from-scratch version loses the receipt shape, the retry rules and the facet checks that the starters already test.
- Never trust facet headers outside the console: a standalone server ignores them, since anyone could send them.
- Change a running app by wishes, not by editing files behind the gate, so every change has a preview, an approval and an undo.
- No separate MCP tool and no new protocol: the command is the interface, and MCP comes with it.
- One store for what a person sent: the visitor's receipts go to `apps/orders`, never to a store of the app's own on the visitor's host.
- Roles stay generic (owner, member, visitor). Data stays on the owner's host; nothing goes to a hosted service.
- Do not add payment, accounts or messaging unless the brief asks; each is a shaping step later.
- Keep it small: one data file, one server, one command. A second app is a second copy, not a shared library.
