# Command kinds Contract (`CONTRACT.md`)

Behavioural specification for the `command-kinds` surface: how `bashy commands` classifies one command, and which commands are built in. The pinned bashy reference is the commit in [SKILL.md](SKILL.md). C-01 to C-10 lift the classification that existed before this surface (the invariant `class`, `dispatch_class` and `origin` of `bashy commands NAME --json`). K-01 to K-12 cover the util/tool kind added in Sprint 746. B-01 covers the core module boundary added in Sprint 749: the core's definitions (the core verbs and the shell builtin table) moved unchanged into the nested module `github.com/qiangli/yoke/pkg/core`, so C-01 to K-12 keep their output. The vocabulary is in the implementation's `docs/commands-utils-tools.md`.

## How assertions are judged

- Run the assertions in order, in one disposable work directory outside any repository, with one fresh HOME and TMPDIR per run. No assertion reads what another wrote.
- Every command is `session VERB ARGS`. `session` runs the built `bashy VERB ARGS` with bashy's hints off and no agent marker.
- `session gotest PKG NAME` runs one pinned go test of the implementation and prints exactly `PASS NAME` or `FAIL NAME`.
- Output is compared as plain text, standard output then standard error, except for `--json`. JSON output is compared structurally. An object holding `"...": "..."` is open, so other keys may be present; any other object is closed and must have exactly the keys shown. `...` in text matches any text.

## Output rules

- **Envelope.** `bashy commands NAME --json` prints one JSON object carrying `"schema_version": "bashy-commands-v2"` and the `name` it was asked about. The object is open: this contract judges only the keys an assertion names, except for a name bashy does not know (C-10), whose object is closed.
- **Exit.** `bashy commands NAME --json` exits 0 for a known name and 1 for an unknown one, and prints the report in both cases (C-10).

## Definitions (input)

- A **name** is one command word, given as the operand of `bashy commands NAME --json`. The names used here are one per kind of command bashy has:
  - `cd` and `shopt`: shell builtins, POSIX-required and not.
  - `awd`: a shell builtin that bashy adds, which is also a front-door verb.
  - `cat`: a POSIX-required coreutils applet.
  - `base64`: a GNU coreutils applet that POSIX does not require.
  - `jq`: an in-process applet bashy adds.
  - `posix-providers`: the front of the pinned POSIX provider externals.
  - `commands`: a core verb.
  - `sprint`: a front-door verb that is not core.
  - `nope-xyz`: a name bashy does not know.
- The **class** is the invariant class: exactly one of `core`, `skill`, `external`, or `not-found` for an unknown name.
  - `core` is the shell builtins bash 5.3 defines, the POSIX-required and GNU coreutils names, the POSIX provider front, and the 14 core verbs {`agent`, `model`, `tool`, `skill`, `self`, `src`, `git`, `dag`, `commands`, `inspect`, `secret`, `ask`, `claim`, `resource`}.
  - `external` is a downloaded, exec'd program; anything else is `skill`.
  - Boundary pair: `commands` is a core verb and `core` (C-08), while `sprint` is not and is `skill` (C-09).
- The **dispatch class** says how a name resolves: `builtin`, `coreutils` (in-process applet) or `verb` (front door).
- The **kind** is exactly one of `util` or `tool`. A name is a `util` when it is a shell builtin (bashy's own, such as `awd`, included), or when its class is `core` and it is not a GNU coreutils name that POSIX does not require. Every other known name is a `tool`. An unknown name has no kind. Boundary pairs: `cat` (POSIX-required, core) is a util (K-04) while `base64` (core, GNU, not POSIX-required) is a tool (K-05); `awd` (class `skill`, a shell builtin) is a util (K-03) while `jq` (class `skill`, an applet) is a tool (K-06).
- A **view** is `bashy commands --view VIEW`. The `kind` view lists the util commands, then the tool commands.

## Service rules

- **One report per name.** `bashy commands NAME --json` reports what NAME is without running it.
- **Class is derived, never listed twice.** A name's class follows from the rules in "Definitions"; no assertion depends on package layout.
- **Kind is derived from class.** There is no second list of utils. The core verbs listed in the implementation's `docs/commands-utils-tools.md` equal the locked core verb set, and a cited go test pins that (K-12).

### C-01
A POSIX-required shell builtin is core and resolves as a builtin.
```console
$ session commands cd --json
{"name": "cd", "class": "core", "dispatch_class": "builtin", "origin": "bash", "posix": true, "schema_version": "bashy-commands-v2", "...": "..."}
```
exit: 0

### C-02
A shell builtin POSIX does not require is core too.
```console
$ session commands shopt --json
{"name": "shopt", "class": "core", "dispatch_class": "builtin", "origin": "bash", "...": "..."}
```
exit: 0

### C-03
A shell builtin bashy adds is reported as its front-door verb, outside the core class.
```console
$ session commands awd --json
{"name": "awd", "class": "skill", "dispatch_class": "verb", "origin": "bashy", "...": "..."}
```
exit: 0

### C-04
A POSIX-required coreutils applet is core and runs in-process.
```console
$ session commands cat --json
{"name": "cat", "class": "core", "dispatch_class": "coreutils", "origin": "gnu", "posix": true, "resolver": "bashy-in-process", "...": "..."}
```
exit: 0

### C-05
A GNU coreutils applet POSIX does not require is core for source protection.
```console
$ session commands base64 --json
{"name": "base64", "class": "core", "dispatch_class": "coreutils", "origin": "gnu", "...": "..."}
```
exit: 0

### C-06
An in-process applet bashy adds is skill.
```console
$ session commands jq --json
{"name": "jq", "class": "skill", "dispatch_class": "coreutils", "origin": "unix", "...": "..."}
```
exit: 0

### C-07
The POSIX provider front is core and fronts external programs.
```console
$ session commands posix-providers --json
{"name": "posix-providers", "class": "core", "origin": "external", "...": "..."}
```
exit: 0

### C-08
A core verb is core and resolves at the front door.
```console
$ session commands commands --json
{"name": "commands", "class": "core", "dispatch_class": "verb", "origin": "bashy", "resolver": "bashy-front-door", "...": "..."}
```
exit: 0

### C-09
A front-door verb outside the core set is skill.
```console
$ session commands sprint --json
{"name": "sprint", "class": "skill", "dispatch_class": "verb", "origin": "bashy", "...": "..."}
```
exit: 0

### C-10
An unknown name is reported as not found, with no other fields, and exits 1.
```console
$ session commands nope-xyz --json
{"available": false, "class": "not-found", "dispatch_class": "not-found", "name": "nope-xyz", "resolver": "not-found", "schema_version": "bashy-commands-v2"}
```
exit: 1

### K-01
A POSIX-required shell builtin is a util.
```console
$ session commands cd --json
{"name": "cd", "kind": "util", "...": "..."}
```
exit: 0

### K-02
A shell builtin POSIX does not require is a util.
```console
$ session commands shopt --json
{"name": "shopt", "kind": "util", "...": "..."}
```
exit: 0

### K-03
bashy's own shell builtin is a util, though its class is skill.
```console
$ session commands awd --json
{"name": "awd", "class": "skill", "kind": "util", "...": "..."}
```
exit: 0

### K-04
A POSIX-required coreutils applet is a util.
```console
$ session commands cat --json
{"name": "cat", "class": "core", "kind": "util", "...": "..."}
```
exit: 0

### K-05
A GNU coreutils applet POSIX does not require is a tool, though its class is core.
```console
$ session commands base64 --json
{"name": "base64", "class": "core", "kind": "tool", "...": "..."}
```
exit: 0

### K-06
An in-process applet bashy adds is a tool.
```console
$ session commands jq --json
{"name": "jq", "class": "skill", "kind": "tool", "...": "..."}
```
exit: 0

### K-07
The POSIX provider front is a util.
```console
$ session commands posix-providers --json
{"name": "posix-providers", "kind": "util", "...": "..."}
```
exit: 0

### K-08
A core verb is a util.
```console
$ session commands commands --json
{"name": "commands", "kind": "util", "...": "..."}
```
exit: 0

### K-09
A front-door verb outside the core set is a tool.
```console
$ session commands sprint --json
{"name": "sprint", "kind": "tool", "...": "..."}
```
exit: 0

### K-10
The kind view lists the utils, then the tools.
```console
$ session commands --view kind
kind util (...):
...
kind tool (...):
...
```
exit: 0

### K-11
The kind view's JSON form names the view.
```console
$ session commands --view kind --json
{"view": "kind", "schema_version": "bashy-atlas-v2", "...": "..."}
```
exit: 0

### K-12
The doc's core verbs equal the locked core verb set, and every core verb is a util.
```console
$ session gotest ./internal/agentos TestCommandKindCoreVerbsMatchDoc
PASS TestCommandKindCoreVerbsMatchDoc
```
exit: 0

### B-01
The core's definitions live in one module that depends only on the standard library, the modules the Bash# binary (`bashsharp` `cmd/bsh`) links, and `gopkg.in/yaml.v3`. The cited test derives the allowed set from `cmd/bsh` at run time and names any other import.
```console
$ session gotest ./internal/agentos TestCoreModuleWithinBashSharpGraph
PASS TestCoreModuleWithinBashSharpGraph
```
exit: 0
