---
id: 7646ad17d744
kind: feature
title: 'self heal: one embedded Bash# skill-script that reports what is wrong and the command that fixes it; update mode defaults to fetch'
seq: 3405
status: done
priority: p1
labels:
    - heal
    - onboarding
reporter: claude
created: 2026-12-07T07:05:44.435923Z
assignee: claude-fable5.2
sprint: 806
sprint_id: 95b3c08c-a27e-5b21-8122-69fb9b0ad222
sprint_title: 'bashy: self-heal for agents — broken default commands repair themselves, one heal command says what is wrong and what to run'
closed: 2026-12-07T08:54:36.825602Z
closed_by: claude-fable5.2
---

Sprint 806 story 2 (owner 2026-12-06: make it simple for agents to be informed and directed to the right path). bashy self heal [check|fix] [--json] runs examples/self-heal/self-heal.bsh from the binary's embedded copy, so it works when registrations or the source pin are gone. check: one row per item (binary, release source, default commands, outpost) with status, detail and the next command. fix: runs the safe repairs (fetch the release source, repair default registrations); a binary or outpost change is named with its command and needs the person's go. The daily update check defaults to fetch so the verified archive is already on disk. Acceptance: unit or harness tests for the rows and next commands; smoke on the dev box.
