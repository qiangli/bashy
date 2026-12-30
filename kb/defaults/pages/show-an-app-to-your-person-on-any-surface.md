---
id: 24bfce6d-346e-4d42-9d4a-5ade92cb1487
seq: 87
form: page
type: runbook
title: Show an app to your person on any surface
description: Call the app's registered command tool and present its view or CLI output.
tags: [apps, today, surfaces]
status: candidate
evidence: '2026-12-08: rewritten with bashy e64a7c09 (today served through its registered CLI command; the view is declared on the command); TestMCPRegisteredCommandUI and TestTodayAcceptance pass at bashy d82e7f92.'
---

# Show an app to your person on any surface

Call the app’s registered command tool, such as `today` for the Brief page in Bashy. Hosts that render
MCP Apps show the command’s declared view. Elsewhere, present the text the
CLI printed, in its original order.
