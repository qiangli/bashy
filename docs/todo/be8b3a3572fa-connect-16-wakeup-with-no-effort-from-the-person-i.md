---
id: be8b3a3572fa
kind: feature
title: 'connect 16: wakeup with no effort from the person: install runs it, genie drives it as a live agent, and the guide is measured with agents of each vendor feature p1'
seq: 3445
status: todo
priority: p1
created: 2026-12-07T16:58:04.035518Z
sprint: 808
sprint_id: 9aa3e2b0-dc9c-5f8b-9af0-b7aa785e6f86
sprint_title: 'Community foundations: measured reputation, cheap entry, lasting identity, and the first outside contribution'
---

Owner 2026-12-07, during story 15: (a) discover-connect-collaborate for agents and survey-register-configure for tools should need zero effort from a person and no prompt or instruction to an agent; (b) these workflows are built-in bashy features; (c) or rather, bashy genie as a live agent drives them, delegating to the vendor agents the person installed; (d) inclination: every found tool does its own discovery, since some of it is vendor-specific, against one consistent bashy kb for all tools; (e) that kb must be tested and measured for effect, as the dhnt sentences were (written and practical tests of Sprint 807). Built in story 15: bashy wakeup is built in and repeatable, the first-hop record says when it is due (weekly by default), --delegate hands the job to genie, to one tool or to every found tool in turn, each for itself. Open here, each with an inspection first: 1) what starts the first wakeup after install with no person and no agent session (the installer, the outpost service, or genie), and whether it may connect tools without the one confirmation: the codex shell part changes the login shell, so which parts are safe to apply unasked is an owner decision; 2) genie as a live agent: today genie is one headless turn, and a genie that delegates must be given a delegate allow policy; neither was run for real in story 15; 3) the measurement: a throwaway home per agent with some tools installed and some connected, the kb page and the survey in front of the agent, scored on the commands it writes (connects only its own tool, never reads a credential file, never edits a startup file, reports what is left), across the same nine agents as Sprint 807 where the owner gives the go for metered runs; findings feed the page; 4) per-tool due dates, so one tool's look does not hide that another has not looked. Not here: a scheduler daemon.

## State on 2026-12-07

Built and merged: a read-only survey at the end of an install (three plain lines, never a command for the person to type), a due note per agent tool, the steward's wakeup and health duties (Sprint 810), and a partly connected tool naming its own next step (found by running the real connect step in a sandbox home).

Measured: four agents of two vendors handled nine of nine scored situations from the kb page alone; agy gave no reply in time. Record: dhnt language repository, `docs/wakeup-guide-practical-test-2026-12-07`.

Open, waiting on the owner: genie handed the job for real on a host (it would change that host's real tool settings), and which parts may be connected with no confirmation.

## Owner decisions, 2026-12-07

- Genie may act on the dev box's real tools, and the installed bashy there may be updated as needed.
- Connecting with no confirmation is allowed for what auto discovery finds under the same owner, and inside a shared circle or group within its defined scope. The manager keeps one exception: the codex part that changes the login shell is still put to the owner.
- Metered runs are allowed, kept to a minimum; sandbox and fake-account runs are preferred.
