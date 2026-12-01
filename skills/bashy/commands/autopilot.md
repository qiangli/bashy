# Autopilot level

`bashy autopilot level` prints the inherited level, or `unset`.

Start a command and its Bashy children inside an envelope:

```sh
bashy autopilot level observe read,write -- bashy -c 'cat input; touch output'
bashy autopilot level approve read,write -- bashy script.sh
bashy autopilot level auto read,write,exec -- COMMAND
```

The envelope is the existing comma-separated `@guard` effect cap. If omitted,
it includes the atlas effects except the high-impact atoms. The working tree
is the starting directory. Nested levels and caps may only narrow.

Observe describes dispatched operations and runs reads and pure operations.
Approve and auto run operations inside the cap. At every level, high-impact,
unknown, and out-of-cap operations yield to the existing approval queue with
exit 6 and a resume form. Auto refuses an envelope naming `destroy`, `spend`,
`cred`, or `priv`. Agent ACP permissions are `ask` at approve and `auto` at auto.

A person's queued allow is redeemed once with the printed `--confirm=TOKEN:yes`
argument before `-- COMMAND`. It is logged as an explicit guard override.
A child cannot raise its level or expand its cap; an owner starts a new session
from outside that parent to choose a wider envelope. The verb never changes
the shell that called it. No bare session builtin is installed.

Write redirections are discarded at observe and gated outside the working
tree, including paths through symlinks. `--posix` is refused under a level.
Only the atlas and operator-registered commands establish known effects;
a script's own `@effects` declaration does not classify an unknown command.

This is the same boundary as `@guard`, not a sandbox. External programs' own
children, their file writes, and children launched with the level stripped
from their environment require `@contain` or the sandbox tier for a hard
boundary. With no level set, the existing execution path is unchanged.

## Run and stop

```sh
bashy autopilot run --level auto --cap read,write --tree ./work \
  --until 'test -s result' --max-steps 10 --time 2m -- bashy step.sh
bashy autopilot stop RUN
```

`run` prints its run ID before starting. Use an isolated branch or workspace as
its working tree. The runner neither creates nor merges a branch, and never
pushes or deploys work. The worker command and the separately invoked check
both run under the D6 envelope, with one stable session ID. A passing command
check ends the run. A worker's claim of completion has no effect.

The defaults are 100 steps and 30 minutes. Both limits must be positive.
Wall time exhaustion records `budget`; reaching the maximum steps with a
failing check records `done-check`. A yield (exit 6) from either phase records
`envelope`. `stop RUN` requests cancellation, and no subsequent phase starts.
External processes receive a graceful cancellation signal before the existing
two-second process-group escalation; exhausting that grace records `forced`.
A stop request otherwise records `requested`. Nested runs are refused and
logged; put the small steps in one bounded run.

A safe stop is a successful command outcome, with its cause in a D2 `stop`
record. It writes `autopilot/RUN/brief.md` under the Bashy home, including the
last step, pending approval, working tree and a command for starting again.
It releases only its own attached working-tree claim and raises one item with
approval source `autopilot`. For an envelope yield, this item names the pending
operation and links it by ID; the original D6 operation approval remains in the
same queue. A successful run records `done`, releases its claim, and does not
raise a safe-stop item.

The brief is a manual handoff, not automatic resumption. Status, agent judging,
resume execution, token/dollar accounting, and weave queue handoff are outside
this MVP. `llmbudget` measures only configured worker/provider reports; it does
not infer token usage from an arbitrary command.
