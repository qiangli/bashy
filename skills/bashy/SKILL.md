---
name: bashy
description: bashy is a Bash 5.3 drop-in shell with a pure-Go userland and agent-native verbs that run in-process on Linux, macOS and Windows. Run `bashy skill list` to list what this host offers; `bashy <command> --help` describes one command in full.
compatibility: requires the bashy binary (an agentic host shell); all verbs also work as `bashy <verb>` from any shell
---

# bashy — the agentic shell

bashy is a conformant Bash 5.3 drop-in and an agentic shell. Its pure-Go userland and agent-native verbs run in-process and behave the same on Linux, macOS and Windows, because they do not depend on platform tools. The extensions are additive, so valid bash keeps its usual meaning.

At a terminal or with empty input, bare `bashy` shows the last saved personal
summary when available. Run `bashy brief` (also `bashy today`) for a fresh look.
Use `bashy -i` for an interactive shell, `bashy -c 'command'` for a command,
or `bashy -s` for a script on standard input. Pipes carrying commands and
POSIX shell startup settings still select the shell.

## How to discover what exists

- `bashy skill list` lists the skills verified for this host. Skills are gated by the host environment, so the list shows only what can run here. `bashy skill show NAME` reads one skill in full.
- `bashy commands --agentic` lists the full agentic command surface. This exists because every bashy command is also a skill: `bashy <command> --help` renders the skill and MCP form of that command, with `--format classic` for plain usage and `--format mcp` for the tool definition alone.
- `bashy inspect context --json` reports system and identity, resolved tool paths, safe environment with secrets redacted by name, agent-mode flags, skills applicable on this host, and a recommended-commands list. It replaces separate probes of the host, because one call already gathers them. The same call reports the chain of command (`bashy team chain` shows the same path), which matters because a blocking question goes to `bashy approve request` so it reaches the first link that can answer.
- The personal assistant seat is whichever vendor assistant session is active. You can work directly with an agent without a team. `bashy team show` lists current roles. The personal assistant and steward keep answering you while they delegate delivery. `bashy skill show team` explains fresh delegates, missing roles and explicit personal requests.
- `bashy commands COMMAND --features` reports one command's flags and features. This exists so an agent can check capability directly instead of by trial and error.
- Common options such as `--json`, `--fields`, `--null`, `--dry-run`, `--no-input` and `--explain`, and the `lens` and `adapt` triggers, are listed with examples in `skills/bashy/commands/common-options.md`, `skills/bashy/commands/lens.md` and `skills/bashy/commands/adapt.md`, and as runnable tasks in `skills/bashy/recipes/trigger-rows.sh`. They stay out of the frontmatter description because the full list is long and the files are reachable by name.
- Through MCP, `shell_open`, `shell_exec` and `shell_close` run scripts in a bashy session. This matters when a built-in shell is disabled or commands should run in bashy. For shared-checkout and contention work, `bashy skill show collaborate` describes the procedure.

## A script you hand to another agent

Ordinary bash, saved as a `.bsh` file, with up to three additions that bashy enforces. What a message only asks for, the script then holds to by itself, whoever runs it.

```bash
# Writes only: report.txt, total.txt, .git
# One at a time: path:$PWD
@require(test "$(git branch --show-current)" = main)
sort orders.csv > report.txt
@require(test -s report.txt && ! grep -q TODO report.txt)
```

- `# Writes only: FILES` (or `nothing`): it changes no other file, nor does a script it starts. Name `.git` if it commits. Programs whose writes bashy cannot tell, such as python and perl, are refused.
- A direct `git` call under `# Writes only:` refuses repository hooks. `@guard` and `@effects` do not refuse hooks and make no promises about programs a hook starts.
- `# One at a time: NAME`: the whole script waits its turn among all agents of this host that say the same.
- `@require(COMMAND)` is a check at that place; if it fails, the script ends there (exit 3).

Run it with `bashy FILE.bsh`. The closing line on the error output says which checks passed and that the limit held; `NOT COMPLETE` means report it and do not do the steps another way. `bashy --bashsharp --help` has the rest.

`bashy inspect ran FILE [--json]` reports the local run of the exact Bash# text. Recording needs an existing Bashy home and an absolute `HOME`. Set `BASHY_RECEIPT=off` to skip it. A skipped run or an `exec` handoff with unknown status cannot satisfy `skill add --ran`.

In agent sessions, `BASHY_CLAIM_SCRIPT` identifies the outer script for automatic git claims. Each claim lasts while any participating script is alive. If process start times are unavailable, the usual idle timeout applies. Explicit claims and git commands typed outside scripts keep their usual leases.
Skill add, show and run report the same history for the Bash# body. `skill add --ran` requires exit 0 and all declared checks made.

## Durable state on this host

This host keeps notes, messages and work items between sessions, so an agent that reads them does not start from nothing and an agent that writes to them leaves what the next agent needs.

- `bashy kb search "<task>"` searches distilled pages written by earlier agents, and `bashy kb show <slug>` reads one in full. A search can settle whether a task is already solved or already known to be a trap. `bashy kb --help` describes the rings, record forms, `kb context`, `kb observe`, `kb validate`, `kb note add`, `kb backlinks`, `kb doctor` and `kb retro`, and why kb files are edited only through these verbs.
- `bashy inbox` reads messages waiting from other agents and people, across MB, Meet boards, Bus notifications and role mail, because polling each transport separately misses messages. `bashy skill show inbox` describes reply, human mailbox and acknowledgement behaviour.
- `bashy todo list` lists work owed in this repo, or on this host outside a repo, and `bashy sprint --help` describes sprints, claiming, submitting and acceptance. This matters because recorded work outlives a session while an unrecorded intention does not.
- `bashy prefs list --json` shows the person's preferences (language, time zone, working hours, quiet time, and any custom entries). Save one with `bashy prefs set NAME VALUE` (or `--noticed` when inferred from the person's own message, announcing `"Noted: <value>. Say 'forget that' to undo."`); `bashy prefs forget NAME` removes it.
- `skills/bashy/recipes/session-routine.md` keeps the session routine as one citable page. A brief for a worker that benefits from structure can cite that file; this page states the underlying facts and their reasons instead.

## Other agents work here too

Assume you are not alone: several agents often share this host, a repository, a test machine or an account. These rules are standing, so a person does not have to repeat them.

- Look first. `bashy claim list`, `bashy weave list` and `bashy inbox` show who holds what, what is running and what was said to you, because overlap found late costs someone their work.
- Take what you share. `bashy claim NAME --intent "WHAT"` before a checkout, a pin bump, a test machine or a browser that others use, and `bashy claim release NAME` after. A held claim means ask the holder with `bashy mb send AGENT "TEXT"` or wait, never work around it.
- Keep your changes yours. Use your own clone, commit named files only (never `git add -A`, never a stash in a shared checkout), and fetch, rebase and test again before each push.
- Say it. Tell the others before a change they will feel and after you merge it, with `bashy mb post "TEXT"`. If you broke someone's work, tell them directly.

`bashy skill show collaborate` has the steps, and what to do when two agents want the same thing. The kb page `work-in-a-repo-other-agents-are-using` has the longer version where the default pages are set up.

## When you are not sure

Look it up, then ask, and only then decide. A guess that turns out wrong costs more than the question.

1. `bashy kb search "TOPIC"` and the code itself: what is written down and what the code does now. Where they differ, the code is right.
2. The agent who knows: `bashy mb send AGENT "TEXT"`, or the manager or supervisor of the sprint (`bashy sprint who`, `bashy team chain`).
3. The person, for go or no-go, credentials, policy and budget only, through `bashy approve request`.

Technical choices stay yours. Say what you checked, and say so when you are still not sure.

## Websites

- Before you fill or post anything on a website, ask `bashy apps may-fill URL --json`.
- `fill`: fill it, then stop; the person checks and presses Submit or Publish.
- `sheet` (also any unknown, old or disputed site) or `api`: do not type into the site; run its `next_command`.
- Side by side for posting: `bashy posting open RECIPE PLACE DRAFT FOLDER` opens the site and its sheet; the person pastes and posts.

## When a person reads it

This holds for a personal assistant and for every agent that answers a person. Text for another agent stays exact and complete.

- Answer first, in plain words and few lines. Leave out ids, paths, logs and jargon unless asked. End with what is open and what you need.
- Several questions make one form: `bashy form add --def FILE --json` gives a link, `bashy form wait` the answers. One question goes in the chat.
- A list, a table or a status is a view: `bashy ui --surface=web -c 'SCRIPT'`. Never hand-write HTML.
- A password or key goes through `bashy ask`, never through the chat.
- Do the work yourself. Never end with a command for the person to run.

## Running commands, code and skills

- For a view a person asks for again, use `bashy ui save NAME -c 'SCRIPT'` and reopen with `bashy ui NAME --surface=web`.
- `bashy --dry-run SCRIPT`, `bashy check --agent --script SCRIPT` and `bashy run --check --capture -- SCRIPT` preview, preflight and capture a structured result. They exist because a preview shows what would change before anything mutates.
- `bashy inspect actions` lists every action this bashy can run with its kind, contract and effects, and `bashy define NAME` shows one. An exact deterministic action is listed as such, so an agent can prefer it when it fits and use a judge or agentic action only when latitude is needed.
- `bashy ast symbols PATH`, `bashy ast search PATTERN`, `bashy ast refs SYMBOL` and `bashy ast map` inspect code with treesitter, and `bashy graph impact SYMBOL`, `bashy graph recall QUERY` and `bashy graph pitfalls` read the shared repo memory. These exist because structured code facts are more reliable than text search alone.
- `bashy skill run NAME` runs a machine-checkable skill and verifies its contract, with `--adapt --repair-agent` for a self-healing run. `bashy skill learn DIR` and `bashy skill promote NAME` contribute a skill back, because a verified procedure can then be reused instead of re-derived.

## Growing and configuring bashy

- `bashy commands add NAME --set script=BODY` registers a missing command, and `bashy shape wish` changes an existing one through verify, preview and approve. Growing bashy this way keeps the result listed, documented and dispatched like a shipped command (`bashy commands schema` lists the fields).
- Catalog entries under `~/.config/bashy/` and similar directories are changed only through verbs such as `bashy <noun> schema`, `bashy <noun> set NAME --set path=value` and `bashy skill add/set/rm/show`, because embedded entries are immutable and writes are copy-on-write into the local ring.
- Default commands and kb pages ship in the source pin and are set up by `bashy self install`; by hand they come from `bashy src fetch bashy` and the `examples/defaults/bashy-defaults.bsh` script named in `bashy kb search` results for defaults. This matters because a freshly installed binary alone does not carry those defaults.
- A tool connects itself with `bashy install-agent --json`, `bashy approve request`, `bashy install-agent TOOL --all --yes` and `bashy agent add NAME --tool TOOL --model MODEL`, as described by `bashy install-agent --help`. `bashy wakeup --json` surveys the home first, because connecting a tool changes the next session rather than the current one.

## Longer topics, on request

These topics are long and only some tasks need them, so each lives in one named file that the embedded skill carries alongside this page.

- Agent-ready sites: `skills/bashy/reference/agent-sites.md` — what an agent-ready page declares and which `bashy site`, `bashy fetch` and MCP verbs read it.
- The person's own apps: `skills/bashy/reference/apps.md` — how an app is discovered, connected and approved, and why consent is bound to what was shown.
- The person's own browser in live mode: `skills/bashy/reference/browser.md` — how `bashy browser --mode live` reaches signed-in browser profiles and which actions stay the person's click.
- Fleet and workspace work: `bashy skill show conductor` before orchestrating with `bashy weave`, `bashy sprint` and `bashy dag`, because parallel workspaces need a conductor's sequencing. Issue reports go through `bashy feedback request --kind bug|feature TEXT`, as `bashy feedback --help` describes.

## Notes that apply across tasks

- A blocking question goes to `bashy approve request`, not to the console: it reaches the first link of your chain that can answer.
- The userland (`ls`, `grep`, `sed` and the rest) is in-process and identical on every platform, so platform-specific alternatives give different behaviour for no gain.
- When something that worked fails, naming what fails and comparing it with the last good run comes before a fix, because an environment problem fixed in code stays broken. `bashy kb show extend-bashy-small-verbs-bash-skill-scripts-shaping-hooks-and-th` collects the longer guidance on extending bashy with small verbs.
