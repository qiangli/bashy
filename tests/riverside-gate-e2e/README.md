# Riverside gate lane

Deterministic gate for Sprint 794 R2 (`ab34c84a34cb`), composed from
`tests/circle-chat-e2e` (two owners, circle Git storage, fake control plane,
native and container targets) and `tests/group-shaping-e2e` (wish, verify,
preview, approve). No second harness, no new Python.

In each seat genie is the director (R6, the product code, configured with its
own verb) on a controlled model: the in-process model server pattern of
`internal/agentos/genie_apps_e2e_test.go`. The seat's harness is a stand-in
with fixed edits, as the group-shaping gate uses. This lane tests the
director, the conversation, the storage, the approvals and the shaping steps,
not an agent's skill.

Flow: the contractor seat has the app from the R1 specs; the admin asks for
the change with `bashy chat`; the contractor's director starts its harness;
the change is verified and previewed; the owner approves; a shared
`bashy meet` room carries the discussion; conform judges the result.

Tools are the ones bashy provisions, never a bare name from PATH; native
owners share the host's provisioned tool cache.

## Running

```sh
export RIVERSIDE_GATE_EVIDENCE="$PWD/riverside-gate-evidence.json"
bashy dag --file tests/riverside-gate-e2e/dag.md native
```

The evidence file names the commits and each case result.

The chain case (`chain_case_skipped`) is a named, skipped case until Sprint
791 K2 lands.
