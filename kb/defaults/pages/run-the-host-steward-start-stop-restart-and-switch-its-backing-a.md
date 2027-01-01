---
id: 01a23c88-60b1-7c67-a149-ce4cc1dd3f71
seq: 53
form: page
type: runbook
title: 'Run the host steward: start, stop, restart, and switch its backing agent'
description: 'Check the current steward, delegate work and preserve role and approval boundaries across start, stop, restart and switch. Covers confirmation, the backing agent, private chat and handover notes. Covers the active assistant session and per-handoff approval for unattended work. WHEN checking, starting, stopping or switching the steward, or resolving a refused launch. (keywords: delegation, personal assistant, steward, @steward, seat, epoch, authorize, claim, start, stop, restart, switch, backing agent, vendor tool, genie front, mediator, handoff note, service enable steward, rooms.json steward.agent, unsafe launch)'
tags:
    - steward
    - agents
    - genie
    - switch
status: candidate
evidence: '2026-12-03 dev box: steward started on codex, in-place switch codex -> another codex agent kept seat and epoch with a real handoff note, switch to a guarded tool refused before touching the incumbent, stop released the seat; flags read from bashy steward start/stop/switch --help (bashy 66722210)'
source:
    tool: claude-c4dc2cf2
created: "2026-12-03T15:31:40Z"
---

A steward is optional. An ordinary session can work directly with its user without a team. Each host and OS account has one steward seat. Whoever holds the seat answers to `@steward`, and that address stays the same whichever agentic tool is doing the work behind it.

## What the role authorizes

Read `bashy steward status` and `bashy team show` for the current user and
host. A tool, alias or handover note cannot appoint a steward.
The personal assistant seat is whichever vendor assistant session is active.
The personal assistant and steward stay available to answer the person,
delegate delivery, monitor progress, verify evidence and report back.
Use the available managers and workers. Either coordinator may appoint a
fresh independent agent outside the chain for a bounded task. Record who
will do it, the scope, reporting route, checkpoint and evidence. If the
delegate is unavailable, report the blocker and replace or escalate.

Hands-on delivery by a coordinator requires an explicit personal request
from the owner for that role and task. Record its scope. Permission ends
on completion, cancellation or transfer. After a switch, recheck current
assignments and messages. The new agent inherits context and outstanding
work only. Preserve independent review and person-only approvals.
See `bashy skill show team` for examples.

## The pieces

- **The seat** is the accountable post. Each time it changes hands its epoch number goes up, and the journal records every change. Taking a vacant seat needs a person at a terminal, who types a confirmation. An agent cannot take it alone.
- **The supervisor** is a background bashy process. It keeps the seat's heartbeat, relays messages to the agent, and runs stops and switches.
- **The backing agent** runs the steward conversation. It is named by a fleet agent name (`bashy agent list`), a bare tool name (meaning that tool's best agent), or `tool:model`.
- **The front** triages each incoming message before the backing agent sees it:
  - `mediator` (the default) is a cheap low-band agent that summarizes new messages.
  - `genie` is bashy's own agent on a local model. It answers read-only questions about the host itself and relays everything else to the backing agent. The two are separate jobs: genie in front, the vendor tool behind it.
- **The rooms** are where people talk to it:
  - the shared meet room `steward`, for host matters;
  - each person's private chat with the steward, which follows the role, so its history survives a switch;
  - the tray item **Steward**, which opens that private chat with a control bar (see "From the tray" below).

## From the tray (the Steward app)

The tray's **Steward** item opens the Steward app. It has its own bell logo and shows only your private chat with the steward, with a control bar above it. The bar shows Running, Stopped or "Stopped by you", the agent, and the seat with its epoch. Without the tray, `bashy steward window open` prints one link that opens the app; the link works once, for one minute.

- **The steward is meant to be on.** If it is off when the app opens, the app starts it in the background on the agent you last chose. No typing is needed. The journal records this as channel `steward-app-autostart`.
- **Unless you stopped it on purpose.** After Stop (in the app, or `bashy steward stop`), it stays off and shows "Stopped by you" until you press Start. A crash, a reboot or an agent that exited does not count as a deliberate stop.
- **Start.** Press Start once to reuse a kept seat. Otherwise type the epoch shown first. The seat is taken and the steward starts inside bashy: no terminal opens, and you stay in the app. The journal records this as channel `steward-app`.
- **Switch** hands over to the agent picked from the list (one entry per tool and model). This is the same as typing `switch to AGENT` in the chat.
- **Stop** asks for the handoff note, stops the steward and keeps the seat. The outcome arrives as a chat message.
- **Closing the app or quitting the tray leaves the steward as it is.**

The controls answer only to this host's own user, at this machine. Requests that arrive through the cloud relay are refused, as is the hidden `bashy steward window start` verb when run from an agent session. The typed epoch and the auto-start are audit-grade records of a deliberate local act, the same as the terminal's typed epoch. They do not prove that a person was present.

## Check first

```sh
bashy steward status        # who holds the seat, live or not, epoch, heartbeat
bashy agent list            # agents this host can run
```

## Start

1. **Take the seat**, if there is no kept seat and `status` says VACANT or LAPSED. A person must do this at a terminal:
   ```sh
   grant=$(bashy steward authorize --action claim --actor "$USER" --reason "running a steward" --json | jq -r .id)
   eval "$(bashy steward claim --grant "$grant" --intent "background steward" --export)"
   ```
2. **Put an agent on it:**
   ```sh
   bashy steward start --agent AGENT             # replace AGENT with a name from bashy agent list
   bashy steward start --agent-from-config       # the last agent switched to (rooms.json steward.agent), else automatic selection
   bashy steward start --agent AGENT --front genie   # put genie in front
   ```
   `start` checks that the agent can be launched before it touches the seat. It reports "started" only once the agent is running; if the agent fails, it says why and shows the log tail.

**Always on (optional):** the `steward` service unit runs `steward start --foreground --agent-from-config` under bashy's supervisor and is disabled by default. Claim the seat first, then turn the unit on:
```sh
bashy service enable steward
bashy service status steward
```

## Stop

```sh
bashy steward stop          # asks the agent for a handoff note, then closes the room and keeps the seat
bashy steward stop --release  # also vacate the seat
bashy steward stop --force  # agent stuck: stop without asking (a mechanical note is still written)
```
- The stop waits up to `--timeout` (6 minutes by default) for the note. If no note arrives after the first ask, it asks once more in a single line.
- The outcome says who wrote the note:
  - `agent` means a real briefing.
  - `MECHANICAL fallback` means the agent left none, so the next steward must run `bashy steward reconcile` instead of trusting the note.

## Restart

Stop, then start. A kept seat can restart unattended with the same epoch, even after the heartbeat lapses. If someone took over, follow the attended instructions from Start. Use `bashy steward release` to vacate a kept seat.
```sh
bashy steward stop
bashy steward start --agent-from-config             # resumes from the handoff note
```
The new agent's brief includes the latest handoff note. A note older than `--stale-after` (24 hours by default) is treated as a lead to check, not as a briefing.

## Switch the backing agent (no restart needed)

Any of these works:
```sh
bashy steward switch AGENT          # from a shell
```
- Type `switch to AGENT` in the steward room or your private chat. This is accepted from the room owner only, and others are refused.
- Type `@steward switch AGENT` in the steward room.

The steps happen in this order:
1. The name is validated.
2. The new agent is checked for launchability.
3. The current agent writes its handoff note while it is still running.
4. The new agent starts inside the same supervisor, on a brief that resumes from that note.

The seat and epoch never change. If the new agent will not start, the old one is relaunched. The chat first replies "switching…", then posts the real outcome. `steward.agent` in rooms.json is saved only after the switch succeeds, and `--agent-from-config` uses it at the next start.

## Gotchas

- **Some tools are refused for unattended launch** by the unsafe-launch guard. A switch or start to them fails before touching the current agent, with the reason. The remedy is the operator's choice: run in a container, or accept the risk with `BASHY_ALLOW_UNSAFE_AGENT_LAUNCH=1`.
- Each unattended (`--yolo`) handoff needs the owner's own approval. Never a standing
  "always allow". Never drop a risk tag (owner, 2026-12-19).
- **A background agent with nobody at its terminal stalls on its tool's first approval prompt.** Take the keyboard with `bashy chat attach`, or start with `--yolo` and let the room be the oversight.
- **Budget:** genie's relays to the backing agent are capped by `BASHY_STEWARD_DAILY_USD` (USD per day; 0 means no cap).
- **A claim refused for "typed confirmation did not match the epoch"** means the typed text was not the epoch number shown. The refusal prints what it expected and what it received.
- **The seat belongs to one host and one OS account.** Read `bashy steward scope` to see which.
