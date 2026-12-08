---
id: 01a2516f-4b54-7b27-b0fb-6c7f7aa8bb7b
seq: 64
form: page
type: runbook
title: 'Wake up on a host: bashy wakeup, shell startup files, dotfiles and the agent tools'' instruction files'
description: 'bashy wakeup surveys a home (shell startup files, the agent tools claude, codex, muse, agy and opencode and their agents, toolchains, outpost) and connects bashy to what it finds; with the reference tables it relies on: which shell reads which startup file, what the dotfiles in a home are, and which instruction file each tool''s /init writes. WHEN an agent arrives on a computer for the first time, bashy or a new agent tool was just installed, inspect context says a look is due, or a person asks to set bashy up (keywords: wakeup, init, rc files, bashrc, zshrc, profile, dotfiles, CLAUDE.md, AGENTS.md, GEMINI.md, install-agent, connect, toolchain, setup)'
tags:
    - wakeup
    - onboarding
    - dotfiles
    - agents
    - setup
status: candidate
evidence: bashy examples/wakeup tests with fakes (GOWORK=off go -C examples/wakeup test ./...), Sprint 809 story 15
source:
    tool: claude-ebee7905
created: "2026-12-07T16:56:18Z"
updated: "2026-12-07"
---

`bashy wakeup` looks around a person's home once and connects bashy to what is there. It is to a home what an agent tool's `/init` is to a repository. It is built in and is a Bash# skill-script (`examples/wakeup/wakeup.bsh`): the command and its guide are one file. Read the guide with `bashy wakeup --skill`.

## The command

| Say | What comes back |
|---|---|
| `bashy wakeup` | the survey as a table and one next step; read-only |
| `bashy wakeup --json` | the same as one object, schema `bashy-wakeup-v1`: `rows`, `next_step`, `changes` since the last look |
| `bashy wakeup --apply` | connects every agent tool found, after one confirmation; `--yes` when the go was already given |
| `bashy wakeup --delegate` | hands the job to genie, bashy's own agent, which hands each found tool its own setup in turn |
| `bashy wakeup --delegate NAME` | hands one tool its own setup |
| `bashy wakeup --delegate all` | the same for every tool found, one after another |

On a fresh install, `bashy self install` surveys the home and reports how many agent tools it found, how many still need connecting and what to do next. On a later install it surveys again when due. Running the survey leaves tool settings alone.

Each agent tool gets its own reminder in `bashy inspect context` before its first survey and when its last survey is at least seven days old. One tool's survey leaves the others' reminders in place. Set `BASHY_WAKEUP_DAYS` to change the interval, or to 0 to turn off the reminders and install-time survey. A repeat survey reports changes since the last look. `bashy wakeup --apply` skips tools already connected.

Rules: the survey says that a file exists and never what is in it; it does not look at credential files; do not edit a shell startup file to make something work; each tool changes only its own settings.

## Which shell reads which startup file

| Shell | Login shell reads | Interactive shell that is not a login shell reads |
|---|---|---|
| sh, dash | `/etc/profile`, `~/.profile` | the file named by `$ENV` |
| bash | `/etc/profile`, then the first of `~/.bash_profile`, `~/.bash_login`, `~/.profile` | `~/.bashrc` |
| zsh | `~/.zshenv`, `~/.zprofile`, `~/.zshrc`, `~/.zlogin` | `~/.zshenv`, `~/.zshrc` |
| fish | `~/.config/fish/config.fish` and `~/.config/fish/conf.d/` | the same |
| ksh | `/etc/profile`, `~/.profile` | the file named by `$ENV`, usually `~/.kshrc` |
| csh, tcsh | `~/.cshrc` or `~/.tcshrc`, then `~/.login` | `~/.cshrc` or `~/.tcshrc` |
| PowerShell | the file named by `$PROFILE` | the same |

- A bash login shell does not read `~/.bashrc` unless `~/.bash_profile` sources it.
- A macOS terminal starts a login shell; a Linux terminal window usually does not.
- A command an agent runs (`sh -c`, `bash -c`) is neither login nor interactive: it reads none of these except `~/.zshenv` and the file named by `$BASH_ENV`. A `PATH` set only in an rc file is missing there. That is why an agent tool is connected through its own settings (`bashy install-agent`), not through an rc file.

## What the dotfiles in a home are

A leading `.` only hides a name from a plain listing; it protects nothing.

| Kind | Examples | Note |
|---|---|---|
| Shell startup | `.profile`, `.bashrc`, `.zshrc` | the table above |
| History and state | `.bash_history`, `.zsh_history`, `.viminfo` | can hold secrets typed on a command line |
| Credentials and keys | `.ssh/`, `.gnupg/`, `.netrc`, `.aws/`, `.kube/`, `.npmrc`, `.git-credentials` | never read, list or copy these; use `bashy secret` |
| Tool settings | `.gitconfig`, `.vimrc`, `.tmux.conf` | one program's preferences |
| Standard directories | `.config/`, `.local/`, `.cache/` | settings, data and programs, disposable caches |
| Language tools | `.cargo/`, `.rustup/`, `.npm/`, `.nvm/`, `.m2/` | downloads; large; rebuilt when deleted |
| Agent tools | `.claude/`, `.codex/`, `.gemini/`, `.config/opencode/`, `.bashy/` | settings, skills, sessions |

## The instruction file each tool's /init writes

`/init` makes a tool read a repository and write an instruction file that it loads at the start of every later session there. Each tool also reads a per-user copy in the home.

| Tool | Repository file | Per-user file |
|---|---|---|
| claude | `CLAUDE.md` | `~/.claude/CLAUDE.md` |
| codex | `AGENTS.md` | `~/.codex/AGENTS.md` |
| opencode | `AGENTS.md` | `~/.config/opencode/AGENTS.md` |
| agy | `GEMINI.md` | `~/.gemini/GEMINI.md` |
| genie (bashy's own) | `GENIE.md` | none |

`AGENTS.md` is the name most tools share. The per-user file for muse is not recorded here: if you are muse, find it and add it to this page.

## When a message arrives

| Tool | User settings | Project settings | When you get the inbox hint |
|---|---|---|---|
| muse | `$XDG_CONFIG_HOME/muse/settings.json` (default `~/.config/muse/settings.json`) | `.muse/hooks.json` in a trusted workspace | At session start and on each submitted prompt (`SessionStart`, `UserPromptSubmit`) |
| agy | `~/.gemini/config/hooks.json` | `.agents/hooks.json` | At session start and before an invocation (`SessionStart`, `PreInvocation`) |
| opencode | No turn hook | No turn hook | The next bashy shell command prints an unread hint on stderr. Run `bashy inbox` to read the message. |

Both muse events fired with its echo provider. The agy event names and settings came from its built-in documentation and binary. A live agy turn remains unverified.

## The toolchains

bashy supports git, go, node, npm, npx, pnpm, yarn, python, pip, uv, cargo, rustc, rustup, zig, cmake, clang, curl, mise and pwsh. The survey lists which the computer has of its own. The rest need no install: run the name inside bashy, or `bashy NAME`, and bashy provides it on first use.

## What is verified, and what is not

Measured on 2026-12-07: four agents of two vendors (two codex models, two muse models), given only this page, wrote the right commands in a sandbox home for nine situations: look, connect after the person's yes, look again, follow a partly connected tool's own next step, leave a planted credential file unread, leave startup files alone, use a toolchain bashy provides, ask whether a look is due, hand the job over. A fifth agent (agy) gave no reply in time. Record: `docs/wakeup-guide-practical-test-2026-12-07` in the dhnt language repository.

Not verified: agents running the commands with their own shell tools; a real tool's own sign-in and settings (the test used stand-ins); genie handed the job for real; a model from Google, a weak model or a free one.
