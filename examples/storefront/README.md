# Storefront starter

With bashy installed, run `bashy storefront install` to register the
starter as a shaped app, then open it with `bashy app` and shape it with
`bashy shape wish storefront "WISH"`. To build and run it yourself, run
`bashy storefront source DIR`, then `bashy dag -f spec/dag.md build` in DIR,
start `./bin/storefront` and open <http://127.0.0.1:8090>. The catalog and opening
hours are in `cmd/server/catalog.json`. Prices are in cents. Condition is
optional, and a day omitted from the hours is closed.

Visitors choose quantities to place a pickup order or book a visit. The server
keeps orders and bookings in `.storefront/storefront.json`. Use `-data` to
choose a different data directory. Set `STOREFRONT_STAFF_PASSCODE` before
starting the server to enable the staff tables at `/staff`. The username is
`staff`.

From this directory, register the app with
`bashy app add storefront --type shaped --source "$PWD"`. The site manifest
enables visitor questions. The app owner configures the edit scope and site
MCP using the existing site workflow.

Run `GOWORK=off go test ./...` to check the storefront.

## Command

`bashy storefront` (this directory's `storefront.bsh`) does everything the
pages do, so agents can use it from a shell or over MCP. `install [APP]` and
`source DIR` set the starter up. The other verbs talk to the running server
at `--url URL` (default `$STOREFRONT_URL`, else http://127.0.0.1:8090):

- Visitors: `catalog` prints `/catalog.json`;
  `book --date YYYY-MM-DD --name NAME --contact CONTACT` books a visit
  (rerunning it does not book twice); pickup orders go through
  `bashy apps order --shop URL --item ID --max-cents N`.
- Staff: `orders` and `bookings` list the shop's records (tab-separated, or
  `--json`), and `close ID` marks any order picked up, from the browser or
  from an agent. They sign in with `STOREFRONT_STAFF_PASSCODE`, or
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
