# Household starter

A starter for the people who share a home: a shopping list, chores that
rotate, a family calendar and notes. It is the group version of `today`,
and the first app a family shapes together. Unlike the other starters it
has no visitors: every page and API is private to the household, and each
change records which member made it. Members and their agents use it the
same way, so "add oat milk" said to any assistant lands on the same list.

With bashy installed, run `bashy household install` to register the starter
as a shaped app, then open it with `bashy app` and shape it with
`bashy shape wish household "WISH"`. To build and run it yourself, run
`bashy household source DIR`, then `bashy dag -f spec/dag.md build` in DIR,
set `HOUSEHOLD_PASSCODE`, start `./bin/household` and open
<http://127.0.0.1:8093> (user `home`).

The home itself is data in `cmd/server/household.json`: its `name`, the
`members` who live there, and `starter_chores` written the first time the
server opens (title, whose turn, `every` once, daily or weekly, and
`due_in_days`). Everything else is kept in `.household/home.json`; use
`-data` to choose a different data directory.

- **Shopping:** add items with an optional quantity, mark them bought, clear
  the bought ones.
- **Chores:** each has whose turn it is, how often and when it is due. Done
  moves a daily or weekly chore to its next due day and hands it to the
  next member; a one-off chore is marked done. Overdue chores show in red.
- **Calendar:** events with a date, optional time, who (a member or
  everyone) and a note. The page and `show` list the upcoming ones.
- **Notes:** short notes for everyone, such as where the spare key is.

Run `GOWORK=off go test ./...` to check the starter. `cmd/server/cli_test.go`
drives `bashy household` through every verb when `bashy` is on PATH.

## Facets: one household, a view for each caller

Each caller is one facet of the household, and every record kind (shop,
chores, events, notes) can be created, read, updated and deleted by the
facets `cmd/server/facets.json` allows. The household is private: a visitor
may do nothing.

| Facet | Who | Starts | Can |
|---|---|---|---|
| `owner` | the household's owner | active | everything |
| `sitter` | a member in the owner's `sitter` group | **dormant** (acts as `visitor`: nothing) | read events and notes, read chores and mark them done |
| `member` | any member of the owner's circle | active | everything |
| `visitor` | anyone else | active | nothing |

In the bashy console the app learns who calls from the console itself
(`shaped.json` asks for one app-wide data directory, `"data": "app"`), and a
change is recorded as made by the caller unless `by` names a member. Run
standalone, `HOUSEHOLD_PASSCODE` (user `home`) makes the caller the owner and
everyone else is refused. A dormant facet answers as its fallback and names
the wish that activates it, `bashy shape wish household "Activate the
household's sitter facet: set its status to active in
cmd/server/facets.json"`; activating it changes only that file. The file's
`visitor_options` stays empty: there is nothing to offer visitors.

The records API is `GET /api/{kind}`, `POST /api/{kind}` (JSON body),
`PATCH /api/{kind}/{id}` (changed fields, or `{"done": true}`) and
`DELETE /api/{kind}/{id}`, each checked against the caller's facet.
`GET /today.json` (`dhnt.today.app/v1`) gives the caller's Today rows: to
buy, chores due, events this week.

## Command

`bashy household` (this directory's `household.bsh`) does everything the page
does, so members' agents can use it from a shell or over MCP. `install [APP]`
and `source DIR` set the starter up. Every other verb talks to the household the
console runs once it is registered (`--app NAME` for another name), else
`$HOUSEHOLD_URL`, else a standalone server at http://127.0.0.1:8093;
`--url URL` picks one. A standalone server signs in with `HOUSEHOLD_PASSCODE`, or
`--passcode-stdin` reads it from standard input, which is how an MCP caller
passes it. `--as NAME` (default `$HOUSEHOLD_MEMBER`) says which member is
acting.

- `show [--json]`
- `list KIND [--json]` and `today [--json]`
- `shop [list] | add TEXT [--qty N] | done ID | remove ID | clear`
- `chores [list] | add TITLE [--who NAME] [--every once|daily|weekly] [--due YYYY-MM-DD] | done ID | remove ID`
- `events [list] | add TITLE --date YYYY-MM-DD [--time HH:MM] [--who NAME|everyone] [--note TEXT] | remove ID`
- `notes [list] | add TEXT | remove ID`

`add` takes `--id ID`; without one the command makes an id from the entry
and the day, so repeating the same add does not add it twice.

## API

`GET /api/state` (Basic Auth, user `home`) returns `dhnt.household/v1`: the
name, members, today, and the shop, chores (by due day), upcoming events and
notes. `POST /api/{shop|chores|events|notes}/{add|done|remove|clear}` takes a
JSON body with the entry's fields (`id`, `by`, `text`, `qty`, `title`, `who`,
`every`, `due`, `date`, `time`, `note`) and returns `{"message", "result"}`.
Adding with an id that already exists returns that entry unchanged.

## Shape it

The starter leaves these to the household's own shaping: a login for each
member (team-space membership), reminders, sharing the list with a store
order, syncing the calendar, and storing data in the family's own drive.

## Extend it (rod, not fish)

This starter is a sample to copy and grow, not a sealed app.

- **A new operation is a new verb.** Add it to `household.bsh` (and its usage
  line), back it with the server's `/api/{kind}` routes, and add a test and
  a `spec/CONTRACT.md` assertion in the same change. A separate tool is
  registered with `bashy commands add NAME ...`; every registered command is
  also an MCP tool. `bashy shape-lint DIR` checks the result in seconds.
- **A third party goes through a registered command.** The server stays Go
  with the standard library; an outside service (mail, team chat, payments,
  a calendar) is called from a Bash# fenced block in a skill-script, and the
  packages it uses are pinned by that folder's `go.mod`. `examples/club-notify`
  is the worked sample (`bashy club announcement add TEXT --notify`).
- **People are asked in dhnt sentences.** A decision for a person goes
  through `bashy approve request` (sentence P1) with options, a
  recommendation and a default, never as free text; the owner's decisions
  reach the owner's chain through the console (`/decisions.json`, see
  `examples/professional`).
- **Change the running app by wishes**: `bashy shape wish household "WISH"`, then
  preview, approve or undo. Its contract must still pass after each approved
  wish.
