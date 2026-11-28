# Command kinds Contract (`CONTRACT.md`)

Behavioural specification for the `command-kinds` surface: how `bashy commands` classifies one command, and which commands are built in. The pinned bashy reference is the commit in [SKILL.md](SKILL.md). C-01 to C-10 lift the classification that existed before this surface (the invariant `class`, `dispatch_class` and `origin` of `bashy commands NAME --json`). The vocabulary is in the implementation's `docs/commands-utils-tools.md`.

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

## Service rules

- **One report per name.** `bashy commands NAME --json` reports what NAME is without running it.
- **Class is derived, never listed twice.** A name's class follows from the rules in "Definitions"; no assertion depends on package layout.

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
