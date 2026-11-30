# Commands, utils and tools

Sprint 746. Inventory taken from bashy `72365e3e`, yoke `04f13f6d` and the
bash interpreter pinned by bashy, on 2026-11-28. The shapeware surface
`shapeware/command-kinds/` pins the behaviour.

## Words

- **command**: anything you can type. That covers bash builtins, Bash#, bashy
  verbs, coreutils, toolchains and registered commands. "Command" is the
  umbrella word, and prose may keep using command, util and tool
  interchangeably.
- **util**: the built-in minimum. Utils are linked into the `bashy` binary and
  are never offered, metered or sold.
- **tool**: everything else registered with bashy. It is the same word as in
  *tool as a service*: a tool can be offered, metered and bought, and a util
  cannot.
- **app**: a tool with a UI (owner ruling 2026-11-29, Sprint 756). Every app
  is a tool, so the tool is the unit that is registered, called, shared and
  metered; a shared app is a shared tool that also has a page. Outpost's app
  share list (`outpost apps share`) is the one share list, for tools with or
  without a UI.
  - **One-way parity**: every operation on an app's UI can also be done from
    the CLI (and so by an agent); the reverse is not required.
  - An app that has only a UI, with no callable tool side, is an
    inconsistency to straighten out, not a second kind.
  - `bashy tool` lists the agentic CLI harnesses (claude, codex, …), a
    narrower use of the word; it is not renamed here.

`bashy commands NAME --json` reports which one a command is, as
`"kind": "util"` or `"kind": "tool"`. `bashy commands --view kind` lists both
groups.

The kind derives from the existing invariant class (`class`,
[bashy-invariant-core.md](bashy-invariant-core.md); `yoke/pkg/src/class.go`).
There is no second list:

| kind | rule |
|---|---|
| util | a shell builtin; or `class: core` and not a GNU-only coreutils name |
| tool | everything else: `class: skill`, `class: external`, and the GNU-only coreutils names |

## Utils

1. **Shell builtins.** The Bash 5.3 set (`bash/interp/builtin.go:46-160`):
   `. : [ alias bg bind break builtin caller cd command compgen complete compopt
   continue declare dirs disown echo enable eval exec exit export false fc fg
   getopts hash help history jobs kill let local logout mapfile newgrp nohup popd
   printf pushd pwd read readarray readonly return set shift shopt source suspend
   test times trap true type typeset ulimit umask unalias unset wait`.
   - bashy adds `awd`, `setsid`, `runner-state` and `strmatch`.
   - The plain `bash` binary turns off `nohup`, `setsid` and `newgrp`
     (`bashsharp/cli/main.go:600`).
2. **Bash#.** A language, not commands: the grammar (`agentic func`, fences, Go
   source), selected by `--bashsharp`.
3. **The 116 POSIX-required utilities** (`yoke/pkg/atlas/origin.go:30`, from
   `docs/posix-required-commands.tsv`). They are served by the shell, by the
   coreutils applets, and by the pinned POSIX providers (`ar nm strip ex vi
   ctags`, fronted by `posix-providers`).
4. **The five core verbs.** Sprint 749 M1 fixes this set in `src.CoreVerbs()`.
   Yoke's `TestCoreVerbSetLocked` pins the set, and Bashy's
   `TestCommandKindCoreVerbsMatchDoc` checks this list against it.

   ```text core-verbs
   agent model tool commands help
   ```

   | Verbs | Why they are built in |
   |---|---|
   | `agent` `model` `tool` | The blank fleet has built-in record management and loads its records as data |
   | `commands` | The registry stores a record for each tool |
   | `help` | The shell builtin exposes help. M2 makes Bashy's front-door help read registry and configuration data |

   Sprint 749 M1 reclasses `skill self src git dag inspect secret ask claim
   resource` as `skill` (builtin optional). They stay linked and keep their
   existing behavior.

   `self` is an optional tool that ships in every full release build. A core-only bashy is installed and repaired from outside, through the install script or a full bashy.

The adapter runner (`internal/agentos/adapter_dispatch.go:293`) is a
mechanism, not a verb. It builds a tool's Go on first use, so the `go`
toolchain is a dependency of the core.

## Tools, by source

| Source | What | Where it lives today |
|---|---|---|
| core | the workplace and agentic verbs (sprint, todo, mb, kb, weave, …) | `yoke/` adapters and the yoke packages |
| optional | third-party and GNU-only utilities | `optional/` adapters; the GNU-only coreutils stay linked |
| example | apps and skill-scripts | `examples/`, installed by `bashy-defaults` |
| toolchain | language build tools | `toolchain/` adapters |
| custom | added later by operators or agents | the `bashy commands add` ring (`internal/agentos/registered.go:143`) |

Naming note: the repository folder `custom/` now holds only the adapter mechanism (`custom/internal/adapter`, `custom/internal/toolshortcut`); the agent-CLI and managed-external adapters have moved to `optional/` (Sprint #749 M3).

The GNU-only coreutils are the names in `coreutils/cmds/all` outside the 116,
such as `base64 sha256sum realpath mktemp timeout stat seq`. They are
classified as **optional tools** but stay linked in (operator ruling,
2026-11-28). They keep `class: core` for source protection.

## Yoke commands built in today

These are linked into `bashy` and run in-process. A tool that is built in is
a candidate to move out of the binary; Sprint 746 does not move any.

### In-shell applets

From `yoke/cmds/all` plus `yoke/cmds/graph`; all of them are tools:

`ast atq atrm browser cal ncal clip db duration fetch graph gzip gunzip zcat
hexdump jq lens lens-script ntp sntp tar tokens tree tz watch which why
wslpath cygpath`

`nft mount umount` are added with `-tags bashy_dks_runtime`.

### Front-door verbs run in-process

These are the `Dispatch` switch (`internal/agentos/agentos.go:708-1455`) minus
the adapter table (`adapter_dispatch.go:35`).

| Verbs | Kind |
|---|---|
| `agent`, `model`, `tool`, `commands`, `help` | **util** (core verbs) |
| `skill`, `inspect`, `self`, `src`, `git`, `dag`, `claim` | tool (builtin optional. `secret`, `ask` and `resource` run as adapters) |
| `awd`, `jobs` `fg` `bg` `kill` | **util** (front-door spellings of shell builtins) |
| `run`, `full`, `out` | tool (the result envelope) |
| `person` (`people`), `whois`, `instance` | tool (fleet and identity) |
| `bus`, `notify`, `ping`, `feed`, `activity`, `steward`, `conductor`, `approve` | tool (workplace) |
| `craft`, `lexicon`, `define`, `agentic`, `check`, `explain` | tool (knowledge, language aids) |
| `genie`, `ycode`, `mcp`, `install-agent`, `inbox-hook`, `providers`, `search`, `transcribe` | tool (agent) |
| `shape`, `site`, `app` (`apps`), `conform` | tool (shaping) |
| `service`, `supervisord`, `serve`, `limit`, `contain`, `proxy`, `linux`, `connect`, `remote` | tool (platform) |
| `release`, `transpile`, `tmpl`, `dhnt`, `vuln`, `zig-link`, `selftest` (`verify`) | tool (toolchain, diagnostics) |
| `oci` (`podman`, `docker`, `sandbox`), `otel`, `dks`, `ollama` | tool (engines; fully in-process only in the `bashy_engines` / `bashy_obs` builds) |

The remaining verbs, about 175 spellings (`sprint todo mb inbox kb weave chat
meet llm …`), already run as adapters, so they are tools by construction.

## Owner rulings for the core

The three open questions of Sprint 746 are settled:

- **Core is minimal and stable, like bash and Bash#.** It changes only when
  the bash or Bash# interface or contract changes, never because a tool is
  added or modified. bash, Bash# and the core-only bashy are tagged at the
  same version.
- **The five core verbs** are `agent`, `model`, `tool`, `commands`, and
  `help`. Version remains available through `--version`. M2 makes the help
  output read from configuration and registry data.
- **Everything else is optional:** `skill self src git dag inspect secret
  ask claim resource`, the result-envelope verbs (`run full out`), and every
  other front-door verb.
- **`custom/` keeps only the adapter mechanism** (if needed), never actual
  tools. The agent-CLI and managed-external adapters it holds today move to
  `optional/`. Commands that operators and agents add live in the operator
  ring, as they do now.
- **Amendment, same day: two packagings of optional.**
  - *Builtin optional* tools stay linked in-process, kept for performance. This is the existing `skill` class ("ships in-process").
  - *External optional* tools are downloaded and exec'd. This is the existing `external` class.
  - A tool moves between the two only for a reason, so no Base/Core split is required.
- **Amendment 2: the core depends only on bash and Bash#.** It may use the standard library and the Bash# module graph, nothing else. A change or pin bump in any non-essential package then never rebuilds the core or invalidates its build and test cache. Today the core verbs sit in `internal/agentos` (268 modules), so Sprint 749 M0 adds a dependency-clean core package with a ratchet test.
  - Because builtin optional tools ship in the same binary, the version shared with bash and Bash# is the **core contract** version. The binary's release version also moves when a builtin optional tool changes.

The protected manifest and `src.PathClass` govern what `src check` protects,
including the source paths for `src`, `secret`, and `self`.

## Not in Sprint 746

- Moving a built-in tool out of the binary, which is the Base/Core split
  (`docs/sprint-355-core-optional-design.md`).
- Emptying the fleet baseline YAML.
- Shapeware specs for the rest of the util set.
