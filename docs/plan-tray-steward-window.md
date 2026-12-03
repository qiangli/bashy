# Plan: the tray's Steward window (status, switch, start, stop)

## Goal

The tray gets a **Steward** item. It opens one window where the person can chat with the steward, see its state, switch the backing agentic tool, and start or stop it. Closing the window, or quitting the tray, leaves the steward as it is: a running steward keeps running.

## What exists

- The tray item "Chat with steward" opens meet's private steward chat (`/?dm=steward`) in the tray's webview (`examples/tray/main.go`).
- The meet SPA (`yoke/pkg/meet/web`) renders that chat. It is embedded from the tracked `artifact/`, which the build promotes from `web/dist`.
- Switching works by typing `switch to AGENT` in the chat. This goes through meet's `SwitchPermanentRole` host hook, which bashy implements in the front door and in the meet adapter (`yoke/meet/`).
- `bashy steward status|start|stop|switch` are the verbs. Taking a vacant seat needs typed confirmations at a real terminal: `authorize` + `claim`. The only verifier is `cli-pty`, so no unattended path exists.

## Decisions

- **Name.** Rename the existing item to **Steward**, so there is one item and one window. A second item would duplicate it.
- **Start from a vacant seat stays attended.** The window's Start button opens a terminal window that runs `authorize`, `claim` (where the person types the epoch) and `start`. No new verifier is added, and the web page never takes the seat by itself. This needs no security change.
- **Start with a seat already held** by this host's live claimant starts directly. That path is what `steward start` already does.
- **Owner only.** Every steward control (status, switch, start, stop) is accepted only from the host's own human. This also closes a gap: today the private chat's owner is whoever opened it, so a remote member signed in to meet could switch this host's steward from their own chat.
- **Closing the window does nothing to the steward.** The supervisor is already a detached process; the tray only opens a page.

## Stories

1. **yoke meet: steward control API + host-owner gate.** Add a `meet.StewardHost` hook interface (Status, Start, Stop) and owner-only routes:
   - `GET /api/steward` returns status and the agents that can be selected.
   - `POST /api/steward/switch {agent}` goes through the existing switch hook, replying in the DM.
   - `POST /api/steward/start {agent}`.
   - `POST /api/steward/stop`.
   The routes refuse anyone who is not the host human, and the chat `switch to` command gets the same gate. Unit tests cover owner, non-owner and a nil hook.
2. **bashy: StewardHost implementation.** Implement it in both the front door and the meet adapter:
   - Status reads the seat and the session record.
   - Agents come from the fleet's operable agents.
   - Stop runs `steward stop` in the background and posts the outcome to the private chat.
   - Start either starts directly (seat held) or opens an attended terminal (seat vacant or lapsed) on macOS, Windows and Linux.
   Unit tests use fakes.
3. **yoke meet web: Steward panel.** In the steward's private chat, a bar shows the seat state, agent and epoch, an agent picker with a Switch button, and Start/Stop buttons. It refreshes after each action. The build is promoted to `artifact/`.
4. **bashy tray: Steward item.** Rename the item, keep the window behaviour (open or focus), and confirm that Exit never stops the steward. Unit test.
5. **kb:** update the steward runbook with the window.

## Non-goals

- A new seat verifier, or any unattended seat acquisition.
- Changes to the steward supervisor itself.

## Verification

- Unit tests: yoke `pkg/meet` (API, gate, switch gate) and bashy `internal/agentos` (host hooks), plus `examples/tray`.
- SPA: `pnpm build` and the typecheck.
- Live, on the dev box:
  1. Open the window from the tray.
  2. Status shows vacant.
  3. Start opens a terminal and the claim succeeds.
  4. The steward runs.
  5. Switch to another codex agent succeeds.
  6. Stop writes a note.
  7. Close the window and confirm the steward is unchanged.
