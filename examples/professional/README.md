# Professional starter

A starter for the professional: the consultant, freelancer, tutor or coach
hired for what they know. It is the personal-brand member of the starter
set, beside the artisan (hired for what they make) and the storefront (a
small business). The brand is the record of the work: credentials, case
studies, services with rates, and open hours. In the agentic era the first
reader is often an agent shortlisting for a client, a learner or a hiring
manager, so the starter publishes all of it as data an agent can act on,
beside the pages people see.

With bashy installed, run `bashy professional install` to register the
starter as a shaped app, then open it with `bashy app` and shape it with
`bashy shape wish professional "WISH"`. To build and run it yourself, run
`bashy professional source DIR`, then `bashy dag -f spec/dag.md build` in
DIR, start `./bin/professional` and open <http://127.0.0.1:8092>.

Everything about the professional is data in `cmd/server/practice.json`:

- `professional`: name, title, summary and optional links.
- `credentials`: title, issuer and year.
- `work`: case studies with client, year, summary and an optional `url`.
- `services`: what they are hired for. `kind` is free text (session,
  project, retainer and so on); `rate_cents` per `unit`. A `bookable`
  service takes one slot; any service can be asked about with an inquiry.
- `hours`: the weekly hours for bookings, such as `"Monday": "09:00-17:00"`;
  a day left out takes no bookings. `slot_minutes` is the length of one
  booking, and slots start on that grid from the opening time.

Visitors read the work, book an open slot, or send an inquiry with a brief.
A booking holds its slot until the professional confirms or declines it; a
declined booking frees the slot. Payment is arranged directly. The server
keeps bookings and inquiries in `.professional/professional.json`. Use
`-data` to choose a different data directory. Set `PRO_PASSCODE` before
starting the server to enable the office at `/office`, where the
professional confirms, declines or completes each request. The username is
`pro`.

Run `GOWORK=off go test ./...` to check the starter. `cmd/server/cli_test.go`
drives `bashy professional` through every verb when `bashy` is on PATH.

## Facets: one practice, a view for each caller

Each caller is one facet of the practice, and every record kind (bookings,
inquiries) can be created, read, updated and deleted by the facets
`cmd/server/facets.json` allows:

| Facet | Who | Starts | Can |
|---|---|---|---|
| `owner` | the professional | active | everything |
| `contractor` | a member in the owner's `contractor` group | **dormant** (acts as `member`) | read and move on bookings, read inquiries |
| `member` | any member of the owner's circle | active | book, inquire |
| `visitor` | anyone else | active | book, inquire |

In the bashy console the app learns who calls from the console itself
(`shaped.json` asks for one app-wide data directory, `"data": "app"`, so
what a visitor sends reaches the owner). Run standalone, the `PRO_PASSCODE`
sign-in makes the caller the owner and everyone else is a visitor. A dormant
facet answers as its fallback and names the wish that activates it:
`bashy shape wish professional "Activate the professional's contractor
facet: set its status to active in cmd/server/facets.json"`; activating it
changes only that file. Add a facet the same way.

The file also lists `visitor_options`, the views the owner offers visitors
(only services you can book). A visitor picks them on the services page or
with `bashy professional options set ID...`, kept in their own bashy home;
`/pro.json` and `/services` take `?options=ID,...`.

The records API is `GET /api/{kind}`, `POST /api/{kind}` (JSON body; a
form-encoded POST stays the public booking and inquiry tool),
`PATCH /api/{kind}/{id}` (`{"status":"confirmed|declined|done"}`) and
`DELETE /api/{kind}/{id}`, each checked against the caller's facet;
`/pro.json` says who you are (`you.facet`, `you.can`). `GET /today.json`
gives the caller's Today rows: open requests for the owner, open slots for
everyone else.

## Command

`bashy professional` (this directory's `professional.bsh`) does everything
the pages do, so agents can use it from a shell or over MCP. `install [APP]`
and `source DIR` set the starter up. The other verbs talk to the running
professional at `--url URL`: by default the console's copy
(`http://127.0.0.1:22749/APP` once installed; `--app NAME`,
`$BASHY_CONSOLE_URL`), else `$PRO_URL`, else http://127.0.0.1:8092:

- Visitors: `profile` prints `/pro.json`; `slots` lists the open slots of
  the next two weeks;
  `book --service ID --date YYYY-MM-DD --time HH:MM --max-cents N --name NAME --contact CONTACT [--brief TEXT] [--id ID]`
  books one; `inquire --service ID --brief TEXT --name NAME --contact CONTACT [--id ID]`
  asks for a scope and a quote. Both print a receipt; rerun with its `--id`
  to retry safely. `options [set ID...|clear]` keeps the visitor's views.
- Every facet: `list bookings|inquiries [--json]` and `today [--json]`, as
  far as the facet may.
- The professional: `requests` lists bookings and inquiries (tab-separated,
  or `--json`); `confirm ID`, `decline ID` and `done ID` move one on. Through the
  console they need nothing more; a standalone server signs in with
  `PRO_PASSCODE`, or `--passcode-stdin` reads it from standard input, which
  is how an MCP caller passes it.

## Agents

`GET /pro.json` (schema `dhnt.professional/v1`) publishes the professional,
credentials, case studies, services with rates, hours, `open_slots` for the
next 14 days, the terms, and the two tools.

`POST /api/bookings` takes form fields `id` (a 64-character lowercase hex
retry key), `name`, `contact`, `service`, `date`, `time`, `max_cents` (the
approved rate) and an optional `brief`. `POST /api/inquiries` takes `id`,
`name`, `contact`, `service` and `brief`. Both return a `dhnt.order/v1`
receipt, with `kind: booking` and its `slot`, or `kind: inquiry` with a zero
total until the quote. Retrying the same request returns the same receipt.

The owner routes are `GET /office/api/records` and
`POST /office/api/requests/status` with a JSON body
`{"id": "...", "status": "confirmed|declined|done"}`.

The professional can publish a room, their agent identity (`tool:model`) and
an optional checkout URL with `PRO_ROOM`, `PRO_AGENT` and
`PRO_CHECKOUT_URL`.

## Shape it

The starter leaves these to the professional's own shaping: payment,
calendar sync, reminders, time zones other than the server's, and storing
data somewhere other than local files.

## Extend it (rod, not fish)

This starter is a sample to copy and grow, not a sealed app.

- **A new operation is a new verb.** Add it to `professional.bsh` (and its usage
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
- **Change the running app by wishes**: `bashy shape wish professional "WISH"`, then
  preview, approve or undo. Its contract must still pass after each approved
  wish.
