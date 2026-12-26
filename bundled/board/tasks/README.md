# Tasks

The defaults installer registers the personal task board as a shaped app.
Open Tasks with `bashy app`. The board shows open tasks by status and reads
the same personal host list as `bashy todo --user`.

```sh
bashy tasks add "Book the room"
bashy tasks list
bashy tasks start ID
bashy tasks done ID
bashy shape wish tasks "Show blocked tasks first"
```

For a team, the owner installs an explicitly scoped board on the owner's
host with `bashy tasks --group GROUP install` and shares the
`tasks-GROUP` app with that group using
`bashy share add HOST/tasks-GROUP --circle CIRCLE --group GROUP`.
The team's CLI and Today summary both use `bashy todo --app tasks-GROUP`
on that host. Run `bashy shape wish tasks-GROUP "WISH"` to shape the team's
board. The board reads on request from the local todo store.
