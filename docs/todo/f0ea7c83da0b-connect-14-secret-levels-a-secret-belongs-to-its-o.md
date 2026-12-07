---
id: f0ea7c83da0b
kind: task
title: 'connect 14: secret levels: a secret belongs to its owner; a steward-level secret never reaches a worker agent''s session feature p1'
seq: 3442
status: done
created: 2026-12-07T13:40:55.086759Z
weave: 35
assignee: claude-fable5.2
sprint: 809
sprint_id: 26f045c7-76e7-5005-87c6-c130df37150b
sprint_title: 'Discover, connect, collaborate: one view and one step for every agent tool on a host'
closed: 2026-12-07T18:44:00.617644Z
closed_by: claude-fable5.2
---

Owner 2026-12-07: roles can carry a level of access bashy supports natively, starting with credentials; simple rule: attach the owner to a secret and let only that owner's agents reach it, so another owner's agent in the same circle cannot get it by accident; example levels: top secret for the steward only, secret for any agent of the owner. Keep it simple at first. Design: umbrella docs/design-circle-boundaries-for-agents.md, section 'Secrets: who may hold which'. A short read: the vault is per account and read with that account's token, so it is owner-scoped at the source; on a host any session of the owner that runs bashy secret env gets every value, with no levels. Inspect first, at source: how secret env, secret exec and the launch path project values into a session, how a session's role in the chain is known at that point, and what a member admitted to a host can reach (Sprint 801 story T2). First slice: two levels only, owner (default) and steward, as a mark on the secret; projection refuses a steward-level secret to a session that is not the steward or the person, with the cause and the next step; a test with fakes for worker, steward and another owner's agent. Not in the slice: more levels, bands as a key, rotation tooling.

## Source inspection, 2026-12-07

Bashy's standalone entry point in `yoke/secret/main.go` and the command
schema in `internal/agentos/cobra_schema.go` use Yoke's
`secrets.NewSecretsCmd`. The following paths refer to Yoke at the Bashy
module pin `8481ddefd88b`.

- In `pkg/secrets/secrets.go`, `runEnv` lists the selected account's
  items, then renders the references in the local template. Its default
  offline cache stores rendered exports. It loses the vault reference,
  account and role information needed for a later authorization decision.
  An explicit account or custom template bypasses that cache.
- In `pkg/secrets/exec_projection.go`, `Client.RunProjected` gets each
  requested item by name. It can project an environment variable or write
  a temporary Google credentials file. In `pkg/secrets/client.go`,
  `GetContext` returns only the value. The wire item used for both reads
  and writes currently carries name, value and URL.
- Chat, weave and CLI gateway launchers call `pkg/secrets.ProjectAgentEnv`.
  It restores named variables and aliases after scrubbing. A parent value
  wins before the vault or cache is consulted. Authorization therefore
  needs the destination session and must precede restoration from any
  source, including an inherited variable.
- Bashy's `internal/agentos/context.go` gets the current caller's chain
  from `team.CallerChainInfo("")`. Yoke resolves the caller against the
  role graph and seat holders. A worker can have a steward above it.
  For a launch, checking the launching caller's chain alone would grant
  a worker the privileges of a launching steward.
- Hosted calls use the signed call's vault token in
  `internal/agentos/mcp_hosted.go`. The runner lists that vault, derives
  credential bindings and invokes `RunProjected`. Sprint 801 T2
  (32f8064df067) tracks denial of command-running tools to a non-owner on
  identity-bearing entry points. That admission goal provides no evidence
  of the local session's role.

The shared authorization point requires the vault item's level, its account
and the destination principal before exporting, restoring or writing any value.
Legacy items default to owner. Legacy rendered caches lack provenance and
cannot establish permission for a restricted session. A refusal should
identify the required role and direct the caller to the owning steward or
person, without including the value. Implementation and role-matrix tests
are pending in the vault and Yoke producers.
