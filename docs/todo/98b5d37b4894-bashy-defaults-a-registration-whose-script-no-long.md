---
id: 98b5d37b4894
kind: bug
title: 'bashy-defaults: a registration whose script no longer exists is kept as ''own'' and the command exits 127'
seq: 3404
status: done
priority: p2
labels:
    - defaults
    - onboarding
reporter: claude
created: 2026-12-07T06:50:08.431518Z
assignee: claude-fable5.2
sprint: 806
sprint_id: 95b3c08c-a27e-5b21-8122-69fb9b0ad222
sprint_title: 'bashy: self-heal for agents — broken default commands repair themselves, one heal command says what is wrong and what to run'
closed: 2026-12-07T08:54:35.920037Z
closed_by: claude-fable5.2
---

Seen 2026-12-06 on the dev box after Sprint 805. bashy-defaults status shows about 30 default commands (onboard, outpost-profile, bashy-defaults itself, the service-door verbs) as 'own', registered to scripts under two deleted temporary directories (tmp.*/src/bashy/examples/...). Running any of them exits 127 with 'No such file or directory'. merge and apply keep them ('kept your own registration; --force replaces it'), and --force would also replace deliberate registrations (record and cast point at a working checkout).

Two causes to separate before fixing:
1. Product gap: an 'own' registration whose target file does not exist is not a choice to preserve. apply and merge should re-register it from the source pin and say so; status should show it as 'broken', not 'own'.
2. Leak: something registered defaults from a temporary BASHY_HOME into the real command registry (a test or script that set BASHY_HOME but not BASHY_COMMANDS_DIR). Find which one by the two directory patterns and the registration times.

Acceptance: a test with a registration pointing at a missing file shows 'broken' in status and is repaired by merge without --force; a registration pointing at an existing other file is still kept. The leaking test or script isolates the registry.

Workaround on a host: bashy commands rm NAME for each broken name, then bashy-defaults merge.

## Design note, 2026-12-06 (owner asked whether registrations belong in a cache folder)

No. A registration is a setting the person or an agent chose, so it stays in the config store (`~/.config/bashy/commands/NAME.yaml`); a cache may be deleted at any time, which would produce this same failure. The fragile part is what a default's record stores: an absolute path into one source tree. On this host the records are dated 2026-11-12 and point into a temporary `BASHY_HOME`, so they died with it.

Preferred repair for defaults only: record the script relative to the source pin (for example `src:bashy/examples/onboard/onboard.bsh`) and resolve it against the current `BASHY_HOME` when the command runs. Then a moved or temporary home cannot leave a dead path, and an upgrade needs no re-registration. Commands a person registers by their own path are unchanged. The `broken` status and the repair by `merge` above are still needed for records that already exist.
