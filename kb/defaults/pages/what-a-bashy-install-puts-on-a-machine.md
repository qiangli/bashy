---
id: 01a24f39-5085-7979-bb94-2e76853ddb84
seq: 61
form: page
type: fact
title: 'What a bashy install puts on a machine, and how to update it: binaries, subcommands, default commands, tray, self update'
description: 'The five layers a command can be in after install (archive binary, compiled-in subcommand, adapted verb, default registered command, unregistered example), the optional tray, and the bashy-only update with its daily reminder — WHEN you need to know whether bashy, outpost, supervisord, the tray or any verb is present on a fresh install, why a command is ''not found'', what the update reminder means, or how to update bashy without touching outpost (keywords: packaging, download, archive, outpost, supervisord, bashy-tray, tray, bashy-defaults, registered command, self install, self update, upgrade, new version, update available, BASHY_UPDATE_CHECK)'
tags:
    - packaging
    - install
    - update
    - outpost
    - supervisord
    - tray
status: candidate
evidence: '2026-12-06: rc.47 archive checksum-verified and listed; dist_package.py ROLES, adaptedVerbs, DEFAULT_COMMANDS and both supervisord.go files read; Sprint 805 unit tests for self update and onboard tray'
source:
    tool: claude
created: "2026-12-07T06:38:05Z"
---

## The short answer

One download, two binaries. The release archive holds `bashy`, `bash`, `sh`
and a dormant `outpost`, under one installer, one `checksums.txt` and one tag.
bashy runs outpost as a separate program and never links it.

## Which layer is a command in

| Layer | Present when | Examples | How to check |
|---|---|---|---|
| 1. Binary in the archive | unpacked | `bashy`, `bash`, `sh`, `outpost` | `command -v NAME` |
| 2. Compiled-in subcommand | layer 1 | `bashy supervisord`, `outpost supervisord`, `bashy service`, `bashy self update` | `bashy NAME --help` |
| 3. Adapted verb (script embedded in `bashy`) | layer 1 | `jq`, `tar`, `tree`, `podman` | `bashy NAME --help` |
| 4. Default registered command | the first `bashy self install` reached the network | `onboard`, `outpost-profile`, `apps`, `tray` | `bashy-defaults status` |
| 5. Example that is not a default | someone built or registered it | `klatch`, `calendar` | `bashy commands list` |

- A layer-3 or layer-4 command backed by its own Go module is built on first
  use, and may first fetch the release-pinned source (`bashy src fetch bashy`),
  so its first run can need the network.
- Layer 4 is best effort at install. When defaults are missing, run
  `bashy src fetch bashy`, then
  `bashy --bashsharp "${BASHY_HOME:-$HOME/.bashy}/src/bashy/bundled/defaults/bashy-defaults.bsh" apply`.
  After an upgrade: `bashy-defaults merge --upgrade`.

## Bashy's own sprints

The source kept under `$BASHY_HOME/src` includes the sprints and stories of
bashy itself. They are hidden from the pages and lists. A person who wants to
help build bashy opens `bashy app`, Settings, "Bashy's own sprints", Show.

## Supervisor

Two built-in subcommands, no extra binary.

- `outpost supervisord` is init. `outpost service install` registers it with
  the OS. Its only children are `outpost start` and `bashy supervisord`.
- `bashy supervisord` is the service monitor for `bashy service` units.

Never add a second monitor, and never have another process start or stop
outpost or a unit.

## Tray (optional)

The tray icon shows whether outpost is running and paired, and opens its admin
and apps pages. It is a default registered command that is built only when
first used, because it needs a C toolchain and the platform webview.

```sh
bashy tray install     # build on first use, then start the tray at every login
bashy tray             # run it now
bashy tray uninstall   # remove the login entry
```

Recommend it once a person has outpost running and uses it day to day; do not
install it unasked. Prerequisites per OS and `tray.yaml`:
`run-the-bashy-tray-icon-prerequisites-trayyaml-and-login-autostart`.

## Updating bashy

```sh
bashy self update --check --json   # current, latest, update_available, command
bashy self update                  # install the latest release
bashy self update --mode off       # or notify, or fetch (default)
```

- `bashy self update` replaces `bashy`, `bash` and `sh` only. It never
  installs or restarts outpost: outpost versions are rolled out by the hosted
  plane, so do not upgrade outpost by hand to match.
- Once a day, on the first bashy command, a background check asks GitHub for
  the latest release. When one is newer, bashy prints one reminder a day on
  stderr (a `bashy-hint-v1` line for an agent). Ask the person, then run the
  command it names.
- By default (`fetch` mode) the check also downloads and verifies the archive
  ahead of time, so the update is a local copy; `notify` only reminds.
  `BASHY_UPDATE_CHECK=off|notify|fetch` overrides the stored mode for one
  process.
- No check runs for `sh` or `bash`, in CI, on a sealed or offline install, on a
  development build, or when a package manager or release mirror owns the
  install.
- A running bashy keeps the old binary until it exits. After an update run
  `bashy-defaults merge --upgrade` for new default commands and kb pages.
- New machine, or the pair together: use the installer or
  `bashy self install` (see `outpost-install-check-fix-upgrade`).

## When something is wrong

`bashy self heal check` gives one row per item with its cause and the next
command; `bashy self heal fix` runs the safe repairs. A default command whose
script is gone repairs itself on its next call. The whole map, with where to
get help: `bashy-as-a-tool-install-update-use-diagnose-go-further`.
