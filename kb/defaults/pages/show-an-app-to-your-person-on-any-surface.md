---
id: 24bfce6d-346e-4d42-9d4a-5ade92cb1487
seq: 87
form: page
type: runbook
title: Show an app to your person on any surface
description: Call the app's full-view MCP tool and present its chosen surface without rewriting the page.
tags: [apps, today, surfaces]
status: candidate
---

# Show an app to your person on any surface

Call `today` for the complete `dhnt.today/v1` page. The response carries a
`surface` choice based on the connected client's catalog entry. Present all
sections and items in their returned order. Do not summarize the page in
different words.

- `inline`: show the `ui://bashy/today` MCP App card. Its answer buttons call
  `today_answer` directly through the MCP tool path.
- `window`: open the returned local URL with `bashy app`; put Needs you
  answers in a `bashy form add --open` form when the host has forms. Dots and
  Duet use this route.
- `link`: print the returned URL for a remote client without a local Bashy
  machine.
- `text`: print the returned sections, including item IDs and next commands.

The same rule applies to any app that provides a complete view. Use
`bashy show-app APP [--client NAME]` on a Bashy machine.

## Surface register

Browser-based UIs come first: the vendors' web and desktop apps, and their native mobile apps. Terminal support follows later.

| View | Surface | Technique |
|---|---|---|
| today | assistant with inline cards (ChatGPT, Claude: web and desktop) | `ui://bashy/today` card (local) or `ui://dhnt/today` (dhnt.io gateway) |
| today | browser assistant without inline cards (Duet, dots) | link to the signed-in today at dhnt.io; the reply lists the same sections |
| today | vendor mobile app (cards not yet verified) | link to the signed-in today at dhnt.io, opened in the phone's browser |
| chat or meet room | browser assistant without inline cards | link to the room's page; never re-summarize the room |
| chat or meet room | terminal agent (later) | `bashy meet serve ROOM` and open a local browser tab with the same interface |
| today | terminal agent (later) | `bashy today` text render |

A gap with no technique here is filed as a todo labelled `surface-gap` and
discussed with the owner before anything is built for it.
