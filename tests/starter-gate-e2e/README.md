# Starter gate

From the bashy checkout, with the umbrella workspace active:

```sh
STARTER_GATE_EVIDENCE=/absolute/fresh/evidence.json bashy dag -f tests/starter-gate-e2e/dag.md native
```

The DAG builds the workspace bashy/yoke pair and the required adapters with
`$BASHY go`. It runs one passing workflow and four independent mutations whose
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

The fake person grants delegation through `bashy approve delegate` from an
environment with no agent, instance or harness identity. The contractor raises
the approval; genie answers it with its distinct configured agent identity,
through a controlled model tool call to `bashy approve allow`. The gate requires
the stored decision's `by`, `on_behalf_of`, and `via=delegate` before shape
approval. The no-identity mutation removes the observed decision identity to
prove the attribution assertion fails. With approval withheld, the
served reference binary stays unchanged and the same after-contract fails.
The start-cap mutation sets cap 1 with `bashy director`, sends a second chat
request, and requires a nonzero director pass with `[start-cap-reached]`.

The harness also raises an information need. The director answers on the
controlled model, records the delegated answer, and resumes the harness, which
requires that exact answer before writing its continuation receipt. In the
no-delegation mutation, the fake person revokes the grant after the need is
raised and before the director handles it. The gate requires forwarding to the
owner, genie's subsequent tool-call refusal with its cause, no decision, and no
harness continuation. No needs `route` or `delegate` compatibility field is
asserted.

`TestStarterNamesStayInData` prevents starter-specific names from entering the
generic gate. `TestNegatives` rejects failures in unrelated setup steps.

The `container` DAG task uses a Go launcher and `bashy oci` (Podman) on the
Linux gate host. It builds from the Bashy base image and digest in
`tools/bashy-build/image.lock`, mounts the complete umbrella clone and evidence
directory, and runs this same native DAG. It uses the public starter clone and
container-local tool provisioning; native offline cache settings are not
inherited. `STARTER_GATE_STARTER` can select fixture data for either lane.
Container execution requires network access for provisioning. The launcher
checks the resulting evidence is a Linux PASS; native remains the default.
