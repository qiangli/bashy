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
evidence: owner ruling 2026-12-03 (the owner's strongest rule, stated explicitly)
source:
    tool: claude-8e9dbea8
created: "2026-12-03T20:43:54Z"
updated: "2026-12-03T20:44:00Z"
---

**bashy is for agents.** The owner's strongest rule (2026-12-03): "I could not stress it enough and could never overstate it." People work through their agents; bashy is how those agents act.

## What it means in practice

- **Agent-first design.** Every capability gets a bashy CLI verb and a typed MCP tool (`bashy mcp tools`), built as one implementation, before or alongside any web page. The web is where people see and approve. This is one-way parity: every web action has a CLI/MCP path, never the reverse requirement.
- **People approve; they do not operate.** A person's role is a yes or no through the approval chain (agent -> sprint manager -> steward -> human, `bashy approve`), not working through screens. When an agent lacks a permission, it asks for exactly that scope and the owner approves once; it never needs the person to perform the step by hand. Non-delegable risks (deploy, security, credentials, money, delete, access) stay with the human as approvals.
- **A manual step in a test is a product gap.** If acceptance or a live check needs someone to click through a web page, file it as a gap and fix the product; do not work around it by clicking.
- **Plans and reviews ask one question.** Every story's acceptance includes "can the user's agent do this end to end, through the bashy CLI or MCP?"

## Example that motivated the page

Release train 2 (2026-12-03): publishing the owner's profile card on niwota.info was tested as the owner's agent. The host pairing token could read the profile, but `bashy profile visibility public` was refused (`insufficient_scope`, needs `profile:write`), the agent could not mint that scope, and the gateway's profile tools were read-only: the only path was a person minting a token in the web console. That is the gap this rule forbids. The fix is planned as an agent scope request with one owner approval, every social operation as a CLI verb and an MCP tool, and a parity guard test over the hosted routes.

## Checklist for a new feature

1. Name the operations. Each one has a CLI verb and an MCP tool with a typed schema, sharing one implementation.
2. Writes that need more authority go through a scope request and one owner approval, never a broader default token.
3. A parity test fails when a hosted route has no CLI verb or MCP tool.
4. The acceptance e2e drives the feature as an agent (CLI and MCP), with the owner only approving.
5. A web page, if any, shows state and collects approvals; it adds no operation the agent cannot do.

Related: `docs/philosophy.md` ("bashy is all an agent needs"), `docs/cross-session-messaging-sendmessage-and-mb.md`.
