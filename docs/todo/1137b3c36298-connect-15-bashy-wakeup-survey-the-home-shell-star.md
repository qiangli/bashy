---
id: 1137b3c36298
kind: feature
title: 'connect 15: bashy wakeup: survey the home (shell startup files, agent tools and their agents, toolchains), say what to configure, and do it in one step or hand it to one agent feature p1'
seq: 3444
status: done
priority: p1
created: 2026-12-07T16:43:35.66203Z
assignee: claude-fable5.2
sprint: 809
sprint_id: 26f045c7-76e7-5005-87c6-c130df37150b
sprint_title: 'Discover, connect, collaborate: one view and one step for every agent tool on a host'
closed: 2026-12-07T17:46:05.612633Z
closed_by: claude-fable5.2
---

Owner 2026-12-07: add a bashy wakeup, like the /init of the agent tools, but for the person's home instead of one repository. It surveys the shell startup files and dotfiles, finds and registers every supported agent tool (claude, codex, muse, agy, opencode) and their agents, and hands the result with a kb page to genie or one found agent, which configures bashy with those tools and the supported toolchains (git, npm, cargo and so on). Purpose (owner): make bashy's integration with a person's system and outpost as painless as possible, above all for people who are not technical, and for the benefit of other agents. Inspection at source 2026-12-07: install-agent --all with no tool already finds the five tools and connects each (shell, MCP, inbox hook, skill) after one confirmation; inventory already takes stock of apps, browsers and CLI agents; agent list has the registered agents; outpost check gives the host situation; toolchain/ holds the supported toolchain names. Nothing surveys the shell startup files, joins these into one answer, or hands the job to an agent. Slice (KISS): one Bash# skill-script examples/wakeup/wakeup.bsh, registered as a default command, composing those verbs. wakeup: read-only survey, plain table and one next step; --json: schema bashy-wakeup-v1; --apply [--yes]: connect every found tool through install-agent --all; --brief: the brief an agent gets (guide and survey); --delegate [AGENT]: hand the brief to one agent, genie when none is named. One agent, not all: several agents editing the same settings files at once would collide. The survey reports existence only, never file contents, and does not look at credential files. A kb page in kb/defaults holds the reference (shell startup files, dotfiles, the instruction file each tool's /init writes) and points to the command. Tests with fakes for bashy and the tools in a throwaway home. Not in the slice: editing a shell startup file, installing a missing tool or toolchain, a new sentence in the dhnt list, Windows-specific rows beyond the PowerShell profile.
