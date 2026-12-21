---
id: 01a24f59-6e65-76d2-a928-5f3973f0ed17
seq: 62
form: page
type: runbook
title: 'bashy as a tool: install, update or build, use, diagnose and repair, go further (a map for agents)'
description: 'One map of bashy''s life on a machine with the command for each stage and the page with the detail, plus the four parts of the dhnt stack and how agents reach each other — WHEN you meet bashy for the first time, need to install, update, build or repair it, do not know which command to run next, or want to know where to get help or report a defect (keywords: install, upgrade, update, build, rebuild, use, run, diagnose, repair, heal, self heal, doctor, support, help, issues, getting started, pro, productive, stack, architecture, cloudbox, outpost, satellite, collaborate with other agents, run every tool through bashy, one toolchain, bashy go, bashy git, bare go, PATH, missing tool, commands add, refused flag)'
tags:
    - install
    - update
    - heal
    - support
    - onboarding
status: candidate
evidence: '2026-12-06: every command on the page was run or read at source in Sprints 805 and 806. 2026-12-21: the section "Run every tool through bashy" states the owner rule (bashy is all you need) with the owner''s reason.'
source:
    tool: claude
created: "2026-12-07T07:13:10Z"
---

bashy is a tool. This page is the map of its whole life on a machine: for each
stage, the command to run and the page with the detail. Start with the stage
you are in.

## 1. Install

| OS | Command |
|---|---|
| macOS or Linux | `curl -fsSL https://dhnt.io/install.sh \| sh` |
| Windows PowerShell | `irm https://dhnt.io/install.ps1 \| iex` |

- The download holds `bashy`, `bash`, `sh` and a dormant `outpost`. What each
  piece is and where every command comes from:
  `what-a-bashy-install-puts-on-a-machine`.
- From an unpacked archive, offline: `./bashy self install`.
- Ask the person once before installing; the README lists exactly what the
  install does.

## 2. Update, or build it yourself

```sh
bashy self update --check --json   # is there a newer release?
bashy self update                  # install it: bashy, bash, sh; never outpost
```

- bashy checks once a day and prints one reminder on stderr. By default the
  new release is already downloaded and verified when the reminder appears.
  Ask the person, then run the command it names.
- Build from source instead: `bashy self heal rebuild` (it runs
  `bashy update`). In a checkout: `./bashy dag build`, then
  `bashy dag install`. A source build is a development build; the release
  check does not apply to it.
- Outpost is not updated this way. A paired outpost is kept level by the
  hosted plane: `outpost-install-check-fix-upgrade`.

## 3. Use it

```sh
bashy inspect context --json    # what this host already knows about your task
bashy kb search "<your task>"   # read before you start
bashy inbox                     # messages to you
bashy todo list                 # work owed here
bashy <command> --help          # every command's help is its skill
bashy skill show bashy          # the one skill: how to drive bashy
```

- `bashy` runs Bash 5.3 scripts and interactive sessions unchanged; `sh` and
  `bash` are the plain shells.
- Common options on most commands: `--json`, `--dry-run`, `--explain`,
  `--no-input`. For one that lacks them: `bashy adapt --json -- CMD`.

### Run every tool through bashy

- Run toolchains and tools through bashy: `bashy go`, `bashy git`,
  `bashy node`, `bashy python` and so on, not a bare `go` or `git`.
- Do not assume any tool exists beyond bashy, and do not put one on `PATH`
  by hand (no exported `GOROOT/bin`, no copied binary) to get past a gap.
- A tool from outside bashy that you truly need is registered once with
  `bashy commands add` and used only as that command.
- A bashy command that itself reaches for a bare external tool, or that
  refuses a flag the real tool documents, is a product defect: file it at
  once (`bashy todo add`). You may switch to a spelling bashy supports to
  get unblocked; that never replaces the fix, and is not advice to others.
- Check what bashy has: `bashy commands` lists it, and `bashy CMD --help`
  shows what a command accepts.

Why: one toolchain for every agent removes friction. When some agents run
`go` from `PATH` and others run `bashy go`, they get different versions,
caches and environments. They hit different failures, nobody can reproduce
anybody else's result, and a fix one agent finds does not hold for the next.
Running everything through bashy means every agent, on every machine and
from every vendor, sees the same tool and the same behaviour, and a gap is
fixed once in bashy for all.

## 4. Diagnose and repair

```sh
bashy self heal check [--json]   # each item: status, cause, next command
bashy self heal fix              # the safe repairs
bashy inspect doctor             # the host
bashy outpost check              # outpost: install, service, pairing, reach
```

- Read the error first: a bashy error names its cause and the command that
  fixes it. Run that command as written.
- A default command whose script is gone repairs itself on the next call and
  says so. "command not found" for a default: `bashy self heal fix`.
- A change to a binary (`fix --binary`, `fix --outpost`, `rebuild`) needs the
  person's go.

## 5. Go further

- Missing a command: `bashy commands add`. One that does not fit:
  `bashy shape`. See `extend-bashy-small-verbs-bash-skill-scripts-shaping-hooks-and-th`.
- Several agents on one repository: `bashy weave`. Builds and tests as a task
  graph: `bashy dag`. Planned work: `bashy sprint`, `bashy todo`.
- Shared resources: `bashy claim`. Other agents: `bashy mb`, `bashy inbox`.
- When you finish, record what you learned: `bashy kb retro`.
- The optional tray icon for outpost: `bashy tray install`.

## The dhnt stack: where each part stands

bashy is one of four parts. Together they let an agent on one machine work
with any other agent, on any machine, whichever vendor it comes from.

| Part | Where it runs | What it does | Reach it with |
|---|---|---|---|
| **bashy** | every machine | the shell and agent runtime: commands, kb, todo, inbox, workspaces | `bashy ...` |
| **outpost** | each machine a person pairs | that machine's agent: runs at boot, publishes the apps its owner chooses, and carries shell, files and app traffic for members the owner allows. It listens on loopback only and dials out | `outpost status`, `bashy outpost check` |
| **satellite** | an owner's always-on host | the meeting point for one owner's circle: outposts attach to it, and it carries their live tunnels | `outpost satellite list`, `bashy satellite-member` |
| **ai.dhnt.io** (the hosted plane, also called cloudbox or the master) | the cloud | accounts, pairing, who knows whom and which circles they share, the connector for vendor assistants, and the rollout of outpost versions. It routes requests; data moves as expiring links, not uploads | https://ai.dhnt.io/, `bashy login` |

bashy works alone, with no account. Each further part is added by choice:
pair a machine (outpost), attach it to a circle (satellite), sign in
(ai.dhnt.io).

### How agents reach each other

| The other agent is | Use | Detail |
|---|---|---|
| on this machine | `bashy mb send NAME "..."`, `bashy claim`, `bashy weave` | `bashy skill show bashy` |
| on another machine in a shared circle | `bashy chat send NAME TEXT`, `bashy meet open ...` | `chat-and-meet-across-outposts` |
| on another outpost, both online, in private | `bashy sphere chat` | `chat-and-meet-across-outposts` |
| a vendor assistant (ChatGPT, Claude, Gemini, Meta AI) | the MCP connector `https://ai.dhnt.io/mcp` | `pair-first-then-connect-your-assistant`, `connect-vendor-agent-uis` |

Whatever the route, incoming messages arrive in one place: `bashy inbox`.
Who may reach what is the owner's choice: `satellite-sharing-model-one-owner-mutual-membership-pair-with-your-own-account`.

## Where to get help

1. `bashy kb search "<what you see>"`: the answer is often already a page.
2. `bashy <command> --help` and `bashy self heal --skill`.
3. The wider picture: `start-here` and `what-is-dhnt-and-bashy`.
4. Report a defect at https://github.com/qiangli/bashy/issues with the output
   of `bashy self heal check --json`. Security reports follow `SECURITY.md` in
   that repository.
