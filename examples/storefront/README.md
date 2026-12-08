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
