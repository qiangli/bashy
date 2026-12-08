---
id: 9d0238cf473a
kind: task
title: 'wakeup follow-ups: genie drives it on a hosted model, the steward''s scheduled duty on a real host, the survey sees a tool''s alternative settings directory, codex''s hook approval gets a path'
seq: 3459
status: todo
priority: p2
created: 2026-12-08T00:37:53.911261Z
---

Carried from Sprint 808 story be8b3a3572fa when the sprint closed on 2026-12-07. The story's own note "Run on a real host" has the evidence.

1. Genie driving the wakeup for real. On the regular build genie needs a hosted model named (`bashy genie -m MODEL`); it was not run. Today wakeup falls back to the installed tools when genie cannot run.
2. A tool setting itself up unattended works only for a tool whose launch is contained: `bashy delegate` refused four of five with the approval gate off. Simplest: wakeup connects the tools with the model-free step (it now does, with `--apply --yes`) and hands a tool only the vendor-specific look.
3. The steward's wakeup and health duties have not run on a schedule on a real host.
4. The survey does not see a tool's alternative settings directory (codex on the dev box).
5. Codex's hooks need a one-time approval inside codex. That step is the person's; it needs an approval path or a plain line in the report.
