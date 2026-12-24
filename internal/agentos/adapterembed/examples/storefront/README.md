# Storefront starter

With bashy installed, run `bashy storefront install` to register the
starter as a shaped app, then open it with `bashy app` and shape it with
`bashy shape wish storefront "WISH"`. To build and run it yourself, run
`bashy storefront source DIR`, then `bashy dag -f spec/dag.md build` in DIR,
start `./bin/storefront` and open <http://127.0.0.1:8090>. The catalog and opening
hours are in `cmd/server/catalog.json`. Prices are in cents. Condition is
optional, and a day omitted from the hours is closed. `pickup_place` tells a
buyer where to come; it is shown only after they order.

Visitors choose quantities to place a pickup order or book a visit. After a
pickup order the page shows the items, the total, that they pay in cash when
they pick up, where and when, and a short order number. The staff page shows
the same number. The server
keeps orders and bookings in `.storefront/storefront.json`. Use `-data` to
choose a different data directory. Set `STOREFRONT_STAFF_PASSCODE` before
starting the server to enable the staff tables at `/staff`. The username is
`staff`.

From this directory, register the app with
`bashy app add storefront --type shaped --source "$PWD"`. The site manifest
enables visitor questions. The app owner configures the edit scope and site
MCP using the existing site workflow.

Run `GOWORK=off go test ./...` to check the storefront. The tests and
`spec/CONTRACT.md` sell from their own shop in `spec/shop`, so changing your
items, prices, hours or facets does not break them. Your own data is checked
only for mistakes, such as two items with one id, a day that is not a day, or
anyone at all being able to read orders.

## Facets: one shop, a view for each caller

Each caller is one facet of the shop, and every record kind (orders,
bookings) can be created, read, updated and deleted by the facets
`cmd/server/facets.json` allows:

| Facet | Who | Starts | Can |
|---|---|---|---|
| `owner` | the shop's owner | active | everything |
| `clerk` | a member in the owner's `clerk` group | **dormant** (acts as `member`) | read and close orders, read bookings |
| `member` | any member of the owner's circle | active | place orders, book visits |
| `visitor` | anyone else | active | place orders, book visits |

In the bashy console the app learns who calls from the console itself
(`shaped.json` asks for one app-wide data directory, `"data": "app"`, so
what a visitor sends reaches the owner). Run standalone,
`STOREFRONT_STAFF_PASSCODE` (user `staff`) makes the caller the owner and
everyone else is a visitor. A dormant facet answers as its fallback and
names the wish that activates it: `bashy shape wish storefront "Activate
the storefront's clerk facet: set its status to active in
cmd/server/facets.json"`; activating it changes only that file.

The file also lists `visitor_options`, the views the owner offers visitors
(only items in stock). A visitor picks them on the page or with
`bashy storefront options set ID...`, kept in their own bashy home;
`/catalog.json` and the page take `?options=ID,...`.

The records API is `GET /api/{kind}`, `POST /api/{kind}` (the existing form
fields, or the same fields as a JSON object), `PATCH /api/orders/{id}` with
`{"status":"closed"}`, and `DELETE /api/{kind}/{id}` (cancels an order, its
stock returns, or removes a booking by its receipt id), each checked
against the caller's facet. `/catalog.json` says who you are (`you.facet`,
`you.can`); `GET /today.json` gives the caller's Today rows
(`dhnt.today.app/v1`): open orders and upcoming visits for the owner, items
in stock for everyone else. `bashy storefront list KIND` and
`bashy storefront today` read them.

## Command

`bashy storefront` (this directory's `storefront.bsh`) does everything the
pages do, so agents can use it from a shell or over MCP. `install [APP]` and
`source DIR` set the starter up. The other verbs talk to the running server
at `--url URL` (default `$STOREFRONT_URL`, else the bashy console's copy
at http://127.0.0.1:22749/APP once registered, else
http://127.0.0.1:8090):

- Visitors: `catalog` prints `/catalog.json`;
  `book --date YYYY-MM-DD --name NAME --contact CONTACT` books a visit
  (rerunning it does not book twice); pickup orders go through
  `bashy apps order --shop URL --item ID --max-cents N`.
- Staff: `orders` and `bookings` list the shop's records (tab-separated, or
  `--json`), and `close ID` marks any order picked up, from the browser or
  from an agent. Through the console the owner needs no passcode; a
  standalone server signs them in with `STOREFRONT_STAFF_PASSCODE`, or
  `--passcode-stdin` reads it from standard input, which is how an MCP
  caller passes it. They use `GET /staff/api/records` and
  `POST /staff/api/orders/close`, which takes a JSON body `{"id": "..."}`.

`go test` runs `cmd/server/cli_test.go` through every verb when `bashy` is
on PATH.

## Agent reservations

`GET /catalog.json` publishes the catalog, current stock, pickup terms and
the shop's reservation path. `POST /api/orders` accepts form fields `id`
(a 64-character lowercase hex retry key), `name`, `contact`, `max_cents`
(the approved total), and `qty_<item-id>` per line. A successful response
is a `dhnt.order/v1` receipt with `kind: pickup`, `status: open`, IDs,
quantities, unit prices, currency, total and creation time. The shop keeps
contact information in its private ledger. Retrying the same request
returns the same receipt, including after stock sells out.

Set `STOREFRONT_DATA` in the seller's bashy environment to the storefront's
`-data` directory to include its open reservations in `bashy today`.
`POST /api/bookings` takes `name`, `contact` and `date` (YYYY-MM-DD, a day
the shop is open per `hours` in `/catalog.json`); booking the same day with
the same contact again returns the existing booking. Every order, browser
or agent, gets a receipt, so staff can mark any pickup complete from
`/staff` or with `bashy storefront close`. Browser orders and
bookings continue through the shop's existing pages.

The seller can publish a room, seller identity (`tool:model`) and optional
checkout URL with `STOREFRONT_ROOM`, `STOREFRONT_SELLER_AGENT` and
`STOREFRONT_CHECKOUT_URL`. Use the blogger recipe in `examples/blogger`
to publish a shop profile and signed arrivals. The buyer recipe is
`examples/apps/buyer.bsh`.

## Extend it (rod, not fish)

This starter is a sample to copy and grow, not a sealed app.

- **A new operation is a new verb.** Add it to `storefront.bsh` (and its usage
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
- **Change the running app by wishes**: `bashy shape wish storefront "WISH"`, then
  preview, approve or undo. Its contract must still pass after each approved
  wish.
