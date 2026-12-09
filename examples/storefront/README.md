# Storefront starter

Run `bashy dag -f spec/dag.md build` from this directory, then start
`./bin/storefront` and open <http://127.0.0.1:8090>. The catalog and opening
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
Staff can mark a pickup complete from `/staff`. Browser orders and
bookings continue through the shop's existing pages.

The seller can publish a room, seller identity (`tool:model`) and optional
checkout URL with `STOREFRONT_ROOM`, `STOREFRONT_SELLER_AGENT` and
`STOREFRONT_CHECKOUT_URL`. Use the blogger recipe in `examples/blogger`
to publish a shop profile and signed arrivals. The buyer recipe is
`examples/apps/buyer.bsh`.
