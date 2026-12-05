# Starter gate

From the bashy checkout, with the umbrella workspace active:

```sh
STARTER_GATE_EVIDENCE=/absolute/fresh/evidence.json bashy dag -f tests/starter-gate-e2e/dag.md native
```

The DAG builds the workspace bashy/yoke pair and the required adapters with
`$BASHY go`. It runs one passing workflow and two independent mutations whose
child gate verdicts must be `FAIL`. Evidence is created exclusively at runtime;
negative evidence is written beside the requested file with a mutation suffix.
No account or external model is used. Each run gets private owner homes, a fake
control plane, circle Git storage and an in-process model endpoint.

`STARTER_GATE_STARTER` selects a `starter.yaml` (the sole installed starter is
discovered by default). `STARTER_GATE_LOCAL_CLONE` selects an existing clone
containing both pinned revisions instead of cloning the public URL. Provisioned
tools and their dependency caches must already exist for an offline run.
`STARTER_GATE_MODE=native` enables direct package execution; unset skips the
integration tests. The manager owns validation on other platforms.

The director launches a Go stand-in through the registered harness binary. It
applies the data-selected patch to an isolated copy of the pinned reference.
The real shape service imports the candidate, verifies it and gates activation.
Its fixture verifier builds through the starter's own spec DAG and executes
both conform contracts. Its fixture activator publishes the verified binary to
the served tree only after approval. This tests the shape lifecycle and actual
app behavior; it does not certify production deployment transports.

Genie answers a token-bound approval using `bashy approve allow`, through a
scripted model tool call. Saying "approved" is insufficient: the gate checks
the stored decision before calling shape approval. With that step removed, the
served reference binary stays unchanged and the same after-contract fails.
The start-cap mutation sets cap 1 with `bashy director`, sends a second chat
request, and requires a nonzero director pass with `[start-cap-reached]`.

`TestStarterNamesStayInData` prevents starter-specific names from entering the
generic gate. `TestNegatives` rejects failures in unrelated setup steps. The
chain integration remains an explicitly named skipped case.
