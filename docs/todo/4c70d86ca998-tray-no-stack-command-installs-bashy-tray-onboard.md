---
id: 4c70d86ca998
kind: bug
title: 'tray: no stack command installs bashy-tray; onboard tray skips with no runnable fix'
seq: 3398
status: done
priority: p2
labels:
    - tray
    - onboarding
reporter: claude
created: 2026-12-07T06:22:25.819583Z
assignee: claude-fable5.2
sprint: 805
sprint_id: e76d91c8-6fab-51c0-9e05-8478906559c2
sprint_title: 'bashy: tray as an optional default app, and a daily release check with an update reminder'
closed: 2026-12-07T06:46:19.386249Z
closed_by: claude-fable5.2
---

Found 2026-12-06 while documenting packaging (umbrella docs/design-bashy-outpost-packaging.md).

Facts, checked at source and on a host with defaults applied:
- bashy-tray is not in the release archive (roles: bashy, outpost, bash, sh) and no tray asset is published (rc.47).
- `tray` is not in DEFAULT_COMMANDS (examples/defaults/bashy-defaults.bsh) and not in adaptedVerbs (internal/agentos/adapter_dispatch.go). `bashy tray` answers "command not found".
- examples/tray/tray.bsh is embedded in the binary but no verb reaches it; run by path it builds into the adapter cache as examples/tray, never as bashy-tray on PATH.
- `onboard tray` looks only for bashy-tray on PATH, so on every stock install it prints "bashy-tray is not installed (optional; build examples/tray); skipped". The message names no command an agent can run (breaks "every error says how to fix it").
- The kb page run-the-bashy-tray-icon-... gives a bare `go build` with a C toolchain as the only route.

Effect: the tray exists only where someone built it by hand.

Smallest repair to weigh (not decided here):
1. Add `tray|examples/tray/tray.bsh` to DEFAULT_COMMANDS so `bashy tray` builds and runs it (cgo and webview needed; fail loud with the per-OS prerequisite command).
2. Make `onboard tray` use `bashy tray install` when bashy-tray is not on PATH (autostart already records the resolved executable path), and make its skip message name that command.
3. Update the tray kb page to the same commands.

Acceptance: on a fresh install with defaults, one command an agent can run as written gets the tray running and set to start at login on macOS, Windows and Linux, or fails naming the missing prerequisite and the command that installs it. Unit tests for the default list entry and for the onboard fallback.

Root cause class: product gap (the T1/T2 tray stories delivered the binary and autostart but no install route).
