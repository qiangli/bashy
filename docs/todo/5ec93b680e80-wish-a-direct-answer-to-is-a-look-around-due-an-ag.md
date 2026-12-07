---
id: 5ec93b680e80
kind: enhancement
title: 'wish: a direct answer to ''is a look around due?'' (an agent wrote: bashy inspect context --json --fields wakeup) enhancement p3'
seq: 3454
status: todo
priority: p3
created: 2026-12-07T19:27:38.681683Z
---

Seen once, 2026-12-07, in the wake-up guide measurement (Sprint 809 story 16): asked to find out whether another look around the home is due without doing the look, codex gpt6.2-astra ran bashy inspect context --json (exit 0), then bashy inspect context --json --fields wakeup (exit 2, the flag is not accepted there), then bashy inspect context. The answer today is one sentence inside the notes array of the first-hop record, which an agent has to find by reading. What it expected: a field it could select. Options if this recurs: a wakeup object in the context record (due true or false, last look, command), or bashy wakeup --due. Nothing is built on one sighting (owner rule: file the wish, count recurrences).
