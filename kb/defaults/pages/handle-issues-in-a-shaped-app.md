---
id: 01a2547c-94f7-7789-9ad8-dc4590c13719
seq: 65
form: page
type: runbook
title: Handle issues in a shaped app
description: Enable site issue intake, seat an admin for triage, write owner rules and reply to reporters.
tags:
    - shapeware
    - triage
status: candidate
source:
    tool: codex-gpt6.2-sol-o
    episode: ep-1cc77ca766c54a62
    parent_episode: ep-35da20fe1fe1b1b6
created: "2026-12-08T07:09:40Z"
evidence: '2026-12-08: last revised in bashy 0d6325be (triage --from feedback:APP runs team-triage; its tests at that commit).'
---

# Handle issues in a shaped app

1. Set `"visitor_questions": true` in the site's `site.json`. Add a current contact to the app's edit scope with `bashy shape scope set edit --app APP --email EMAIL`. The site MCP sends questions to the first eligible admin. A `site_request` with kind `bug` or `feature` also files a todo in the app owner's personal store. An out-of-scope member wish goes to the owner's queue as a feature.
2. Seat an admin in the request chain. For a host-wide role, run `bashy team add admin:autofix --reports-to steward --scope host --decides triage` and `bashy team assign admin:autofix --to AGENT`. Put the intake agent's role under `admin:autofix` with `bashy team add INTAKE_ROLE --reports-to admin:autofix --scope host`, then assign it with `bashy team assign INTAKE_ROLE --to INTAKE_AGENT`. Check the serving identity's chain with `bashy team chain`. The first eligible seat on that chain decides triage. Review requests with `bashy approve list`.
3. Write the app's owner rules in `${BASHY_HOME:-$HOME/.bashy}/shape/APP/rules.yaml`. Use the `triage` section for defaults and the `rules` section for delegated approvals. A rule has an `id`, a `match`, and an `allow` role. Match on kind, tier, source, or labels. An optional `limit` names a numeric field, a maximum and a unit. Use `bashy approve inspect` to review a request before deciding it.
4. The app's issues live in its own list, beside the rules: `bashy todo --app APP list`. `bashy team-triage setup APP` seats the admin and writes starter rules; the seat holder runs `bashy team-triage run APP` (from `bashy schedule` for unattended use). After verifying the outcome, close the todo with a reporter-facing resolution using `bashy todo --app APP resolve ID "Resolution text"`. The site reporter can read the reply with `site_request_status` and the original `request_ref`. Members and owners also receive an inbox message.

One triage role covers every source. `bashy triage --from gh:OWNER/REPO` or `--from room:CHANNEL` files raw queues into the auto-issue-resolution epic; `bashy triage --from feedback:APP [--dry-run]` decides already-filed app feedback by running `bashy team-triage run APP` under the owner's rules (delegate, park or escalate). `bashy team-triage setup APP` seats the chain's triage seat (`admin:autofix`) and, when the `auto-issue-resolution` workflow exists, links the same holder as that workflow's `triage` role, so filing and deciding stay with one holder.
