---
id: be8b3a3572fa
kind: feature
title: 'connect 16: wakeup with no effort from the person: install runs it, genie drives it as a live agent, and the guide is measured with agents of each vendor feature p1'
seq: 3445
status: done
priority: p1
created: 2026-12-07T16:58:04.035518Z
assignee: claude-fable5.2
sprint: 808
sprint_id: 9aa3e2b0-dc9c-5f8b-9af0-b7aa785e6f86
sprint_title: 'Community foundations: measured reputation, cheap entry, lasting identity, and the first outside contribution'
closed: 2026-12-08T00:37:55.258658Z
closed_by: claude-fable5.2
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

## Run on a real host, 2026-12-07 (the dev box, at the owner's go)

The installed bashy was updated to the day's main first. Before: five tools found, none fully connected. After: all five connected (shell, MCP, inbox hooks, skill), and the survey says there is no next step.

What happened, in order:

1. `bashy wakeup --delegate` (genie): genie could not run. The installed build has no local model engine and no model was named, so the handover did nothing. Fixed the same day: when genie cannot run, each found tool is handed its own setup (bashy b9553b7d, with a test). The build question is todo 40341687.
2. `bashy wakeup --delegate all`: codex set itself up and reported in plain words. It skipped the login-shell change by itself, and found something the survey did not know: the session used a separate codex settings directory, so it wired that one too and recorded the finding in the local kb. The other four tools (claude, muse, agy, opencode) were refused at launch: `bashy delegate` will not start a tool with its approval gate off unless it is contained or the risk is accepted explicitly. Nothing was changed for them at this step.
3. The four were then connected with `bashy install-agent NAME --all --yes`, which needs no model. All four succeeded.
4. The inbox hook was seen working in a live Claude session on the next prompt, and in a signed-in agy session in a temp home (`TestAgyTurnHookLive`, both the first and the second turn).

Findings to act on:

- **Each tool setting itself up, unattended, works only for a tool whose launch is contained.** Four of five were refused. Either the setup hand-over runs the tool in a sandbox, or wakeup connects the tools itself with the model-free path and hands a tool only the vendor-specific look. The second is simpler and is what worked.
- **A partly connected tool is not picked up by `wakeup --apply`** (it says a connect was already tried), so an unattended run stops there. With the owner's rule that same-owner tools connect with no confirmation, `--apply --yes` should finish them, the codex login-shell part excepted.
- **The survey does not see a tool's alternative settings directory** (codex here). The guide should say so and the survey should check the tool's own variable for it.
- **Codex's hooks need a one-time approval inside codex before they run.** That is a step only the person can take; it needs an approval path or a plain statement in the report.
- Not run: genie on a hosted model, the steward's duty doing this on a schedule on a real host.

## Closed with the sprint, 2026-12-07

Accepted on what is built and shown: the install-time survey, per-tool due notes, the steward duties, the measured guide, and the run on a real host that connected all five tools and produced two fixes. What is left is carried as the todo "wakeup follow-ups".
