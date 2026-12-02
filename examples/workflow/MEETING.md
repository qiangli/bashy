# Meeting stand-in in the owner's workflow

`workflow meeting NAME PERSON ROOM EVENT TEXT` prepares one reply to an incoming
message. `workflow meeting-send NAME PERSON ROOM EVENT` sends a completed private
form. These are verbs of the same workflow app, not another starter. Use durable
room IDs and stable incoming event IDs (from `meet read` or gateway `room_read`).
An event ID is unique within a person/room/workflow tuple; replays reuse its result.
The owner runs this adapter locally; it is not an authentication endpoint for
untrusted callers to select someone else's identity.

Initialize your copy with `bashy workflow init` and link your registered assistant
with `bashy workflow link default owner ASSISTANT`. Put this owner data in
`$BASHY_HOME/workflows/default.yaml`, retaining its existing steps and links:

```yaml
autonomy: {level: auto} # Only the owner may widen D9.
meetings:
  user-x:
    room-a:
      mode: auto
      actor: owner
      budget: {time: 1h, turns: 20}
    room-b:
      mode: draft
      actor: owner
      budget: {time: 1h, turns: 20}
```

The default mode is `draft`. `off` leaves the person to answer and starts no run or
assistant. `auto` requires the active workflow's D9 level to also be `auto`.
Otherwise it produces a draft. Mode and budget belong to each person/meeting,
never to core. The `actor` names an existing link, defaulting to `owner`; W2's
registered-agent resolution applies, including removal with `bashy agent rm`.

`delegate` follows another link and that agent's own per-meeting mode, defaulting
to draft. For example, after linking `helper-agent` into the `helper` role:

```yaml
# Under meetings.user-x.room-a:
mode: delegate
delegate: helper
agents:
  helper-agent: {mode: auto}
```

An agent's policy can itself use `delegate: ROLE`; cycles, more than eight hops,
or an unavailable assistant escalate once through the existing approval chain.
No assistant name or routing metadata is posted to the room. The default transport
is `bashy meet tell ROOM --as PERSON --to all -- TEXT`; the public speaker stays
`user-x`. Automatic text starts with `(auto)`. Human-sent drafts have no added mark.

For a gateway room, set `gateway: REGISTERED-COMMAND` in that person's room policy.
The narrow connector contract is:

```text
bashy REGISTERED-COMMAND room_post --room ROOM --text TEXT
```

The connector calls the existing gateway `room_post` tool with `ref` and
`text`, using credentials bound at registration to that person. The gateway
derives the member identity from authentication. The adapter supplies no agent,
role or alternate speaker to this connector. Registering credentials is the
owner's decision; no credentials go in workflow YAML. The local fake gateway test
checks this boundary; it does not claim to test a live gateway or its OAuth setup.

## Drafts and commitments

`meeting` calls `bashy form add` and prefills a textarea with the assistant's reply.
Start the private loopback form service with `bashy form serve` and open the
returned form ID with `bashy form open ID`. Edit the reply, choose **Send**, and
submit the form. The room listener or scheduled caller then runs `meeting-send`
for that event. It checks the form's completed status and Send choice; prefilling
a form is never consent. **Keep draft** does not send. The person can approve a
commitment in this form even when automatic work has paused. Approval is not
required for sprint closure; tests use fake completed forms.

Promises, dates, money, access, deploy/security/credentials/delete decisions and
unclassified prose always return as drafts. The reusable local V9 commitment
verb is missing (umbrella todo `d736c3847537`, the V9-MVP gateway commitment gate). Until it exists the adapter is
intentionally conservative: the only automatic replies are exactly:

- `Thanks for the update.`
- `Could you clarify?`
- `I'm listening.`

An assistant's assertion that arbitrary prose is safe does not bypass this gate.
Extra text, including a promise after an acknowledgement, makes the whole reply a
draft. This limited automatic vocabulary is the adapter's current limitation;
there is no claim of general natural-language commitment classification.

## Budgets, failures and replay

Each tuple gets its own `meeting-<hash>` run under `workflows/runs`, using W1's
start, charge, exhaustion and escalation machinery. Its first call snapshots the
budget; later YAML edits do not reset spend or extend the meeting. Time is checked
before generation and again afterwards. One turn is reserved before each model
call. Reported usage is charged before any send; a missing configured spend unit
stops the event. Measured delegate input/output tokens take precedence over the
assistant's count. Non-token units must be supplied by the registered assistant's
usage report. A finite time/turn budget works even without priced usage. Set
registered assistants to bounded, reply-only permissions; the prompt is not a
sandbox for an assistant independently authorized to use tools.

The delegate's JSON envelope supplies `output` (a JSON object with `text` and
optional `usage`, or plain reply text) and measured `usage: {input, output}`.
A configured dollar budget requires `usage.dollars` in the reply. Exhausting any
unit pauses automatic work and raises one existing workflow approval. No reply is
posted after exhaustion, including a turn that reaches the exact limit. Use
`workflow overdue --escalate` for time expiry when no new event arrives, and
`workflow finish meeting-HASH` at the end. Use a new durable room ID for a new
meeting.

State is locked and saved before calls that can have external effects. A replay
never regenerates a pending event or reposts a sent/uncertain event. If a process
dies during a model call or post, inspect the private run and the actual room/form
before resolving it; automatic retry cannot prove that the original call failed.
This provides at-most-once attempts, not transactional exactly-once delivery.

## Local gate

```sh
python3 examples/workflow/meeting_test.py
WORKFLOW_TEST_BASHY=/path/to/bashy GOWORK=off go -C examples/workflow test -v ./...
```

The Python tests execute the exact embedded implementation with fake `meet`,
gateway, form and delegate commands on PATH. The Go front-door test also runs the
actual Bash# script through the supplied binary. Assertions cover two meetings
for one person, private edits and human Send, commitment drafts, off/default/D9,
delegation modes/cycles/removal, isolated budgets, one escalation, identity and
disclosure, concurrent duplicate events, and uncertain-post replay. No container,
gate host, model account or network service is used.
