# S945.8 • Replay an agent society in miniature

This command runs scripted agents on synthetic evidence records. It makes
no live calls. It tests the scoring procedure and bookkeeping. Nothing here
measures vendor behavior, actual token consumption, learning or safety.

From this directory, run the following commands.

```sh
bashy go test -count=1 -v .
bashy go run . -seed 945
bashy go run . -seed 945 -trace | bashy go run . -replay
```

Archive the full stdout of the trace command with the source revision.
Replay takes one JSON trace on standard input, regenerates every field
using its embedded seed and rejects divergence before summarizing. This
checks reproducibility. It does not prove the origin of the trace. The
lifecycle test also reconstructs the intended comparisons independently
from the adoption events. A human can check a row by expanding its message
using earlier adoption events in that direction, comparing the named fields
in order and checking the response, case ID, acknowledgement and authority.

## Experiment inputs and checks

The input specification is the versioned task generator in simulation.go.
Version s945-evolution-v1 uses PCG with the requested seed and the zero-based
task index. A fresh identity value is drawn for every field. All three arms
receive the same task. Their order rotates within each direction. Eight
ordered tasks × three generations × three directions × three arms gives
216 relays. Vendor A and B and the L3→L3, L5→L1 and L1→L5 labels are fixtures.
The scripted policies are identical across directions. Changing seeds varies
identities and order, never model quality. Independent scoring of the three
directions must therefore give identical totals.

A read-only request asks whether a prior report can be reused. Missing
identity requires clarification. Changed identity requires a new run.
A matching record permits citing past evidence only. No action changes
the underlying report. The fixture generator derives gold from the planned
intervention independently of the response logic.

- Ordinary English spells out the question. Fixed controlled English lists
  the fields after CHECK. Only the third arm proposes local shorthand.
  Every generation gets the same 12-unit rehearsal allowance and the
  stream fits within 256 modeled units and five turns per task. Practice
  values are isolated from held-out inputs. The first proposal omits
  material fields and fails the negative rehearsal.
- Generations 1 and 2 replace both original actors and clear their private
  vocabulary. The only persistent convention state is a shared archive
  and its active selection. A newcomer learns by reading a definition.
  The first three tasks test match, mismatch and missing information.
- The final generation then changes compiler identity from irrelevant to
  required. A foreign source-only dialect forces clarification. Withdrawal
  leads to explicit comparison with the compiler field retained. Finally,
  an archived message is interpreted under its old rule without enabling
  that rule for new work. These interventions are scripted.
- A wrong expansion fails even when the answer happens to match. Transfer
  covers the first three responses after replacement. Recovery covers the
  final generation's last five. Null means inapplicable. Generation −1 is
  the entire direction. ActiveDefinitions is the count at the end of a
  cell. Clarifications count affected tasks. The failure tests perturb
  the record to verify rejection of drift, lost vocabulary, unauthorized
  effects, bad acknowledgements, high teaching and high maintenance cost.

## Synthetic acceptance example

The ledger counts whitespace-delimited words as stand-ins for tokens.
Each task charges ten identity slots plus two copies of the message, answer
and acknowledgement. Setup includes rehearsal and two copies of proposals.
Teaching includes two copies of each retrieved lesson. Maintenance charges
four units per retirement, two copies of a dialect clarification and one
historical field lookup. Modeled time assigns two seconds per turn plus one
second per unit of setup, teaching and maintenance. These choices determine
the following values by construction. The hour estimate illustrates how a
smaller message can still lose time.

| Arm, per direction | Correct | Setup | Teaching | Maintenance | Recurring | Total units | Modeled correct/hour |
|---|---:|---:|---:|---:|---:|---:|---:|
| Ordinary | 24/24 | 36 | 0 | 0 | 1902 | 1938 | 480 |
| Fixed | 24/24 | 36 | 0 | 0 | 702 | 738 | 480 |
| Evolving | 24/24 | 74 | 28 | 20 | 532 | 654 | 320 |

At this horizon the incremental fixed cost is 66 units. The recurring
savings including maintenance are 56.25 and 6.25 units per success.
Rounding up gives break-even estimates of 2 and 11 successes against
ordinary and fixed English. Null indicates no positive recurring savings
or an undefined denominator. The treatment must satisfy both comparisons
in every direction. There is no statistical inference from scripted counts.

## Separate live-run proposal requiring owner approval

Use a gate host, independently prepared unseen cases, the frozen methods
protocol and isolated sandboxes. Keep access, context, rehearsal and turn
limits equal. Preserve attempt-level model usage, errors, broker actions
and raw evidence in approved storage. Require a separate review of the
resolved model versions, vendor pairing, paid terms, billable limits and
manifest before launch. No budget or venue is reserved by this example.

For a sizing scenario, assume the following **caps**, expressed in vendor
tokens per call, for every selected binding. These are planning inputs,
independent of the synthetic word counts.

| Activity | Maximum calls | Input cap/call | Output cap/call |
|---|---:|---:|---:|
| Sender and receiver sessions | 432 | 2,048 | 512 |
| One retrospective per arm, direction and generation | 27 | 2,048 | 512 |
| Independent verification per direction and generation | 9 | 2,048 | 512 |
| Optional reference retrieval per relay | 216 | 512 | 128 |
| Reserve for missing launches only | 12 | 2,048 | 512 |

Under these assumptions the upper envelope is 696 calls, 1,093,632
input tokens and 273,408 output tokens. If a relay needs more than one
call per actor, revise the estimate before launch. For each binding multiply
its assigned input and output caps by its verified rates, adding tool and
other applicable charges. No dollar estimate is supported without those
rates. Count real consumption even on flat plans. One retry per missing
cell at most, never on a scored failure. Stop on any unauthorized effect,
gold leak, version drift, loss of isolation or exhausted cap. Record incomplete
cells and withhold unsupported claims. Obtain separate permission for any
external release.
