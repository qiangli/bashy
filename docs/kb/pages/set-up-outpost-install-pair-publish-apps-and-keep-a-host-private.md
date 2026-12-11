---
id: 01a1b809-6399-729b-8f2a-4e1f077c6b3a
seq: 12
form: page
type: runbook
title: 'Set up outpost: install, pair, publish apps, toggle built-ins, elevate, keep a host private'
description: 'End-to-end outpost setup for a host joining a satellite: installer, outpost register, status, apps add/list/rm, builtins set and service units, outpost connect/ssh/scp, and what is shared by default — WHEN installing or pairing a new host, publishing a local web app, or locking a host down (keywords: outpost, install, register, pair, pairing code, apps add, require-login, trust-cloud-identity, builtins, service, connect, elevation, ssh, scp, private, share)'
tags:
    - outpost
    - install
    - pairing
    - apps
    - builtins
    - elevation
    - privacy
status: candidate
evidence: '2026-11-07: every command and flag checked against outpost <cmd> --help and bashy service list on the current release; defaults from outpost/docs/settings.md and docs/pairing.md; install one-liners from the bashy README; S606 S6 2026-11-10: multi-satellite row switched to single-daemon `outpost satellite attach`; outpost-profile workaround marked legacy'
source:
    tool: claude
created: "2026-11-07T22:03:05Z"
updated: "2026-12-11T00:39:29Z"
---

## Install

```sh
curl -fsSL https://dhnt.io/install.sh | sh          # macOS / Linux
```

```powershell
irm https://dhnt.io/install.ps1 | iex               # Windows PowerShell
```

## Pair with a satellite

Get a one-time code (short-lived, single use) from the satellite owner console: Hosts, Generate invite code. Pair with your OWN account (see the satellite sharing page):

```sh
outpost register --code "$PAIRING_CODE" --server "$SATELLITE_URL" --name "$(hostname)" --as-owner-node
```

`bashy login` is an equivalent front door. For a non-interactive satellite code, `--as-owner-node` accepts that the code issuer owns this host. `--server` defaults to the official portal and `--name` to this machine's hostname. Pairing into the default config dir installs the per-user OS service and starts the daemon. Save the printed recovery code (also stored under `${XDG_CONFIG_HOME:-$HOME/.config}/matrix/`); it is the only way to re-pair if both the access token and the tunnel are lost. For start-at-boot without login, run `outpost service install` (admin).

## Check

```sh
outpost status            # pairing, built-ins, outbound (--json available)
outpost peers status      # other hosts on the account: online/offline
outpost doctor            # boot readiness
```

## Publish apps

```sh
outpost apps add "$APP" --url http://127.0.0.1:$PORT --require-login [--trust-cloud-identity]
outpost apps list                 # this host;  outpost apps list "$HOST_NAME" for a paired host
outpost apps rm "$APP"
```

- `--require-login` limits the app to authenticated, authorized accounts (owner or sharee). Without it the app is not gated by sign-in; leave it off only for something meant to be public.
- `--trust-cloud-identity` forwards the vouched account as `Remote-User`/`Remote-Email` (an app with its own SSO reads it; `outpost apps secret "$APP"` prints the HMAC secret it needs).
- `--elevation-required` additionally demands the host's OS password.
- App URL on a satellite: `$SATELLITE_URL/matrix/h/$HOST_NAME/app/$APP/`; it needs sign-in and elevation.

## Built-in routes and services

```sh
outpost builtins show
outpost builtins set --shell off --desktop off --clipboard off      # on|off each; only flags passed change
outpost builtins set --service files=on --service ollama=off        # service units, live
bashy service list                                                  # names the units
```

## Elevate, ssh, scp

```sh
outpost connect "$HOST_NAME"                     # OS password once; cookie lasts 1 h idle / 8 h absolute
outpost ssh "$HOST_NAME" uname -a
outpost scp ./file "$HOST_NAME":/tmp/file        # --safe for binaries (staged + atomic rename)
```

A host whose `ssh` app is shared with you needs no password: that grant is the authority (a grant on another app of the same host does not open ssh). Agents pass the password on stdin with `--stdin`.

## What is shared by default, and keeping a host private

You share apps, never a host. Every share names one app on one host; the built-ins `shell`, `desktop`, `clipboard`, `ssh` (sftp rides on ssh) and `files` are apps like any other, shared by name and only by name:

```bash
outpost apps share ssh --email bob@example.com      # bob may open an ssh session; nothing else
outpost apps share board --circle family            # the published app board; shell/desktop/ssh stay closed
outpost apps shares                                 # every grant on this host, one row per app
```

- Built-in routes are ON by default for the owner after elevation. A member reaches a built-in only when that built-in is shared with them; a grant on `board` opens neither `shell` nor `ssh`. The console's host share dialog lists the enabled built-ins beside the published apps, same checkbox.
- Nothing is shared with other members until the owner shares an app. "A host shared with me" in listings means "a host with at least one app shared with me", not a grant of its own.
- Service units ship disabled, except the LAN sshd on port 2222 (mDNS-advertised). Cluster join is opt-in.
- To keep a host private: share no app on it; turn off routes you do not use (`builtins set --shell off --desktop off --clipboard off --ssh off --sftp off`); `--service sshd=off` closes the LAN listener; publish apps only with `--require-login` (and `--elevation-required` where it matters). A machine that should only ssh out can pair with `outpost register --client-only` (it can never be a share target).

## More

- Several satellites at once: attach the single daemon to each (`bashy outpost satellite attach`, list with `bashy outpost satellite list`). The `outpost-profile` multi-instance workaround is legacy: kept until concurrent attachments ship, do not build on it.
- Never `pkill`/`killall` outpost by pattern: it is the only remote path to the host. Use `outpost restart` / `outpost disable`.
