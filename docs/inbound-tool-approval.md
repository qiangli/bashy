# Human approval for inbound tool calls

People stay accountable for actions on the host they own. An inbound
tool call that destroys data, spends money, deploys a change, or accesses
credentials must reach that person on the host's own approval channel.
This applies to every door that carries a caller identity, regardless of
the caller's client or mode. A call that the owner's policy requires
approval for follows the same path.

Keep the call pending until the person approves the exact request.
Changing the request requires a fresh approval. A denial or an unanswered
request leaves the action unexecuted.

Use the four forms in the [official dhnt sentence list](https://raw.githubusercontent.com/dhnt/dhnt/master/sentences.md#p-asking-the-person).
Ask one question with a recommendation when the form calls for one.

| Form | When to use it |
| --- | --- |
| P1, go or no-go | Ask whether to carry out a specific operation, including destruction, deployment, or an operation that accesses credentials. |
| P2, credential | Ask the person to supply a credential when a value is needed. Supplying the value does not approve the operation. |
| P3, policy | Ask the person to choose a policy when the host needs their decision. |
| P4, budget | Ask the person to approve spending, using the `money` risk tag. |

The rule is shared by Sprint 786 M4 and Sprint 787 G4. Hosted control-plane
enforcement is outside this work and remains unverified.

## Enforcement in this repository

The host's sync command door sends `destroy`, `spend`, and `cred` effects
to the existing pull approval path even when the sync server has a blanket
grant. Those effects correspond to the approval chain's `delete`, `money`,
and `credentials` tags. The trusted local app review tool leaves those
effects and the chain's restricted risk tags for review on the host.

Coverage across the app and offer execution doors is unverified. The atlas
defines `deploy` as an SDLC stage. Deployment approval needs an explicit
risk declaration at the action so it can be recognized independently of
the stage. Enforcement of owner-defined ask policies across the inbound
doors is also unverified.
