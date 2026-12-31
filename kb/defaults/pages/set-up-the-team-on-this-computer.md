---
id: 7ea4b799-af33-44c5-918a-860267db67b7
seq: 97
form: page
type: runbook
title: 'Set up the team on this computer'
description: 'Preview and apply a starting chain of command (supervisor, manager, builder, assistant) from the active fleet with `bashy team setup`, undo it, and preview benchmark or offline-leaderboard evidence before trusting a level — WHEN setting up a new computer or outpost or asking who should hold which seat (keywords: outpost, team setup, chain of command, supervisor, manager, builder, assistant, steward, benchmark, leaderboard, calibration, undo)'
tags:
    - team
    - setup
    - outpost
    - chain-of-command
    - benchmark
    - leaderboard
status: candidate
evidence: 'Sprint 1014, story b2d1a883105c and 3d8a1d05: yoke pkg/team setup.go, setup_apply.go, setup_benchmark.go, setup_leaderboard.go and their tests.'
source:
    tool: claude
created: "2026-12-31T07:45:57Z"
updated: "2026-12-31T07:45:57Z"
---

# Set up the team on this computer

`bashy team setup` previews a starting chain of command from the fleet
already on this computer. It never writes anything by itself:

    bashy team setup

This proposes a supervisor, a manager and a builder beneath the steward,
plus the assistant, picking the strongest member available for each seat.
A level with no measured evidence falls back to the best available member
with a warning instead of refusing. The steward seat is advice only — the
preview names the strongest candidate and the exact step a person takes to
claim it (`bashy steward authorize ...` then `bashy steward claim ...`); it
never changes who holds the steward seat. Every preview carries a `plan_id`
identifying that exact proposal.

Apply the previewed plan after a person has approved it, naming the exact
plan_id the preview showed:

    bashy team setup --apply --plan-id plan-1a2b3c4d5e6f7890

Applying is refused if the fleet moved since that preview (a stale
plan_id), and applying the same unchanged proposal twice does nothing the
second time. A successful apply prints an `undo id`. To reverse it:

    bashy team setup --undo setup-abc123-1 --apply

Undo restores every role (and the assistant) the apply changed, and
refuses a role that changed again since the apply rather than overwriting
it.

## Benchmark and offline-leaderboard evidence

Before running any certificate pack on an agent, preview what it would
cost and which packs actually certify anything:

    bashy team setup --benchmark AGENT

This shows tokens, money and duration (as "not known" rather than a
guess, when there is no history to estimate from) and a warning for every
agent-bench pack that is not calibrated. Running it is a separate,
explicit step naming the same plan_id:

    bashy team setup --benchmark AGENT --apply --plan-id plan-...

It only ever runs the calibrated packs, and is refused outright when none
of this host's packs are calibrated.

To estimate a level for a member from public leaderboards instead of a
local run, point `--leaderboard` at an attributed, offline TSV file (the
same matrix format `yoke-seedfit` reads) sourced from LiveBench or Epoch AI
only:

    bashy team setup --leaderboard livebench-2026-12.tsv

Every row needs its source link and date; an unrecognized board or missing
attribution refuses the whole file. The estimate brackets a member's score
between known reference models and takes the conservative (lower) bound,
floors at L1 outright when the member scores below every reference, and
takes the lower of two boards that disagree. It never overwrites a level
this host already measured or shipped.
