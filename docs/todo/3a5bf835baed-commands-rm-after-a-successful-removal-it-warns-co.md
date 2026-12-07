---
id: 3a5bf835baed
kind: bug
title: 'commands rm: after a successful removal it warns ''command is not retired; retire it before removal'', which misleads agents'
seq: 3420
status: done
priority: p2
created: 2026-12-07T12:32:37.332612Z
closed: 2026-12-07T20:26:47.520162Z
---

Seen in the dhnt sentences practical test (Sprint 807, 2026-12-07). bashy commands rm NAME on a command just added prints 'removed command NAME' and exits 0, then 'warning: command NAME is not retired; retire it before removal'. The removal is already done, so the warning names a step that can no longer be taken: bashy commands retire NAME then fails with 'no command'. Two band L3 agents took extra steps because of it and one re-added the command it had been asked to remove. Expected: no warning after a completed removal, or a warning that says what, if anything, is left to do.
