---
id: 7ea4b799-af33-44c5-918a-860267db67b7
seq: 97
form: page
type: runbook
title: 'Set up the team on this computer'
description: 'Preview and apply a starting chain of command (supervisor, manager, builder, assistant) from the active fleet with `bashy team setup`, undo it, and preview benchmark or attributed offline-leaderboard evidence, with person-only confirmation and atomic undo, before trusting a level — WHEN setting up a new computer or outpost or asking who should hold which seat (keywords: outpost, team setup, chain of command, supervisor, manager, builder, assistant, steward, benchmark, leaderboard, calibration, undo)'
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

Run `bashy team setup` for a read-only preview; add `--json` for the same information in JSON. It proposes supervisor, manager, builder and assistant from the active fleet, with levels, sources, reasons and warnings. A small fleet may reuse a person and lose independent review; unknown or low levels fall back with warnings, and seats may be vacant when no active member is available. Levels can be measured here, shipped, operator supplied, estimated or unknown: operator levels are assertions, not local measurements. The preview also advises a steward, but never changes that seat. A person can follow its `bashy steward start --agent AGENT` instruction and attended authorization prompts.

A verified person in a plain terminal must review and confirm each write. A plan ID identifies a proposal; it is not authorization. Agents and MCP or gateway requests can preview but cannot apply, undo or run benchmarks. Replace the placeholder with the exact current preview ID:

```sh
bashy team setup
bashy team setup --apply --plan-id PLAN_ID
```

The plan binds the relevant current state. If it changes, preview and review again. A repeat of an unchanged apply does nothing. Apply saves the role changes, assistant and undo record atomically; a failure leaves the roster unchanged. Save the returned undo ID. A person can restore the prior roles and assistant, including an unset assistant, with:

```sh
bashy team setup --undo UNDO_ID --apply
```

Undo is atomic and single-use. It refuses the whole operation if a touched role has changed or a new dependent would be removed. Resolve the conflict before trying again; unrelated seats are preserved.

## Benchmark evidence

```sh
bashy team setup --benchmark AGENT
bashy team setup --benchmark AGENT --apply --plan-id PLAN_ID
```

The first command previews; the second is a separate person confirmation of that exact current benchmark plan and may incur cost. Estimates show input plus output tokens, USD, quota and wall time where known. Comparable local history uses the same tool and model, pack, protocol and sample count, summing per-pack maxima; money requires verified USD and duration may also use prior setup runs. Missing comparable data is shown as unknown, not zero. Estimates are not guarantees.

Floor is a calibrated baseline only and is unsupported by `leaderboard certify`. Steer is calibrated and is the only supported pack run by this command. Review, l1, l2, manager, judge and other uncalibrated packs cannot establish a certificate here. The preview warns about gaps; if no supported calibrated pack is available, apply refuses. Benchmark execution and its consent are separate from team setup apply.

## Offline leaderboard evidence

`bashy team setup --leaderboard scores.tsv` reads an offline TSV and incorporates estimates into the seat preview. To apply that proposal, a person uses the same file and the previewed plan ID:

```sh
bashy team setup --leaderboard scores.tsv --apply --plan-id PLAN_ID
```

Use actual tabs between the 16 columns below. This complete synthetic example demonstrates the format and parses; its invented scores are not evidence of real model performance. A useful bracket requires a matching model already trusted locally through measured or shipped evidence. Operator levels are not trusted reference levels. Without a comparable trusted reference the estimate remains unknown.

```tsv
vendor	vendor_cli	fleet_model	capability_area	benchmark	variant_or_subscore	metric	score	agent_tool_or_harness	source_type	source_url	date	release	effort	authors	licence_url
example	example	model-reference	coding	livebench-coding	main	pass_rate %	40	cli	public	https://livebench.ai/results	2026-11-01	release-1	standard	Example authors	https://creativecommons.org/licenses/by/4.0/
example	example	model-target	coding	livebench-coding	main	pass_rate %	60	cli	public	https://livebench.ai/results	2026-11-01	release-1	standard	Example authors	https://creativecommons.org/licenses/by/4.0/
```

Rows must identify a permitted LiveBench public source or Epoch AI internal result (`epoch-internal`), with source URL, date, authors and accepted licence URL. Comparisons require the same board, area, benchmark, release, variant, metric, harness and effort, and valid finite scaled scores. Evidence includes attribution and named reference scores. The conservative lower bracket is used; below all references gives L1 with a warning, and disagreements use the lower estimate. Estimates do not replace measured or shipped levels and are never certificates. No online fetch is performed.
