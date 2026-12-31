---
id: 019adba0-0021-73c4-b6e2-14dd5705cb96
seq: 52
form: page
type: runbook
title: 'outpost: install, check, fix, upgrade'
description: Install or upgrade Bashy and Outpost together. Check the release, daemon, boot service, pairing, and satellite or master reachability with one command.
tags:
    - outpost
    - install
    - upgrade
    - pairing
    - troubleshooting
status: candidate
evidence: 'Sprint 770 story #3445. The public Linux installer upgraded rc.35 to rc.41 in a fresh Ubuntu container with a systemd service and a fixture satellite.'
created: "2026-12-02T08:00:00Z"
updated: "2026-12-31T07:45:57Z"
---

Run `bashy outpost check` on the computer that runs Outpost. Follow the one
next step, then run the check again. In `--json` output, `next_step` holds the
command, or `null` when there is no action to take. Ask the person before an
install, upgrade, or account change.

## Install or upgrade

The same installer updates Bashy and Outpost together. Run it in the shell
shown below.

| OS | Command |
|---|---|
| macOS or Linux | `curl -fsSL https://dhnt.io/install.sh \| sh` |
| Windows PowerShell | `irm https://dhnt.io/install.ps1 \| iex` |

## Troubleshoot

| Symptom | Command |
|---|---|
| Outpost is missing or behind | Run the installer above for your OS. |
| Another `bashy` or `outpost` runs before the installed copy (earlier on PATH; on Windows also in `C:\Windows\System32`) | Run the removal command printed by the check as an administrator. |
| The check says "too old: upgrade" | Run the installer above. A build that old lacks `doctor --json`, so the check reads its plain text and puts the upgrade first. |
| Outpost runs under more than one OS user | The check lists every process with its user, version, pairing name and admin port, names the one to keep (it holds the admin port or is paired), and prints the command that stops and removes the other. |
| The daemon is stopped and the boot service is registered | `outpost enable` |
| The boot service is missing or runs only at login | Run the service install command printed by the check. On Windows, use an elevated PowerShell. |
| The boot service belongs to another OS user, or its registration answers access denied | Run `outpost service install` as that user. The check prints the exact command and names the user. |
| The host is unpaired | `outpost register` using a one-time invite from your own account. |
| Paired with the master but no satellite tunnel is configured | `outpost satellite list` to find the satellite to attach. |
| Offline on the master for a satellite-paired host | Run `bashy outpost check` and read the reach row. The master tracks the pairing and the satellite carries the live tunnel. |
| Neither relay shows the host online | Run the `outpost reach` command printed by the check to inspect the route. |
| A host record says "not seen since DATE, probably uninstalled" | Remove that record from your account as the check says. If the computer still runs Outpost, start it there instead. |
| The local executable is unusable, and a trusted peer is available | `outpost repair binary --from <peer>` stages a replacement binary. |
| The newly installed Outpost build broke a working host and a previous binary is available | `outpost rollback` |

Run the check after a repair or rollback. If the same symptom returns, record
the daemon and reach details for diagnosis. Never loop on restart.

For publishing apps and sharing or keeping a host private, see
[Set up Outpost](set-up-outpost-install-pair-publish-apps-and-keep-a-host-private).

Once this computer is installed and paired, see
[Set up the team on this computer](set-up-the-team-on-this-computer) to
propose who holds the supervisor, manager, builder and assistant seats.
