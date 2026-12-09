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

## Command

`bashy club` (this directory's `club.bsh`) does everything the pages do, so
agents can use it from a shell or over MCP. `install [APP]` and `source DIR`
set the starter up. The other verbs talk to the running server at
`--url URL` (default `$CLUB_URL`, else http://127.0.0.1:8094):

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
