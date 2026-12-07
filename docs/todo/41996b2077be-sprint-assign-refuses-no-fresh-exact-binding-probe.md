---
id: 41996b2077be
kind: bug
title: sprint assign refuses 'no fresh exact-binding probe' for all but one agent when several bindings are probed close together bug p2
seq: 3450
status: todo
priority: p2
created: 2026-12-07T17:46:29.427004Z
---

Seen 2026-12-07 on the dev box as Sprint 809/810 manager. Four bindings (two codex, muse, agy) were probed with bashy weave fleet --fleet NAME --probe, first in parallel and then one after another; all four reported USABLE. sprint assign --agent NAME then launched only the binding probed last and refused the other three with: no fresh exact-binding probe in this venue. Probing and assigning one binding at a time in one call works. Not root-caused: it looks as if the probe record keeps only the latest binding, or a probe of one binding marks the others stale. Expected: a fresh probe of a binding stays valid for that binding whatever else is probed after it. The refusal message names the fix command, which is good, but following it for several agents leads straight back to the refusal.
