---
id: 01a23da6-3cd8-7c0d-931c-584b896ed365
seq: 33
form: page
type: decision
title: 'bashy is for agents: every capability is operable by the user''s agent; people approve, they do not operate'
description: The design rule for every bashy feature — WHEN designing, planning, reviewing or accepting any feature, web page, hosted route or test that a person might otherwise do by hand
tags:
    - agent-first
    - parity
    - approval
    - design-rule
status: validated
evidence: 'owner rulings 2026-12-03: ''bashy is for agents''; Sprint 782 triage 10 -> 4 stories (umbrella 1a886014f); owner ruling 2026-12-04: no terminal step for people'
source:
    tool: claude-8e9dbea8
created: "2026-12-03T20:43:54Z"
updated: "2026-12-04T21:45:00Z"
---

**bashy is for agents.** The owner's strongest rule (2026-12-03): "I could not stress it enough and could never overstate it." People work through their agents; bashy is how those agents act.

## What it means in practice

- **Agent-first design.** Every capability gets a bashy CLI verb and a typed MCP tool (`bashy mcp tools`), built as one implementation, before or alongside any web page. The web is where people see and approve. This is one-way parity: every web action has a CLI/MCP path, never the reverse requirement.
- **People approve; they do not operate.** A person's role is a yes or no through the approval chain (agent -> sprint manager -> steward -> human, `bashy approve`), not working through screens. When an agent lacks a permission, it asks for exactly that scope and the owner approves once; it never needs the person to perform the step by hand. Non-delegable risks (deploy, security, credentials, money, delete, access) stay with the human as approvals.
- **A manual step in a test is a product gap.** If acceptance or a live check needs someone to click through a web page, file it as a gap and fix the product; do not work around it by clicking.
- **Plans and reviews ask one question.** Every story's acceptance includes "can the user's agent do this end to end, through the bashy CLI or MCP?"

## No terminal step for people (owner, 2026-12-04)

"From now on, no agent should assume a human user would open a terminal and type a command line in the agentic era." The person's agent types; the person decides.

The shipped rule of thumb for every agent is rule 0 of the default kb page `working-rules-for-agents-who-decides-what`: agents do all the menial work an agent could do; people answer only go/no-go, credential, policy and resource-budget questions.

- **The agent runs the command.** A fix, install, update, cleanup or check that an agent can run, it runs. It never ends a report, handoff or todo with "run `...`" for the person.
- **A decision is an approval, not a command.** When the person must decide, the agent raises it through bashy (`bashy ask`, the board's Needs-you, the approval chain) and the person answers there. Their answer is the input; the agent carries it out.
- **A human-only guard needs an approval path.** A guard that reserves an action for people (replacing the running shell, credentials, deploys) must let the agent request it and proceed on the person's approval, with the override logged. "Run it from your own terminal" is a missing feature.
- **Product text follows the same rule.** UI, help and alerts addressed to a person offer an approval or a link, not a shell line to copy.

Cases found on 2026-12-04, filed as gaps: `bashy update` refused agent sessions and told people to run it themselves; the board's Needs-you alert shows a read-only viewer "the shell line that answers it"; agents' reports ended with commands for the operator to type.

## Example that motivated the page

Release train 2 (2026-12-03): publishing the owner's profile card on niwota.info was tested as the owner's agent. The host pairing token could read the profile, but `bashy profile visibility public` was refused (`insufficient_scope`, needs `profile:write`), the agent could not mint that scope, and the gateway's profile tools were read-only: the only path was a person minting a token in the web console. That is the gap this rule forbids. The fix is planned as an agent scope request with one owner approval, every social operation as a CLI verb and an MCP tool, and a parity guard test over the hosted routes.

## Checklist for a new feature

1. Name the operations. Each one has a CLI verb and an MCP tool with a typed schema, sharing one implementation.
2. Writes that need more authority go through a scope request and one owner approval, never a broader default token.
3. A parity test fails when a hosted route has no CLI verb or MCP tool.
4. The acceptance e2e drives the feature as an agent (CLI and MCP), with the owner only approving.
5. A web page, if any, shows state and collects approvals; it adds no operation the agent cannot do.

## Planning and triage: reuse first (owner, 2026-12-03)

When a feature is planned, assume most of it already exists in bashy and plan only the gap. The owner cut a ten-story sprint to four with these rules:

- **Reuse what bashy has.** Shaping, circles, approvals, the fleet: use the existing workflow as is; never plan "a new X workflow" when X exists.
- **The CLI is the default surface; MCP comes from it.** A cobra verb already has a generated schema (`internal/agentos/cobra_schema.go`, `cobraSchemas`), so exposing it as a typed MCP tool is adding it to the tool set, not a second implementation. Plan "CLI verb + MCP exposure" as one item.
- **No new REST/API surface for agents.** New operations are CLI verbs over the existing wire, reached by agents through the CLI or MCP.
- **One workflow per parameter.** Variants (per circle, per audience, per region) are one workflow keyed by a parameter; `public` and `private` are just circle names, so infinitely many variants cost nothing extra.
- **Most of the time goes to the spec.** Write the spec (the page, the contract, the safety rules as tests) first; the code is mostly wiring of what exists.
- **Fewer, larger stories.** Merge stories that share one implementation or one acceptance; record "Merged into Tn" on the closed ones. One acceptance e2e covers the merged scope by CLI and by MCP.

Related: `docs/philosophy.md` ("bashy is all an agent needs"), `docs/cross-session-messaging-sendmessage-and-mb.md`.
