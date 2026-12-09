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

## Command

`bashy professional` (this directory's `professional.bsh`) does everything
the pages do, so agents can use it from a shell or over MCP. `install [APP]`
and `source DIR` set the starter up. The other verbs talk to the running
server at `--url URL` (default `$PRO_URL`, else http://127.0.0.1:8092):

- Visitors: `profile` prints `/pro.json`; `slots` lists the open slots of
  the next two weeks;
  `book --service ID --date YYYY-MM-DD --time HH:MM --max-cents N --name NAME --contact CONTACT [--brief TEXT] [--id ID]`
  books one; `inquire --service ID --brief TEXT --name NAME --contact CONTACT [--id ID]`
  asks for a scope and a quote. Both print a receipt; rerun with its `--id`
  to retry safely.
- The professional: `requests` lists bookings and inquiries (tab-separated,
  or `--json`); `confirm ID`, `decline ID` and `done ID` move one on. They
  sign in with `PRO_PASSCODE`, or `--passcode-stdin` reads it from standard
  input, which is how an MCP caller passes it.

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
