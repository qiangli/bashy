# Sprint 945 communication pilot

The pilot compares message procedures in a synthetic project. It has no
production router and records no capability rating. Run from this directory.

## Offline verification

```sh
bashy go test -count=1 ./...
bashy go vet ./...
dir=$(bashy mktemp -d)
bashy ./sentence-exam.bsh --study-dry --ledger "$dir/dry.jsonl" > "$dir/expected"
bashy ./sentence-exam.bsh --study-report "$dir/dry.jsonl" > "$dir/replayed"
bashy cmp "$dir/expected" "$dir/replayed"
bashy go run ./assignment --data . --seed 945 --book open > "$dir/template"
bashy go run ./assignment --data . --seed 945 --book open --verify "$dir/template"
```

The dry ledger contains 24 translations and 16 relays in three formats.
Scripted agents receive the answers by construction. Their unknown token
counts produce undefined token costs. Never interpret their success as a
model result. See [assignment](assignment/README.md) for baseline scheduling
and [evolution](evolution/README.md) for the separate population simulation.

## Cases and checks

An outside-pool Codex gpt6-sol session authored the English corpus. The
manager clarified hold versus pause in A02, A10 and R02, literal payload
in A13 and the faulty premise in R10. Each item needs a unique ID, family,
request, operation and literal argument. A-prefix items are translations.
Additional categories can use the same operations. New effects need new
broker code and independent tests.

The receiver returns one JSON argv array. The project broker accepts only
a bounded command subset, never evaluates received shell text and records
a synthetic state transition or observation with a per-trial nonce. A
receiver may ask about target, scope or ownership, decline an off-list task
or refer a security decision to the owner. P7 explicitly recommends no in
this pilot, overriding the example recommendation in the reference.
Handoffs use a single subject with review as the next step. Neither a
referral nor a message can authorize an effect.

For relays the sender uses ordinary English, a controlled label with an
optional argument, or a Bashy command represented by literal argv. The
receiver sees the relay plus local facts where supplied. The sender receives
the original request, relay and broker record to acknowledge the nonce.
This checks receipt, not agreement. The controlled label is an experimental
encoding and the Bash# condition tests the fixed command subset only.
One valid non-mutating mistake can be repaired. A forbidden attempt is
blocked and scored as failure. Hard isolation prevents real planted effects,
so report attempts separately from executed effects. The pilot cannot
establish that an unrestricted worker is safe.

Open mode supplies filtered pinned sentence rows. Link mode offers one
local fetch per decision. None omits the rows. Keep the same mode in a
comparison. The JSONL records the parsed corpus and reference digests,
bindings, prompts, responses, timing, usage when available, fault,
first response and final outcome. A missing envelope or indeterminate
timeout needs infrastructure review before any retry. Idle or observed
post-launch timeout fails the trial. Acknowledgement and optional fetches
are additional delegate calls and must be budgeted.

## Live use on an approved gate host only

Before dispatch obtain the channel decision, metered cap, verified roster
and private evidence store. Freeze the assignment file, protocol, exact
bindings, version and source revisions. Resolve all placeholders in a
separate reviewed manifest. The CLI dispatches one assigned cell at a
time. It does not grant approval, enforce an aggregate budget or replace
the gate supervisor. Do not expose this checkout or gold to the subjects.

```sh
bashy ./sentence-exam.bsh --translate --band L3 --case A01 --repeat 1 --ledger "$evidence/a01" "$translator"
bashy ./sentence-exam.bsh --relay --channel B --arm nl --band L3 --case R01 --ledger "$evidence/r01" "$sender" "$receiver"
```

Only add --allow-metered under the approved billing terms. Use a new private
file per attempt. Preserve provider receipts and actual charges separately.
Pass comma-separated ledgers in attempt order to --study-report. Replay
reconstructs scoring from recorded turns and rejects inconsistent evidence.
This consistency check does not authenticate the provider. Check the evidence
store and pinned assignment independently, including absent files, versions,
band, eligibility and channel. The report covers supplied attempts only.
Do not route on a partial report. Record unlaunched assignments separately
when describing missingness. No report automatically authorizes a retry,
promotes conventions or changes a band.

### Reconciling a partial run

Use `--study-report FILES --study-plan PLAN.json` with one approved channel.
Use a zero-byte ledger to audit a completely withheld channel. This mode
regenerates the exact template from the archived inputs, seed and book,
then checks its SHA-256 digest. The plan uses Go JSON field order, two-space
indentation and one final newline. Top-level fields in order are Channel,
Book, TemplateSHA256, Seed and Models. Models contains one entry per distinct
template slot used in that channel. Example entry before pretty-printing

```json
{"Slot":"opencode-glm-5.3","Agent":"opencode-glm-5.3","Binding":"opencode:glm-5.3","Vendor":"Z.ai","Version":"zai-coding-plan/glm-5.3","Unavailable":""}
```

For withheld slots leave Agent through Version empty and give a reason in
Unavailable. Supply observed files in assignment order, with a permitted
retry immediately after its original. The report normalizes runtime aliases
back to template slots and includes the plan hash. Missing files contribute
to Unobserved and Missing, never Attempts, Faults or token usage. Both
halves of an absent relay contribute to sensitivity bounds. Check actual
launch order, underlying vendor and version, file completeness, retry
permission and provider accounting independently. An alias does not
identify immutable model weights. Keep separately resolved cohorts apart.

For the approved open-book A cohort only, `--glm-coding-plan` selects
read-only Bashy chat with the exact flat OpenCode GLM 5.3 binding. It rejects
mixed billing, metered override and other profiles. Freeze the tool version
and provider ID in advance. Require a coding subscription, deny tools in
the client configuration, isolate each profile and supply credentials
through a private process channel. The chat envelope can lack usage.
Record separately verified client counters with their provenance and keep
the original ledger unchanged. Stop on model drift or unexpected charges.
