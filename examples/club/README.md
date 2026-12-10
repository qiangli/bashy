# Club starter

A starter for a club or community: a running club, a parents' group, a small
nonprofit. Anyone can see the upcoming events and the news and join; members
RSVP within each event's capacity; the organizer runs events, announcements
and the member list. Members' agents can do all of it for them: read the
events, join, and RSVP, the way the other starters let a buyer's agent order.
Dues, if any, are paid in person.

With bashy installed, run `bashy club install` to register the starter as a
shaped app, then open it with `bashy app` and shape it with
`bashy shape wish club "WISH"`. To build and run it yourself, run
`bashy club source DIR`, then `bashy dag -f spec/dag.md build` in DIR, start
`./bin/club` and open <http://127.0.0.1:8094>.

The club itself is data in `cmd/server/club.json`: `name`, `about`,
`contact`, `dues_note`, and `starter_events` written the first time the
server opens (title, `in_days`, time, place, `capacity` with 0 for no limit,
note). Members, events, RSVPs and announcements are kept in
`.club/club-data.json`; use `-data` to choose a different data directory.
Set `CLUB_PASSCODE` before starting the server to enable the organizer page
at `/organizer` (user `organizer`), which shows who is going with their
contacts. Public pages and `/club.json` never show a member's contact.

Run `GOWORK=off go test ./...` to check the starter. `cmd/server/cli_test.go`
drives `bashy club` through every verb when `bashy` is on PATH.

## Facets: one club, a view for each caller

Each caller is one facet of the club, and every record kind (events,
announcements, members, rsvps) can be created, read, updated and deleted
by the facets `cmd/server/facets.json` allows:

| Facet | Who | Starts | Can |
|---|---|---|---|
| `owner` | the club's owner | active | everything |
| `admin` | a member in the owner's `admin` group | **dormant** (acts as `member`) | run events and news, read members and RSVPs |
| `member` | any member of the owner's circle | active | read events and news, join, RSVP |
| `visitor` | anyone else | active | read events and news, join, RSVP |

In the bashy console the app learns who calls from the console itself
(`shaped.json` asks for one app-wide data directory, `"data": "app"`, so
what a visitor sends reaches the owner). Run standalone, `CLUB_PASSCODE`
makes the caller the owner and everyone else is a visitor. A dormant facet
answers as its fallback and names the wish that activates it, for example
`bashy shape wish club "Activate the club's admin facet: set its status to
active in cmd/server/facets.json"`; activating it changes only that file.
Add a facet (a `contractor` group, say) the same way.

The file also lists `visitor_options`, the views the owner offers visitors
(only events with spots left, only the next 7 days). A visitor picks them on
the page or with `bashy club options set ID...`, kept in their own bashy
home; the records API takes `?options=ID,...`.

The records API is `GET /api/{kind}`, `POST /api/{kind}` (JSON body),
`PATCH /api/{kind}/{id}` and `DELETE /api/{kind}/{id}`, each checked against
the caller's facet; `/club.json` says who you are (`you.facet`, `you.can`).

## Command

`bashy club` (this directory's `club.bsh`) does everything the pages do, so
agents can use it from a shell or over MCP. `install [APP]` and `source DIR`
set the starter up. The other verbs talk to the club the console runs once it is
registered (`--app NAME` for another name), else `$CLUB_URL`, else a
standalone server at http://127.0.0.1:8094; `--url URL` picks one.
`list KIND` reads any kind your facet may, and `event|announcement|member
update` complete create, read, update and delete:

- Visitors and members: `show` and `events` (with ids; `--json` for both),
  `join --name NAME --contact CONTACT`, and
  `rsvp EVENT-ID [--cancel] --contact CONTACT` (default `$CLUB_CONTACT`),
  which prints the RSVP's receipt.
- The organizer: `organizer [--json]`;
  `event add TITLE --date YYYY-MM-DD [--time HH:MM] [--place PLACE] [--capacity N] [--note TEXT] [--id ID]`;
  `announcement add TEXT [--id ID]`; `member add --name NAME --contact CONTACT`;
  and `event|announcement|member remove ID`. They sign in with
  `CLUB_PASSCODE`, or `--passcode-stdin` reads it from standard input, which
  is how an MCP caller passes it. Adding without `--id` makes an id from the
  entry, so repeating the same add does not add it twice.

## Agents

`GET /club.json` (schema `dhnt.club/v1`) publishes the club, the member
count, upcoming events with `going` and `spots_left`, announcements, and the
two tools. `POST /api/join` takes form fields `name` and `contact`; joining
again with the same contact returns the existing membership.
`POST /api/rsvp` takes `event`, `contact` (the member's) and `status`
(`going` or `cancelled`) and returns a `dhnt.order/v1` receipt with
`kind: rsvp`, the event's `slot` and a zero total. Its id comes from the
event and the member, so answering again updates the same RSVP; a full event
answers 409.

The organizer routes are `GET /organizer/api/records` and
`POST /organizer/api/{events|announcements|members}/{add|remove}` with a JSON
body.

## Shape it

The starter leaves these to the club's own shaping: a login for each member,
reminders before events, waitlists, collecting dues, and sharing the
calendar.

## Extend it (rod, not fish)

This starter is a sample to copy and grow, not a sealed app.

- **A new operation is a new verb.** Add it to `club.bsh` (and its usage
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
- **Change the running app by wishes**: `bashy shape wish club "WISH"`, then
  preview, approve or undo. Its contract must still pass after each approved
  wish.
