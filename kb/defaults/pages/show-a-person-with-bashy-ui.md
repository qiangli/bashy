---
id: 01a2759a-0e15-7222-a0e2-7b0cfeb707c3
seq: 92
form: page
type: runbook
title: Show sprint stories, shaping progress or machines with bashy ui
description: When someone asks “show me the sprint stories”, “how is the shaping going?” or “show my machines, processor, memory and disk”, use one script to open a generated view and save it for repeat requests.
tags:
    - ui
    - script
    - view
    - sprint
    - stories
    - shaping
    - machines
    - cpu
    - memory
    - disk
status: candidate
evidence: Sprint 868. Both web examples ran in a sandbox with a fixture sprint and a local fake hub. Checked the generated pages for the story, host and local resource fields.
source:
    tool: codex-fb3415b3
    episode: ep-d0e589c6599a141e
created: "2026-12-14T17:29:20Z"
---

# Show a person a generated view

When someone asks to see data, write a short script that reads it and call `bashy ui` once. Let bashy draw the page. Never hand-write HTML or paste the raw rows into chat. Share the page location and the short summary from the receipt.

## “Show me the sprint stories and shaping progress”

In the project directory, run the following command.

```bash
bashy ui --surface=web -c 'sprint board --json; shape status --all --json'
```

Open the local file named in the receipt. The first section shows the sprint board with its stories. The second shows shaping progress across apps.

## “Show my machines and their processor, memory and disk use”

On a paired machine, run the following command.

```bash
bashy ui --surface=web -c 'paired-host ls --json; resource system --json'
```

The first section lists visible machines and their online status. The CPU, memory and disk readings in the second section belong to this machine only. Peer status does not supply remote readings.

## Keep a view for next time

If someone asks for the first view again, save the script once and use its name from then on.

```bash
bashy ui save project-progress -c 'sprint board --json; shape status --all --json'
bashy ui project-progress --surface=web
```

For an inline view, call the existing MCP `ui` command with `--json`. A refresh goes through the usual command gate and approval. Run scripts only at the person's request. On a paired machine, `bashy ui push project-progress` publishes a snapshot. Refreshing a hub page only reloads that snapshot.
