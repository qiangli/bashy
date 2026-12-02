# Provider demo: one workflow, two provider configurations

Demonstrates request, generation, verification, diff, isolated preview,
reviewer verdict, owner approval and rollback on a sample app: the
solo-creator reshape of the one `default` workflow (an owner copy with
roles owner (person), implementer and reviewer; see
`docs/usecase-solo-creator-release.md` in the umbrella).

Provider configuration is links, not code. `providers.yaml` maps each
model-backed role to a registered agent binding:

| Configuration | Implementer | Reviewer |
|---|---|---|
| `openai` | codex binding | codex binding |
| `anthropic` | claude binding | claude binding |

Applying a configuration is `bashy workflow link` / `unlink` on the
owner's copy. The demo refuses a name that `bashy agent show` cannot
resolve, and records the resolved `tool:model` binding per role.

## Run

```bash
bashy --bashsharp examples/workflow/demo/provider-demo.bsh openai
bashy --bashsharp examples/workflow/demo/provider-demo.bsh anthropic
bashy --bashsharp examples/workflow/demo/provider-demo.bsh openai --override claude-opus5.5
```

Each run: inits the owner copy, reshapes it for the solo creator, applies
the configuration as links, then wishes "require captions and sponsor
disclosure before release" (the implementer generates the candidate
through the W6 delegate path), checks the candidate, shows the diff as an
isolated preview (the active copy is unchanged), delegates a verdict to
the reviewer link, applies owner approval (`bashy workflow approve`), and
rolls back (`bashy workflow undo`). Evidence (role → agent → tool:model
provider, every step's result, timestamps, hashes, the preview diff) is
written under `$BASHY_HOME/workflows/demo-evidence/`.

The review is a bounded loop (`--max-rounds N`, default 3): a
`changes-requested` verdict starts a new wish round carrying the
reviewer's findings, then check, preview and review run again. Owner
approval happens only after an `approved` verdict; exhausting the rounds
fails and keeps the evidence. Each round records candidate, diff, verdict,
findings and implementer/reviewer provider, and superseded candidates are
recorded unactivated.

With `--override AGENT`, replacing the reviewer link first raises
`bashy approve request` (kind decision) for an administrator. The link
changes only after an allow decision; a denied request leaves the link
unchanged and the run continues with the configured reviewer, recording
the denial in the evidence.

Tests use fakes only (fake delegate/approve/agent show; no network, no
model spend): `provider_demo_test.go` in `examples/workflow/` covers both
configurations, the approved override, the denied override and `undo`.
The real-model run (once per configuration plus once with the override)
is a separate, conductor-run step.
