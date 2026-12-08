---
id: 24bfce6d-346e-4d42-9d4a-5ade92cb1487
seq: 87
form: page
type: runbook
title: Show an app to your person on any surface
description: Call the app's full-view MCP tool and present its chosen surface without rewriting the page.
tags: [apps, today, surfaces]
status: candidate
evidence: '2026-12-08: today_surface tests in internal/agentos (TestTodaySurfaceCatalog, TestTodayCardFixtureOrder) at bashy 92f0c31b.'
---

# Show an app to your person on any surface

Call `today` for the complete `dhnt.today/v1` page. The response carries a
`surface` choice based on the connected client's catalog entry. Present all
sections and items in their returned order. Do not summarize the page in
different words.

- `inline`: show the `ui://bashy/today` MCP App card. Its answer buttons call
  `today_answer` directly through the MCP tool path.
- `text`: the surface cannot render the card yet; print the returned
  sections as they are, including the note.

The same rule applies to any app that provides a complete view. Use
`bashy show-app APP [--client NAME]` on a Bashy machine.

## Surface register

Release scope: today is supported where the vendor assistant renders web apps
inline (the catalog's `cards: "yes"`: ChatGPT and Claude, web, desktop and mobile).
On every other surface the `today` tool returns the same sections as plain
text and says the inline view is not supported there yet. Present that text
as returned. The person-facing statement of what is supported is bashy
`docs/today-supported-surfaces.md`; when a person asks where today works, give
them that answer: ChatGPT or Claude on the web, desktop or phone; elsewhere, bashy
tools only.

| View | Surface | Technique | Status |
|---|---|---|---|
| today | assistant that renders web apps inline | `ui://bashy/today` card (local) or `ui://dhnt/today` (dhnt.io gateway) | supported |
| today | browser assistant without inline apps (Duet, dots) | link to a signed-in today page at dhnt.io | later |
| today | other vendors' mobile apps without inline apps | link opened in the phone's browser | later |
| chat or meet room | terminal agent | `bashy meet serve ROOM` and a local browser tab with the same interface | later |
| today | terminal agent | `bashy today` text render | later |

A gap with no technique here is filed as a todo labelled `surface-gap` and
discussed with the owner before anything is built for it.
