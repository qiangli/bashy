# Bash# predefined decorators — the catalog

The decorators bashy supports for Bash# (`.bsh`, or `bashy` in agentic
mode). The list is deliberately the **minimum**: what `bashy dag` needs
(`require`, `ensure`, `guard`) plus what a script author reaches for
constantly (`effects`, `trace`, `timed`, `retry`, `timeout`, `memo`, `auth`,
`confirm`). Each is a thin
connection to a rod bashy already has — the atlas, the OTel spool,
`autoretry`, the context deadline, `bashy login` — never a policy of its
own. `bashy inspect decorators` prints this table from the registry; a test
pins the two to each other.

**Every one is redefinable.** A script function with the decorator's
signature and name shadows the native for that script:

```bash
func guard(c *Call) { c.Next() }   # this script's @guard does nothing
```

The one exception is policy: a decorator applied by an advice rule
(`BASHY_ADVICE`) always resolves to the native, so a script cannot switch off
what the operator imposed. See `dhnt/docs/bashpp-decorators-and-advice.md`.

## What the script reports at the end

A script file can print two lines on stderr. For example, a script with
`# Writes only: report.txt` and `@ensure(test -s report.txt)` can end with

```text
bashy: checks passed (test -s report.txt); no limit refused a step
bashy: the limit held: this run could write only report.txt
```

The first line reports `@require` and `@ensure` checks. A check skipped
because its command failed or never ran appears as `checks NOT made (test -s report.txt, line 2)`.
After a failed check the line omits passes. If there are no passes or
missed checks to report, bashy omits that line. The second line describes the
allowed writes, even when the script wrote nothing. A child that only
inherits the limit leaves that report to its parent. Neither line guarantees
exit status zero.

A refused step suppresses both lines. So do `-c`, standard input, a prompt
and `BASHY_RECEIPT=off`. The refusal itself still appears.

## A limit for the whole script

A script, Bash# or plain bash, can say in its opening comment what it writes,
and its reader can say so for it:

```bash
# Writes only: report.txt, out
```

```bash
bashy --writes-only nothing msg/report.sh
```

The names are plain files and folders relative to the folder the script starts
in; a folder covers what is in it; `nothing` covers no file. With both, both
hold. Only this line is a limit: `# Writes: ...`, with which many ordinary scripts
describe themselves, is a comment, and Bash# says so. A script read from a pipe has no opening comment that counts; the option
holds it too, but its lines are read only as they run. Then, under bashy:

- A script file is read as a whole before its first line runs. A syntax error (exit 2),
  or a write that plainly contradicts the claim (exit 126, naming file, line and
  path), stops it with nothing done. The scripts
  it names are read too, in the order in which they run and up to the first `cd`
  (or a loop or a call with one): after it the text does not tell which file a
  name means.
- While it runs, every file it opens for writing and every command that changes
  files is held to the claim, through links and `..`, in functions, traps and
  background jobs. Shell scripts it starts (`bash FILE`, `./FILE`, `sh -c`) run
  under the same claim.
- A command whose writes cannot be told from its arguments is refused: another
  program (`python`, `make`), `find -delete`, `awk` that prints to a file.
- A script that commits names `.git` too: `# Writes only: report.txt, .git`. Bashy's
  own git is then held to it: `add` and `commit` write `.git`; `restore`,
  `checkout -- FILE`, `rm`, `mv` and `worktree add` also what they name; `switch`,
  `merge`, `stash` and `reset --hard` may change any file, so they need a claim
  on the whole folder. Another git program is refused.
- A direct git call under `# Writes only:` refuses a repository hook because
  the hook's writes cannot be contained. A direct call under `@guard` also
  refuses a hook. `@effects` on a function declares its effects and does not
  by itself refuse repository hooks.
- The same line at the top of a saved skill's or a dag target's `bsh` body holds
  that body when it runs. Inside another limit such a body does not start.
- `bashy claim NAME -- COMMAND` holds the command to the claim of the script too.
- `mktemp` gives files in a folder of this run, which is removed at its end (not
  when a signal kills the shell: then the system clears it, as for any program).
- After a refused step the script goes on, as after any failed command, and ends
  with exit 126 and `NOT COMPLETE`, whatever its last command returned. A script that
  kept to its claim ends with a line that says so on the error output.

A script without the line, or run by another shell, is not limited. This keeps a
careless or mistaken script to its word; it is not a sandbox against a program
that changes links while the script runs.

## A turn for the whole script

A Bash# script that must not run beside another one of its kind says so in its
opening comment:

```bash
# Writes only: items, total.txt, .git
# One at a time: path:$PWD
```

The script then runs as a whole, from its first line to its last check, while it
holds the claim `path:$PWD`, the same one that `bashy claim path:$PWD -- COMMAND`
and `@claim` take. A folder and its contents overlap. Symlinks, trailing
slashes, `..` and case variants on a case-insensitive disk lead to the same
claim. Bashy resolves as much of a future path as already exists. Who comes later waits, 5 minutes or as the line says
(`, wait 10m`), and ends with exit 9 and nothing done if its turn does not come.
`$PWD` is the folder that the script starts in; nothing else in the name is
expanded. A script that cannot be read or contradicts its own limit is refused
before it waits. What the script starts may ask for the same claim and has it at
once. The claim ends with the script, however that ends; if something it started
still works under the same claim, it ends after that. In plain bash the line is a
comment, and so it is in a script read from a pipe or given with `-c`: only a script
file has an opening comment that counts. The turn is that of the script: work that
it leaves in the background has none (`wait` for it), and a script that is killed
holds no longer, though a program that it started may still run. A script that was
changed while it waited does not run (exit 9). Use `@claim` where only a part of a script needs the turn.

## Applying one

```bash
@auth(via: "bashy tessaro status")
@guard("net,write")
@timeout("30s")
@retry(n: 3, backoff: "1s")
@require(test -n "$1")
function deploy() { ... }
```

Outermost first: `auth` wraps `timeout` wraps `retry` wraps `require` wraps
the body. Arguments are the decorator's own, keyword (`n: 3`) or positional.

A stack may also stand above a command, and then holds for the whole line below it,
`&&` and `||` included:

```bash
@ensure(test -s report.txt)
sort orders.csv | uniq > new.txt && mv new.txt report.txt
echo done
```

The decorator stands on a line of its own or ends with `;`. The command runs
where it stands, as it would without it. Under `@require` or `@ensure` a command that fails, or
whose check fails, ends the script there with that status, unless the script
tests it (as the condition of an `if` or a loop). Checks that are the last lines of a file, or of a block,
a function, a branch or a loop, are made there. In a pipe a stack holds its own part. A bare `@name()`
above a compound command (`if`, `{`) is Bash's own form for a function `@name`.

The checks of `@require` and `@ensure` are code. Write one as you would write it on a
line of its own, `@ensure(test -s out && ! grep -q " kg$" out)`, or in quotes; several in
quotes, or several plain names, are separated by commas. They reach the decorator as
written, in double quotes as in single ones, and `$x` in them has its value at
the time of the check. (Before this, a check in double quotes was expanded
before the body ran.) An `@ensure` on a function that no line of the script
names is an error (exit 2) before anything runs, since its check would never be
made; one on a function that is named and then not reached shows in the closing
line. A script that ends while a background job still runs whose text shows a
check, itself or in a function that it calls, is NOT COMPLETE (exit 3): `wait`
for the job. A check in a loop or a function of such a job counts as outstanding
until the job ends. Of any other job that still runs the closing line only says
that it does.

## The supported set

| decorator | arguments | what it does | connects to | exit | advisable |
|---|---|---|---|---|---|
| `@require` | `'<check>', …` | precondition: every check (a shell command run in the call's frame) must exit 0, or the body does not run | dag `Require:` | 3 | no |
| `@ensure` | `'<check>', …` | postcondition: judged after the body with `$STATUS` and `$RESULT`; a failing check invalidates the result | dag `Ensure:` | 3 | no |
| `@guard` | `"read,net"` or `effects: "…"` | the effect cap for everything the call dispatches: a command whose atlas effects exceed it is denied before it runs (126 in a dag body, non-zero in the shell); nested guards only narrow; `write` includes `read` | atlas effect atoms; dag `Effects:` (advisory there) | 126 | yes |
| `@trace` | — | one OTel span `call <name>` around the call; argument count only, never values | `bashy otel` spool | — | yes |
| `@timed` | — | measures the call: one `@timed: <fn>: status=N duration=D` line on stderr; engine-supplied (`sh`), usable like any other | the `sh` engine | — | no |
| `@retry` | `n: 3, backoff: "1s"` | re-runs the chain until it succeeds or `n` attempts are spent (default schedule: autoretry's) | `pkg/autoretry` | the last attempt's | never |
| `@timeout` | `"10s"` or `d: "10s"` | cancels the chain at the deadline; under `@retry` each attempt re-arms | the context deadline | 124 | never |
| `@memo` | `["1h"]` or `ttl: "1h"` | the same name + arguments within one process returns the cached `Results` and `Status` without running the body; a non-zero status is not cached; `ttl` expires an entry. Memo caches what the call **returns** — printed output is not replayed, so use it on typed (value-returning) functions | a process-wide map | the cached | never |
| `@auth` | `via: "<cmd>"`, `as: "<principal>"` | runs `via` once per process (default `bashy tessaro status`, this host's pairing); exit 0 = authenticated and its first stdout line is the principal, exported to the body as `BASHY_PRINCIPAL`; `as:` names the principal required | `bashy login` / `bashy tessaro status` | 77 | yes |
| `@effects` | `"net,write"` or `effects: "…"` | the author's side of the guard coin: declares what the function does. A `@guard` that does not allow the declaration denies the call at the boundary (126) before the body runs; inside, the declaration is the function's own cap **and** the classification for commands the atlas does not know — so a tool bashy has never heard of runs on the author's word instead of failing as `unknown` | atlas vocabulary; `@guard`; dag `Effects:` | 126 | never |
| `@contain` | `net: "deny"` \| `net: "model"` [, `provider:`] or `image: "NAME@sha256:…"` [, `workdir:`, `out:`, `env:`, `ro:`, `provider:`] | The network form restricts external children. The image form runs the whole function in a pinned image. | `bashy contain --net deny\|model -- CMD` for the network form | 125 | never |
| `@limit` | `memory: "4Gi"`, `pids: 256`, `disk: "2Gi"` (at least one) | runs every EXTERNAL child the function starts under `bashy limit`, like a pod's `resources.limits`: the child's whole process tree is capped at `memory` (summed RSS) and `pids` (process count), and `disk` is the free space the working volume must keep while it runs; a breach kills the tree (TERM, then KILL ~2 s later) with one JSON record; nested scopes only tighten; composes with `@contain` (the limit watches the contained tree) | `bashy limit --memory Q --pids N --disk Q -- CMD` | 137 | never |
| `@confirm` | — | human-in-the-loop **allow** per operation — not a guard: the high-impact atoms (`destroy`, `cred`, `priv`, `spend`, unknown) take their answer from `--confirm=TOKEN:yes` / `--what-if`, or the call yields; `docs/effect-derived-confirmation.md` | atlas effects, `bashy ask` | 6 | no |

On trial, and not in the supported set: its form may still change.

| decorator | arguments | what it does | connects to | exit | advisable |
|---|---|---|---|---|---|
| `@claim` | `"path:$PWD"` [, `wait: "5m"`] | holds a claim while the call runs: of all agents of this host that claim the name, one at a time; waits its turn (five minutes if not said). Decorators below it, such as `@ensure`, are done before the claim is given back. A claim inside the same claim does not wait for itself | `bashy claim NAME --wait D -- CMD` (same ledger, queue and kernel lock) | 9 | no |

"Advisable" = an advice rule may apply it. `retry`, `memo`, `timeout` never:
a policy that re-executes, replaces or cuts short a body behind the author's
back is the obliviousness hazard the advice design refuses. `effects` never:
it is the author's declaration, and only the author can make it.

## The two sides of the coin

```bash
@effects("net,write")      # what deploy DOES — the callee's declaration
function deploy() { ... }

@guard("read")             # what may run under ci — the caller's cap
function ci() { deploy; }  # denied at the boundary: write is not in read
```

### Bounding code that cannot be proven: `@effects` + `@contain`

An interpreter runs code its caller cannot see, so no refiner can prove its
effects. The Bash# answer is a declared, enforced envelope:

```bash
@effects("read,write,exec")   # what the body does
@contain(net: "deny")         # and the kernel keeps its children off the network
function run_tests() { python -m pytest -q tests/; }
run_tests
```

At run time the declaration is the function's cap and `@contain` re-executes
each external child through `bashy contain --net deny --`, so a contained
`python` has no network whatever it tries. The harness preflight
(ycode `pkg/harnessrunner`) reads the same declaration: a call to `run_tests`
compiles to the declared envelope (scope `declared`); without `@contain` a
declaration that omits `net` keeps a possible `net` effect, because nothing
enforces it. `sandbox` names the podman engine — `contain` is the
containment word: network isolation was its first feature, not its last.

For `net: "deny"`, the default `builtin` provider uses native isolation
where available and otherwise runs children in bashy's offline image.
Set `provider: "native"` to require a Linux network namespace or macOS
Seatbelt, or `provider: "image"` to require bashy's image on any host.
`provider: "custom"` uses the operator's `BASHY_CONTAIN_CUSTOM` wrapper.
The network form leaves in-process tools alone and promises no filesystem
isolation. Only `"deny"` discharges the `net` effect.

`net: "model"` requires the native provider on macOS. It allows model calls
through a proxy with an allowlist. An unavailable provider or unsupported
combination fails with status 125.

### A third-party image as one contained call: `@contain(image: …)`

Running somebody else's image is a privileged operation — a supply-chain
download that executes — so it is a containment, not a convenience:

```bash
@contain(image: "docker.io/swebench/sweb.eval.x86_64.django_1776_django-11740@sha256:cd95…",
         workdir: "/testbed", out: "/srv/run/out")
function check() { python -m pytest -q tests/ > /out/result.txt; }
```

- **A decorator only — no command.** The container runs through bashy's
  existing `podman` verb in the call's own frame, so the function's
  redirections apply.
- **Pinned by digest only.** A tag is refused; resolve one with
  `bashy podman pull NAME:TAG` and
  `bashy podman image inspect --format '{{.Digest}}' NAME:TAG`.
- **bashy is the entrypoint.** A static linux bashy is mounted read-only at
  `/.bashy/bashy` (`BASHY_CONTAIN_BASHY`, e.g. the `build-bashy-scratch`
  artifact; a dynamically linked one is refused); the image's own entrypoint
  and shell are never trusted, and the image needs no bashy.
- **One container per call.** The whole function runs inside — its script
  functions travel as source, arguments as `"$@"`; the container is removed
  after the call, killed calls included.
- **Nothing crosses unless named, and no network.** No host mounts but `ro:`
  (read-only `HOST:CTR` pairs) and `out:` (at `/out`); no variables but
  `env:` names. An inner `@contain(net: "deny")` is still enforced inside.
- For a pinned image, `builtin` and `image` run the specified image.
  `native` cannot run images.
- **`provider: "custom"`** hands the prepared `podman run …` command line to
  the `BASHY_CONTAIN_CUSTOM` wrapper (its words, then the command line), for a
  setup this decorator does not provide — e.g. a benchmark's controlled path
  to a model. The wrapper is the operator's (a registered command), not bashy's.
- Every call is a line in `~/.bashy/contain/ledger.jsonl` and, with
  `BASHY_AUDIT` on, an audit-chain record. Anything that cannot be enforced
  fails closed (125).

### Resource limits and host floors: `@limit`, `bashy limit`

```bash
@limit(memory: "4Gi", pids: 256, disk: "2Gi")
function unit() { go test ./...; }          # each child tree is bounded

bashy limit --memory 4Gi --pids 256 -- go test ./...   # the same, for one command
```

`bashy limit` starts the command in its own process group (on a terminal it
stays in the caller's group and the guard signals the tree's pids one by one),
samples the tree about every 500 ms, and on a breach prints one
`bashy-limit-v1` JSON record (`kind: "limit_exceeded"`, the resource, the
observed value, the limit, the pid) and exits **137**; otherwise it exits with
the command's own status. Quantities are Kubernetes-style: `Ki/Mi/Gi/Ti`
binary, `K/M/G/T` decimal, and docker's lowercase `k/m/g/t` as binary. It is a
`-- CMD` wrapper, so it nests with `bashy contain`, `awd` and the rest; on
Windows the kill reaches the root and every tree pid it saw (no Job Object yet).

**Host floors.** Before it starts anything, `bashy limit` refuses — and in
agent mode (`BASHY_AGENTIC=1`) every external exec is refused — while the host
is already under water: available memory below `min(1Gi, 5% of RAM)` refuses
any new external command; free disk on the working volume below
`min(2Gi, 5% of the volume)` refuses a command whose atlas effects include
`write` or that nobody has classified. A refusal is exit **75** (EX_TEMPFAIL)
with one JSON record (`kind: "refused"`, the resource, the observed value, the
floor). Builtins, in-process tools and a recovery set (`rm`, `du`, `df`, `ls`,
`ps`, `kill`, `cat`, `git status`, `bashy resources`, …) are never refused, so
an agent can always dig the host out. CPU saturation is never a reason to
refuse. The host is sampled at most about once a second, so exec stays cheap.
`BASHY_MIN_FREE_MEMORY` / `BASHY_MIN_FREE_DISK` (quantities) set the floors;
`BASHY_LIMITS=off` disables them. This is a deliberate change of the older
rule that resource monitors are advisory and never refuse work: repeated host
OOMs (a test binary re-executing itself, ~500 MB a copy) made refusing new
work below a floor the cheaper failure.

### What a cap covers

A cap governs what the call does, whoever does it, the shell included:

| in a guarded call | judged as |
|---|---|
| a command, also inside `$(...)`, `<(...)`, a pipe, a task or a nested function | its atlas effects |
| `find`, `xargs`, `env`, `timeout`, `nice`, `sh -c`, `bash -c` | the commands this call starts, when its arguments show them; `find` without an action reads |
| `awk`, `sed`, `bc` by their bare names | what the program text does: `awk '{print $1}'` and `sed -n 1p` read, `print > FILE` writes, `system()` and pipes start a program. A program in a file (`-f`) is not read: `exec` or `write` as by name |
| `md5`, `shasum`, `column`, `rev` of the system | `read` |
| `> file`, `>> file`, `<> file`, `history -w` | `write`; `/dev/null` and the standard streams are free |
| `/dev/fd/N`, `/dev/stdin` opened for writing | `write`: it can open the file behind it anew; `>&N` opens nothing and is free |
| `/dev/tcp/...`, `/dev/udp/...` | `net` |
| a filter told to write its result to a file (`sort -o F`, `shuf -o F`, `uniq IN OUT`) | `write` as well |
| a member of an imported Go package | `pure` or `read` when bashy knows it, otherwise unknown; `@effects` on the function vouches for it |
| `nohup CMD`, `setsid CMD` | the effects of the file `CMD` starts; refused in a call under `@contain`, `@limit` or `@confirm`, which they would leave |
| `./ls`, a program given by a path outside the directories bashy looks in | unknown, whatever its name |
| a program that is started from such a directory because the script put it on `PATH` | unknown as well; a tool the shell serves itself is not affected |
| the system's own program (`/usr/bin/NAME`, or `NAME` started by `nohup`, `env`, `xargs`, `/bin/sh -c` ...) | read-only only for plain readers such as `cat`, `ls`, `grep` and `wc`; others can write or start programs through options and settings, so they are unknown. Use the bare name: bashy's own tool runs |
| a trap set in the call | the cap it was set under, also when it fires later |

A refusal happens before the file is opened or the call is made: nothing is
created or truncated, the status is 126, and the message names what is
missing. The rest of the script goes on, as after any failed command.

Code in a fence of another language, or imported from one, counts as unknown:
`@effects` on the function that calls it vouches for it. A cap set by a gateway
and one in the script both apply; neither widens the other. The gateway's cap
also holds in `bashy --posix`, which is what `sh` runs inside bashy.

The arguments can only show that a call fits the limit in the script. When they
do not, the command is judged by its name, for the most it can do. A gateway cap
does not use the readings of `awk`, `sed`, `bc`, plain `find` and the system
readers.

Under a gateway cap a launcher (`env`, `xargs`, `timeout`, `find -exec`) is
judged by the command it starts. The script of a system shell (`/bin/sh -c`)
is judged by its text, because nothing checks that shell while it runs: only
plain commands, pipes, loops, tests and redirections whose meaning is certain
are allowed, anything else is unknown. Use `bashy -c` instead: it is also
checked while it runs, so more of the language is allowed.

Not covered: `kill`, reading a file through `<`, and a function or alias that a
guarded call defines and something else calls later (the later call has its
own cap). A cap judges what bashy itself runs; for a program it starts, use
`@contain`.

## A script stopped by its limit does not succeed

A step refused by `@guard` or `@effects` leaves the rest of the script running,
as any failed command does. The refusal is not lost, whatever follows it (a
later command, a pipeline, a subshell, `|| true`, `exit 0`):

- the limited function returns 126 when its body would have returned 0; a
  failure of its own keeps its status. Under `@retry` that holds for a
  refusal in any attempt. A step refused in a `RETURN` trap comes too late for
  the function's status and shows in the script's;
- a saved skill fails (`bashy skill run` exits 1, "contract not satisfied"), and so
  does a `dag` task, whose body ends with 126;
- the script exits 126 and the last line on stderr is `bashy: NOT COMPLETE: a
  limit in this script refused N step(s); exit 126`. With a write limit it adds
  `. Report this; do not run the refused steps without the limit`. This replaces
  any other status, so 126 always means that the result is not complete.

After a refusal the script cannot replace itself by another program (`exec
PROGRAM`), because that program's status would replace the script's. An `exec`
in a subshell, a pipeline or a background job replaces only that part and runs.
Only refusals by `@guard` and `@effects` count, not those of `@limit`,
`@contain` or `@confirm`.

A script in which nothing was refused keeps its status. A shell at a prompt
keeps its own. A refusal by the gateway cap has its own report and is not
counted here.

## The effect vocabulary (`@guard`, `@effects`, dag `Effects:`, `@confirm`)

Eleven atoms, closed, defined in `yoke/pkg/atlas` — the grammar every cap is
written in. A cap is a set of them; a command is allowed when its atoms are a
subset of the cap. `pure` is never checked.

| atom | means | e.g. |
|---|---|---|
| `pure` | no governed side effect — always allowed | `echo`, `true`, `dirname` |
| `read` | reads files / host state / input | `cat`, `pwd`, `grep` |
| `write` | mutates files or host state | `mkdir`, `tar`, `sed` |
| `destroy` | can irreversibly lose data | `rm`, `dd` |
| `net` | opens a network connection | `curl`, `git`, `go` |
| `exec` | spawns a process bashy no longer governs | `go`, `awk`, `make` |
| `cred` | reads or writes credentials | `git`, `gh` |
| `priv` | changes privilege, ownership or a label | `chmod`, `sudo` |
| `remote` | runs on another host | `kubectl`, `dag` |
| `persist` | leaves something that outlives the session | `podman`, `self` |
| `spend` | incurs metered cost | paid inference |

### Which commands have predefined effects

**Every command bashy ships carries predefined effects** — the certified
coreutils userland, yoke's agentic tools, bashy's own verbs (`go`, `git`,
`dag`, `podman`, `kubectl`, …) and the declarative-registry CLIs. That is a
guarantee, not an intention: yoke's `atlas_coverage_test` fails by name when a
tool enters the live registry without an atlas entry or an entry goes stale.
`bashy commands --view effects` prints the table.

Everything else is `unknown`, which no cap contains: a stranger on `PATH`
(`cc`, `ssh`, a vendor CLI), a script run by path, a function nobody
described. Two ways to describe it — both the author's word, never bashy's
guess:

- **your own function** → `@effects("exec,write")` on it: the declaration is
  checked at the call boundary, is the function's cap inside, and classifies
  the unknown commands it runs;
- **a tool you install** → `bashy commands add … --effects exec,write`: a
  registered command sits in the atlas beside the shipped ones.

`bashy inspect decorators` and this page are pinned to each other by test.

### Text fences declare the effects of their verbs

A Bash# text fence (`~~~tf as iac`, `~~~dockerfile as img`; B30,
`bashsharp/docs/fenced-text-blocks-plan.md`) is the third way: the fence's
**row** declares what each verb does, and a `!runner` override declares it in
its `methods` answer (`{"name":"apply","effects":["net","write","spend"]}`).
A declared verb is checked at the call boundary exactly as `@effects` is —
under a `@guard` the atoms exceed, the call is denied with 126 before the
processor runs, and a `:=` site binds zero values and reads the status. A
verb that declares nothing (`validate`) never asks.

| row | verb | atoms |
|---|---|---|
| `dockerfile` | `build` | `net`, `write` |
| `dockerfile` | `run` | `exec` |
| `tf` | `validate` | — |
| `tf` | `init` | `net`, `write` |
| `tf` | `plan`, `output` | `net`, `read` / `read` |
| `tf` | `apply` | `net`, `write`, `spend` |
| `tf` | `destroy` | `net`, `destroy`, `spend` |
| `cargo`, `gomod` | `build`, `check`/`vet`, `tidy` | `net`, `write` |
| `cargo`, `gomod`, `pyproject` | `test`, `run` | `net`, `write`, `exec` |
| `pyproject` | `sync`, `build` | `net`, `write` |
| `cmake`, `makefile` | `configure`/`build`/`clean`/`target` | `write`, `exec` |
| `package` | `install` | `net`, `write` |
| `package` | `run`, `test` | `exec` |

So `@guard("read,net,write")` lets `iac.plan()` through and denies
`iac.apply()` (`spend not allowed by net,read,write`). The processors are
bashy's own verbs re-entered (`bashy podman`, `bashy tofu`), never PATH.

## Internal

`attest` is registered too — the rung policy advice attaches to an `agentic{}`
function so its completion is attested (`docs/function-attestation.md`). It is
the mechanism's, not an author's: not in this list, not in `inspect`.

## Writing your own

A decorator is a function whose first parameter is `*Call`:

```bash
func tag(c *Call) {
    echo "in $c.Name"
    c.Next()                 # the rest of the chain; skip it to deny
    echo "out status=$c.Status"
}
@tag()
function f() { echo body; }
```

`Call` carries `Name`, `Site`, `Caller`, `Args`, `Results`, `Status`,
`Agentic`, `Advised`; `Next()` may be called more than once (retry does).
