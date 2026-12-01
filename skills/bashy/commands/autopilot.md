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
